package server

import (
	"net/http"
	"testing"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/traffic"
)

func TestTraffic(t *testing.T) {
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"})
	b.expect(rec, http.StatusCreated)
	d := decode[devices.Device](t, rec)
	path := "/api/v1/devices/" + d.ID + "/traffic"

	rec = b.do(http.MethodGet, path, nil)
	b.expect(rec, http.StatusOK)
	if st := decode[traffic.State](t, rec); st.Mode != traffic.ModeOff || st.Running {
		t.Fatalf("asleep, off: %+v", st)
	}
	b.expect(b.do(http.MethodGet, path+"/flows", nil), http.StatusConflict)
	b.expect(b.do(http.MethodPut, path, map[string]any{"mode": "sometimes"}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPut, "/api/v1/devices/nope/traffic", map[string]any{"mode": "always"}), http.StatusNotFound)

	rec = b.do(http.MethodPut, path, map[string]any{"mode": "on-demand"})
	b.expect(rec, http.StatusOK)
	if st := decode[traffic.State](t, rec); st.Mode != traffic.ModeOnDemand || st.Running {
		t.Fatalf("on-demand while asleep: %+v", st)
	}
	rec = b.do(http.MethodPost, path+"/capture", nil)
	b.expect(rec, http.StatusOK)
	if st := decode[traffic.State](t, rec); st.Running || st.Inspecting || len(st.Windows) != 1 {
		t.Fatalf("capture while asleep: %+v", st)
	}

	b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/wake", nil), http.StatusOK)
	b.waitDevice(d.ID, devices.StateRunning)
	rec = b.do(http.MethodPost, path+"/capture", map[string]any{"minutes": 5})
	b.expect(rec, http.StatusOK)
	st := decode[traffic.State](t, rec)
	if !st.Running || !st.Available || !st.Inspecting || len(st.Windows) != 1 || st.Windows[0].By != "owner" {
		t.Fatalf("capture: %+v", st)
	}
	rec = b.do(http.MethodGet, path+"/flows?host=api.example.com&limit=5", nil)
	b.expect(rec, http.StatusOK)
	if f := decode[trafficFlows](t, rec); f.Flows == nil {
		t.Fatalf("flows %+v", f)
	}
	b.expect(b.do(http.MethodGet, path+"/flows?status=6xx", nil), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodGet, path+"/flows/mitm.none", nil), http.StatusNotFound)

	rec = b.do(http.MethodDelete, path+"/capture", nil)
	b.expect(rec, http.StatusOK)
	if st := decode[traffic.State](t, rec); st.Inspecting || len(st.Windows) != 0 {
		t.Fatalf("closed: %+v", st)
	}
	rec = b.do(http.MethodPut, path, map[string]any{"mode": "always"})
	b.expect(rec, http.StatusOK)
	if st := decode[traffic.State](t, rec); !st.Inspecting {
		t.Fatalf("always: %+v", st)
	}

	b.expect(b.do(http.MethodDelete, "/api/v1/devices/"+d.ID, nil), http.StatusNoContent)
	if h.app.opts.Traffic.Mode(d.ID) != traffic.ModeOff {
		t.Fatal("a deleted device keeps its traffic mode")
	}
}
