package server

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
)

func TestSnapshots(t *testing.T) {
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"})
	b.expect(rec, http.StatusCreated)
	d := decode[devices.Device](t, rec)
	path := "/api/v1/devices/" + d.ID + "/snapshots"
	darkMode := func(on *bool) bool {
		t.Helper()
		raw, err := h.app.opts.Devices.AgentURL(t.Context(), d.ID)
		if err != nil {
			t.Fatal(err)
		}
		a := contract.NewAgentClient(raw, nil)
		if on != nil {
			if _, err := a.UpdateDevice(t.Context(), contract.DeviceSettings{DarkMode: on}); err != nil {
				t.Fatal(err)
			}
		}
		st, err := a.Device(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return st.DarkMode
	}
	wake := func() {
		t.Helper()
		b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/wake", nil), http.StatusOK)
		b.waitDevice(d.ID, devices.StateRunning)
	}
	on, off := true, false

	wake()
	darkMode(&on)
	b.expect(b.do(http.MethodPost, path, map[string]any{"label": "dark"}), http.StatusConflict)
	b.expect(b.do(http.MethodPost, path, nil), http.StatusConflict)
	rec = b.do(http.MethodPost, path, map[string]any{"label": "dark", "sleep": true})
	b.expect(rec, http.StatusCreated)
	snap := decode[devices.Snapshot](t, rec)
	if snap.Label != "dark" || snap.ID == "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+d.ID, nil)); got.State != devices.StateStopped || len(got.Snapshots) != 1 {
		t.Fatalf("device after the snapshot = %+v", got)
	}
	b.expect(b.do(http.MethodPost, path, nil), http.StatusCreated)
	list := decode[[]devices.Snapshot](t, b.do(http.MethodGet, path, nil))
	if len(list) != 2 || list[0].ID != snap.ID || list[1].Label != "" {
		t.Fatalf("list = %+v", list)
	}

	wake()
	if darkMode(&off) {
		t.Fatal("dark mode stayed on")
	}
	b.expect(b.do(http.MethodPost, path+"/"+snap.ID+"/restore", nil), http.StatusConflict)
	b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/sleep", nil), http.StatusOK)

	h.setClock(h.clock().Add(6 * time.Minute))
	b.expect(b.do(http.MethodPost, path+"/"+snap.ID+"/restore", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodDelete, path+"/"+snap.ID, nil), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodPost, path+"/nope/restore", nil), http.StatusNotFound)
	rec = b.do(http.MethodPost, path+"/"+snap.ID+"/restore", map[string]any{})
	b.expect(rec, http.StatusOK)
	if got := decode[devices.Device](t, rec); got.State != devices.StateStopped {
		t.Fatalf("device after the restore = %+v", got)
	}
	wake()
	if !darkMode(nil) {
		t.Fatal("the restore did not bring dark mode back")
	}
	b.expect(b.do(http.MethodPost, path+"/"+snap.ID+"/restore", map[string]any{"sleep": true}), http.StatusOK)
	b.waitDevice(d.ID, devices.StateStopped)

	b.expect(b.do(http.MethodDelete, path+"/"+snap.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, path+"/"+snap.ID, nil), http.StatusNotFound)
	if list := decode[[]devices.Snapshot](t, b.do(http.MethodGet, path, nil)); len(list) != 1 {
		t.Fatalf("list after delete = %+v", list)
	}
	b.expect(b.do(http.MethodGet, "/api/v1/devices/nope/snapshots", nil), http.StatusNotFound)
	if h.counter("snapshots.created") != 2 || h.counter("snapshots.restored") != 2 {
		t.Fatalf("counters: created %d, restored %d", h.counter("snapshots.created"), h.counter("snapshots.restored"))
	}
}

func (b *browser) raw(method, path string, body io.Reader) *httptest.ResponseRecorder {
	b.h.t.Helper()
	if body == nil {
		body = http.NoBody
	}
	r := httptest.NewRequest(method, path, body)
	r.RemoteAddr = b.ip + ":4000"
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.h.app.Handler().ServeHTTP(rec, r)
	return rec
}

