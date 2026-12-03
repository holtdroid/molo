package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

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
