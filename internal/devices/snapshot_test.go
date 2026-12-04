package devices_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/provider"
)

func TestSnapshotsHoldOffReconcile(t *testing.T) {
	ctx := context.Background()
	base, err := provider.StartFake(t.Context(), 2, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(target)
	entered, release := make(chan struct{}), make(chan struct{})
	blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/restore") {
			close(entered)
			<-release
			r = r.WithContext(context.WithoutCancel(r.Context()))
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(blocking.Close)
	p := contract.NewProviderClient(blocking.URL, nil)
	c := devices.New(p, devices.Options{})

	d, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	if _, err := c.CreateSnapshot(ctx, d.ID, "base", false); !errors.Is(err, devices.ErrBusy) {
		t.Fatalf("snapshot of a running device: %v", err)
	}
	if _, err := c.CreateSnapshot(ctx, d.ID, strings.Repeat("x", devices.MaxSnapshotLabelLen+1), true); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("long label: %v", err)
	}
	snap, err := c.CreateSnapshot(ctx, d.ID, " base ", true)
	if err != nil || snap.Label != "base" || snap.ID == "" {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	if got := get(t, c, d.ID); got.State != devices.StateStopped || !got.Asleep || len(got.Snapshots) != 1 {
		t.Fatalf("after a snapshot with sleep: %+v", got)
	}
	if n := reconcile(t, c); n != 0 {
		t.Fatalf("reconcile woke a device the owner put to sleep: %d", n)
	}

	if _, err := c.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	if _, err := p.StopDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	reqCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := c.RestoreSnapshot(reqCtx, d.ID, snap.ID, false)
		done <- err
	}()
	<-entered
	cancel()

	if n := reconcile(t, c); n != 0 {
		t.Fatalf("reconcile started a device during a restore: %d", n)
	}
	if got := get(t, c, d.ID); got.Busy != devices.BusyRestore || got.State != devices.StateStopped {
		t.Fatalf("during a restore: %+v", got)
	}
	busy := map[string]func() error{
		"wake":     func() error { _, err := c.Start(ctx, d.ID); return err },
		"sleep":    func() error { _, err := c.Stop(ctx, d.ID); return err },
		"delete":   func() error { return c.Delete(ctx, d.ID) },
		"snapshot": func() error { _, err := c.CreateSnapshot(ctx, d.ID, "", true); return err },
		"restore":  func() error { _, err := c.RestoreSnapshot(ctx, d.ID, snap.ID, true); return err },
		"drop":     func() error { return c.DeleteSnapshot(ctx, d.ID, snap.ID) },
		"rename":   func() error { _, err := c.Rename(ctx, d.ID, "renamed"); return err },
	}
	for name, op := range busy {
		if err := op(); !errors.Is(err, devices.ErrBusy) {
			t.Fatalf("%s during a restore: %v", name, err)
		}
	}
	if got, err := p.GetDevice(ctx, d.ID); err != nil || got.State != contract.DeviceStopped {
		t.Fatalf("provider during a restore: %+v, %v", got, err)
	}

	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("restore after the caller left: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restore did not finish")
	}
	if got := get(t, c, d.ID); got.Busy != "" {
		t.Fatalf("still busy: %+v", got)
	}
	if n := reconcile(t, c); n != 1 {
		t.Fatalf("reconcile after the restore started %d devices, want 1", n)
	}
	if err := c.DeleteSnapshot(ctx, d.ID, "nope"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("unknown snapshot: %v", err)
	}
	if err := c.DeleteSnapshot(ctx, d.ID, snap.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := c.Snapshots(ctx, d.ID); err != nil || len(list) != 0 {
		t.Fatalf("snapshots = %+v, %v", list, err)
	}
}

func TestSnapshotExportImport(t *testing.T) {
	ctx := context.Background()
	base, err := provider.StartFake(t.Context(), 2, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(target)
	var full atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if full.Load() && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/snapshots") {
			http.Error(w, `{"status":507,"detail":"not enough free disk space"}`, http.StatusInsufficientStorage)
			return
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c := devices.New(contract.NewProviderClient(srv.URL, nil), devices.Options{})
	d, err := c.Create(ctx, devices.Spec{Name: "lazy", Mode: devices.ModeOnDemand})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.CreateSnapshot(ctx, d.ID, "base", false)
	if err != nil || snap.Size <= 0 {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	if _, _, err := c.ExportSnapshot(ctx, d.ID, "nope"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("export of a missing snapshot: %v", err)
	}
	rc, info, err := c.ExportSnapshot(ctx, d.ID, snap.ID)
	if err != nil || info.ID != snap.ID {
		t.Fatalf("export: %+v, %v", info, err)
	}
	if got := get(t, c, d.ID); got.Busy != devices.BusyExport {
		t.Fatalf("busy during the download = %q", got.Busy)
	}
	if err := c.Delete(ctx, d.ID); !errors.Is(err, devices.ErrBusy) {
		t.Fatalf("delete during the download: %v", err)
	}
	archive, err := io.ReadAll(rc)
	if err != nil || len(archive) == 0 {
		t.Fatalf("archive: %d bytes, %v", len(archive), err)
	}
	_ = rc.Close()
	_ = rc.Close()
	if got := get(t, c, d.ID); got.Busy != "" {
		t.Fatalf("busy after the download = %q", got.Busy)
	}

	if _, err := c.ImportSnapshot(ctx, d.ID, strings.Repeat("x", devices.MaxSnapshotLabelLen+1), bytes.NewReader(archive)); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("long label: %v", err)
	}
	if _, err := c.ImportSnapshot(ctx, d.ID, "", strings.NewReader("junk")); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("junk: %v", err)
	}
	copied, err := c.ImportSnapshot(ctx, d.ID, " copy ", bytes.NewReader(archive))
	if err != nil || copied.Label != "copy" || copied.Size != snap.Size {
		t.Fatalf("import = %+v, %v", copied, err)
	}
	if _, err := c.ImportSnapshot(ctx, "missing", "", bytes.NewReader(archive)); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("import into a missing device: %v", err)
	}
	if got := get(t, c, d.ID); len(got.Snapshots) != 2 || got.Busy != "" {
		t.Fatalf("device after the import = %+v", got)
	}

	full.Store(true)
	if _, err := c.CreateSnapshot(ctx, d.ID, "", false); !errors.Is(err, devices.ErrNoSpace) {
		t.Fatalf("snapshot on a full disk: %v", err)
	}
}