func TestSnapshotExportImport(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Devices.MaxImportMB = 1 })
	b := signedInBrowser(t, h)
	rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"})
	b.expect(rec, http.StatusCreated)
	d := decode[devices.Device](t, rec)
	path := "/api/v1/devices/" + d.ID + "/snapshots"
	rec = b.do(http.MethodPost, path, map[string]any{"label": "before update"})
	b.expect(rec, http.StatusCreated)
	snap := decode[devices.Snapshot](t, rec)
	if snap.Size <= 0 {
		t.Fatalf("snapshot without a size: %+v", snap)
	}

	b.expect(b.raw(http.MethodHead, path+"/"+snap.ID+"/export", nil), http.StatusOK)
	b.expect(b.raw(http.MethodHead, path+"/nope/export", nil), http.StatusNotFound)
	rec = b.raw(http.MethodGet, path+"/"+snap.ID+"/export", nil)
	b.expect(rec, http.StatusOK)
	archive := rec.Body.Bytes()
	if len(archive) == 0 || rec.Header().Get("Content-Type") != contract.SnapshotArchiveType ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), `filename=molo-`+d.ID+`-before-update.tar.zst`) {
		t.Fatalf("export: %d bytes, headers %v", len(archive), rec.Header())
	}
	if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+d.ID, nil)); got.Busy != "" {
		t.Fatalf("still busy after the download: %+v", got)
	}

	rec = b.raw(http.MethodPost, path+"/import?label=copy", bytes.NewReader(archive))
	b.expect(rec, http.StatusCreated)
	copied := decode[devices.Snapshot](t, rec)
	if copied.Label != "copy" || copied.ID == snap.ID || copied.Size != snap.Size {
		t.Fatalf("imported %+v from %+v", copied, snap)
	}
	rec = b.raw(http.MethodPost, path+"/import", bytes.NewReader(archive))
	b.expect(rec, http.StatusCreated)
	if kept := decode[devices.Snapshot](t, rec); kept.Label != "before update" {
		t.Fatalf("archive label not kept: %+v", kept)
	}
	if list := decode[[]devices.Snapshot](t, b.do(http.MethodGet, path, nil)); len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	b.expect(b.raw(http.MethodPost, path+"/import", strings.NewReader("junk")), http.StatusUnprocessableEntity)
	if rec := b.raw(http.MethodPost, path+"/import?label="+strings.Repeat("x", devices.MaxSnapshotLabelLen+1), bytes.NewReader(archive)); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "label") {
		t.Fatalf("long label: %d %s", rec.Code, rec.Body)
	}
	b.expect(b.raw(http.MethodPost, path+"/import", bytes.NewReader(make([]byte, 2<<20))), http.StatusRequestEntityTooLarge)
	b.expect(b.raw(http.MethodPost, "/api/v1/devices/nope/snapshots/import", bytes.NewReader(archive)), http.StatusNotFound)

	h.setClock(h.clock().Add(6 * time.Minute))
	b.expect(b.raw(http.MethodHead, path+"/"+snap.ID+"/export", nil), http.StatusForbidden)
	b.expect(b.raw(http.MethodGet, path+"/"+snap.ID+"/export", nil), http.StatusForbidden)
	b.expect(b.raw(http.MethodPost, path+"/import", bytes.NewReader(archive)), http.StatusCreated)
	b.cookies = map[string]*http.Cookie{}
	b.expect(b.raw(http.MethodPost, path+"/import", bytes.NewReader(archive)), http.StatusUnauthorized)
}

func TestLimitedBody(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int64
		over bool
	}{
		{"under", "abc", 5, false},
		{"exactly", "abcde", 5, false},
		{"one over", "abcdef", 5, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &limitedBody{r: strings.NewReader(tt.in), left: tt.max}
			got, err := io.ReadAll(l)
			if l.over != tt.over || (tt.over != errors.Is(err, errImportTooLarge)) || (!tt.over && string(got) != tt.in) {
				t.Fatalf("read %q, err %v, over %v", got, err, l.over)
			}
		})
	}
}

func TestDeviceErrorNoSpace(t *testing.T) {
	var se huma.StatusError
	if err := deviceError(devices.ErrNoSpace); !errors.As(err, &se) || se.GetStatus() != http.StatusInsufficientStorage || !strings.Contains(err.Error(), "Delete old snapshots") {
		t.Fatalf("no space = %v", err)
	}
}

func TestArchiveName(t *testing.T) {
	at := time.Date(2026, 12, 4, 9, 30, 5, 0, time.UTC)
	tests := []struct{ label, want string }{
		{"", "molo-d1-20261204-093005.tar.zst"},
		{"Before update", "molo-d1-Before-update.tar.zst"},
		{"../../etc", "molo-d1-etc.tar.zst"},
		{"Снимок", "molo-d1-snapshot.tar.zst"},
	}
	for _, tt := range tests {
		if got := archiveName("d1", devices.Snapshot{Label: tt.label, CreatedAt: at}); got != tt.want {
			t.Errorf("archiveName(%q) = %q, want %q", tt.label, got, tt.want)
		}
	}
}
