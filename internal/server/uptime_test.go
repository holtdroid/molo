package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/devices"
)

func (h *harness) counter(key string) int64 {
	h.t.Helper()
	p, err := h.app.opts.Counters.Pending(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	var n int64
	for _, d := range p.Days {
		n += d.Counters[key]
	}
	return n
}

func TestOnlineMinutes(t *testing.T) {
	h := newHarness(t, envIdentity)
	h.now = time.Now().UTC()
	b := signedInBrowser(t, h)
	pixel := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"}))
	pixel = b.waitDevice(pixel.ID, devices.StateRunning)
	start := *pixel.StartedAt
	var tablet devices.Device
	tick := func() { h.app.RecordGauges(context.Background()) }
	steps := []struct {
		name  string
		at    time.Duration
		do    func()
		total int64
	}{
		{"an hour of an always-on device is counted without a sleep", 90 * time.Minute, tick, 90},
		{"the next tick adds only what is new", 150 * time.Minute, tick, 150},
		{"the same minute twice adds nothing", 150*time.Minute + 30*time.Second, tick, 150},
		{"sleep adds the rest of the run", 155 * time.Minute, func() {
			b.expect(b.do(http.MethodPost, "/api/v1/devices/"+pixel.ID+"/sleep", nil), http.StatusOK)
		}, 155},
		{"a second sleep adds nothing", 170 * time.Minute, func() {
			b.expect(b.do(http.MethodPost, "/api/v1/devices/"+pixel.ID+"/sleep", nil), http.StatusOK)
			h.now = time.Now().UTC()
			tablet = decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Tablet"}))
			tablet = b.waitDevice(tablet.ID, devices.StateRunning)
			start = *tablet.StartedAt
		}, 155},
		{"delete of a running device counts its minutes", 30 * time.Minute, func() {
			b.expect(b.do(http.MethodDelete, "/api/v1/devices/"+tablet.ID, nil), http.StatusNoContent)
		}, 185},
	}
	for _, s := range steps {
		h.now = start.Add(s.at)
		s.do()
		if got := h.counter("devices.online_minutes"); got != s.total {
			t.Fatalf("%s: online minutes %d, want %d", s.name, got, s.total)
		}
	}
}
