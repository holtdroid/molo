package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
)

func TestIdleSleep(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { envIdentity(c); c.Devices.IdleTimeout = 15 * time.Minute })
	h.setClock(time.Now().UTC())
	b := signedInBrowser(t, h)
	create := func(name, mode string) devices.Device {
		rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": name, "mode": mode})
		b.expect(rec, http.StatusCreated)
		return decode[devices.Device](t, rec)
	}
	always := create("Always", "always-on")
	lazy := create("Lazy", "on-demand")
	watched := create("Watched", "on-demand")
	if lazy.Idle == nil || *lazy.Idle != 900 || always.Idle != nil {
		t.Fatalf("idle timeouts: %v, %v", lazy.Idle, always.Idle)
	}
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/"+always.ID, map[string]any{"idleTimeout": 600}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/"+lazy.ID, map[string]any{"idleTimeout": 30}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/"+lazy.ID, map[string]any{}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/"+always.ID, map[string]any{"name": "Renamed", "idleTimeout": 600}), http.StatusUnprocessableEntity)
	if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+always.ID, nil)); got.Name != "Always" {
		t.Fatalf("a rejected update renamed the device: %+v", got)
	}
	rec := b.do(http.MethodPatch, "/api/v1/devices/"+watched.ID, map[string]any{"idleTimeout": 600})
	b.expect(rec, http.StatusOK)
	if got := decode[devices.Device](t, rec); got.Idle == nil || *got.Idle != 600 || got.Name != "Watched" {
		t.Fatalf("patched = %+v", got)
	}
	for _, d := range []devices.Device{lazy, watched} {
		b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/wake", nil), http.StatusOK)
	}
	for _, d := range []devices.Device{always, lazy, watched} {
		b.waitDevice(d.ID, devices.StateRunning)
	}
	lazyRun := b.waitDevice(lazy.ID, devices.StateRunning)

	srv := httptest.NewServer(h.app.Handler())
	defer srv.Close()
	header := http.Header{}
	for _, c := range b.cookies {
		header.Add("Cookie", c.String())
	}
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+watched.AgentPath+"/display/scrcpy", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := ws.Read(ctx); err != nil {
		t.Fatal(err)
	}

	sleep := func() map[string]bool {
		stopped, err := h.app.opts.Devices.SleepIdle(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, d := range stopped {
			out[d.ID] = true
		}
		return out
	}
	start := h.clock()
	steps := []struct {
		name    string
		at      time.Duration
		stopped []string
	}{
		{"nothing sleeps before the timeout", 14 * time.Minute, nil},
		{"the idle on-demand device sleeps, not the watched or always-on one", 2 * time.Hour, []string{lazy.ID}},
	}
	for _, s := range steps {
		h.setClock(start.Add(s.at))
		got := sleep()
		if len(got) != len(s.stopped) {
			t.Fatalf("%s: stopped %v, want %v", s.name, got, s.stopped)
		}
		for _, id := range s.stopped {
			if !got[id] {
				t.Fatalf("%s: stopped %v, want %v", s.name, got, s.stopped)
			}
		}
	}
	if d := b.waitDevice(lazy.ID, devices.StateStopped); d.Asleep {
		t.Fatalf("lazy = %+v", d)
	}
	for _, d := range []devices.Device{always, watched} {
		if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+d.ID, nil)); got.State != devices.StateRunning {
			t.Fatalf("%s = %s", d.Name, got.State)
		}
	}
	if want := int64(h.clock().Sub(*lazyRun.StartedAt) / time.Minute); h.counter("devices.online_minutes") < want {
		t.Fatalf("online minutes %d, want at least %d", h.counter("devices.online_minutes"), want)
	}
	events := h.app.opts.Activity.Since(lazy.ID, 0)
	if len(events) != 1 || events[0].Type != activity.TypePower || events[0].Actor.Kind != activity.ActorServer || events[0].Action != "idle-sleep" {
		t.Fatalf("events = %+v", events)
	}
	if !strings.Contains(h.logs.String(), "went to sleep") {
		t.Fatal("no log line for the idle sleep")
	}

	_ = ws.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.setClock(h.clock().Add(11 * time.Minute))
		if sleep()[watched.ID] {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the watched device never slept after the screen closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	rec = b.do(http.MethodPost, "/api/v1/devices/"+lazy.ID+"/wake", nil)
	b.expect(rec, http.StatusOK)
	b.waitDevice(lazy.ID, devices.StateRunning)
}

type actionRecorder struct {
	mu    sync.Mutex
	paths []string
}

func (r *actionRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.paths = append(r.paths, req.Method+" "+req.URL.Path)
	r.mu.Unlock()
	return http.DefaultTransport.RoundTrip(req)
}

func TestScreenOffSettingAndPanelWake(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"})
	b.expect(rec, http.StatusCreated)
	d := decode[devices.Device](t, rec)
	if !d.ScreenOff {
		t.Fatalf("screen-off is on by default: %+v", d)
	}
	b.waitDevice(d.ID, devices.StateRunning)
	rec = b.do(http.MethodPatch, "/api/v1/devices/"+d.ID, map[string]any{"screenOff": false})
	b.expect(rec, http.StatusOK)
	if got := decode[devices.Device](t, rec); got.ScreenOff || got.Name != "Pixel" {
		t.Fatalf("after turning it off: %+v", got)
	}
	if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+d.ID, nil)); got.ScreenOff {
		t.Fatalf("setting not kept: %+v", got)
	}
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/nope", map[string]any{"screenOff": true}), http.StatusNotFound)

	agent := &actionRecorder{}
	h.app.opts.AgentHTTP = &http.Client{Transport: agent}
	srv := httptest.NewServer(h.app.Handler())
	defer srv.Close()
	header := http.Header{}
	for _, c := range b.cookies {
		header.Add("Cookie", c.String())
	}
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+d.AgentPath+"/display/scrcpy", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	agent.mu.Lock()
	paths := agent.paths
	agent.mu.Unlock()
	if len(paths) != 1 || !strings.HasPrefix(paths[0], "POST ") || !strings.HasSuffix(paths[0], "/v1/device/actions/unlock") {
		t.Fatalf("agent calls before the stream = %v", paths)
	}
}
