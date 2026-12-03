package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/counters"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/hub/hubtest"
	"github.com/holtdroid/molo/moloid"
)

const phrase = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"

func TestNextDaily(t *testing.T) {
	last := time.Date(2026, 12, 2, 23, 59, 0, 0, time.UTC)
	tests := []struct {
		name     string
		last     time.Time
		instance string
	}{
		{"late evening", last, "in_a"},
		{"just after midnight", time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC), "in_b"},
		{"other zone", last.In(time.FixedZone("x", 5*3600)), "in_c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NextDaily(tt.last, tt.instance)
			day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
			if got.Before(day.Add(WindowStart)) || !got.Before(day.Add(WindowStart+WindowLength)) {
				t.Fatalf("next = %s", got)
			}
			if !got.Equal(NextDaily(tt.last, tt.instance)) {
				t.Fatal("not stable")
			}
		})
	}
	if !NextDaily(time.Time{}, "in_a").IsZero() {
		t.Fatal("never sent must be due at once")
	}
}

func TestBackoff(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 0, 1: time.Minute, 2: 2 * time.Minute, 4: 8 * time.Minute, 10: MaxBackoff, 100: MaxBackoff} {
		if got := Backoff(n); got != want {
			t.Errorf("Backoff(%d) = %s, want %s", n, got, want)
		}
	}
}

type env struct {
	hub      *hubtest.Hub
	client   *Client
	counters *counters.Store
	now      time.Time
	enabled  bool
	id       *moloid.Identity
	unlocked []string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	id, err := moloid.FromMnemonic(phrase)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{now: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), enabled: true, id: id}
	clock := func() time.Time { return e.now }
	e.hub = hubtest.New(clock)
	t.Cleanup(e.hub.Close)
	e.counters = counters.New(d, clock, nil)
	e.client = New(Options{
		URL: e.hub.URL, DB: d, Counters: e.counters, Version: "test", Now: clock,
		Identity: func() *moloid.Identity { return e.id },
		Enabled:  func(context.Context) (bool, error) { return e.enabled, nil },
		OnUnlock: func(_ context.Context, u []hubapi.Unlock) {
			for _, x := range u {
				e.unlocked = append(e.unlocked, x.ID)
			}
		},
	})
	return e
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if err := e.counters.Add(ctx, "devices.created", 1); err != nil {
		t.Fatal(err)
	}
	if err := e.counters.Gauge(ctx, "devices.count", 3); err != nil {
		t.Fatal(err)
	}
	if err := e.client.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"start.first-drop", "start.hello-device", "devices.little-herd"}; !slices.Equal(e.unlocked, want) {
		t.Fatalf("unlocked = %v", e.unlocked)
	}
	raw, at, err := e.client.LastBatch(ctx)
	if err != nil || !at.Equal(e.now) {
		t.Fatalf("last batch at %s: %v", at, err)
	}
	var sent hubapi.Batch
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Seq != 1 || len(sent.Days) != 1 || sent.Days[0].Counters["devices.created"] != 1 || sent.Instance == "" {
		t.Fatalf("batch = %s", raw)
	}
	cache, err := e.client.Cached(ctx)
	if err != nil || cache.State == nil || len(cache.State.Unlocked) != 3 || cache.Catalog.Version != 1 || !cache.SyncedAt.Equal(e.now) {
		t.Fatalf("cache = %+v, %v", cache, err)
	}

	e.now = e.now.Add(time.Minute)
	if err := e.client.Sync(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := len(e.hub.Requests); n != 3 {
		t.Fatalf("early sync within 10 minutes went out: %v", e.hub.Requests)
	}
	e.now = e.now.Add(EarlyEvery)
	if err := e.client.Sync(ctx, true); err != nil {
		t.Fatal(err)
	}
	if len(e.hub.Batches) != 1 {
		t.Fatalf("empty batch sent: %d", len(e.hub.Batches))
	}

	if due, _ := e.client.Due(ctx); due {
		t.Fatal("due right after a sync")
	}
	e.now = time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC)
	if due, _ := e.client.Due(ctx); !due {
		t.Fatal("not due the next morning")
	}
}

func TestWorthSending(t *testing.T) {
	tests := []struct {
		name string
		days []hubapi.Day
		want bool
	}{
		{"nothing", nil, false},
		{"today's gauges only", []hubapi.Day{{Date: "2026-12-03", Online: true, Gauges: map[string]int64{"devices.count": 1}}}, false},
		{"today's counters", []hubapi.Day{{Date: "2026-12-03", Counters: map[string]int64{"devices.created": 1}}}, true},
		{"yesterday's gauges", []hubapi.Day{{Date: "2026-12-02", Online: true}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := worthSending(tt.days, "2026-12-03"); got != tt.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestSyncDisabled(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		noID    bool
	}{
		{"achievements off", false, false},
		{"no identity", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.enabled = tt.enabled
			if tt.noID {
				e.id = nil
			}
			if err := e.client.Sync(context.Background(), false); !errors.Is(err, ErrDisabled) {
				t.Fatalf("err = %v", err)
			}
			if _, err := e.client.Support(context.Background()); !errors.Is(err, ErrDisabled) {
				t.Fatalf("support err = %v", err)
			}
			if len(e.hub.Requests) != 0 {
				t.Fatalf("requests = %v", e.hub.Requests)
			}
		})
	}
}

func TestSyncBackoff(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	_ = e.counters.Add(ctx, "devices.created", 1)
	e.hub.Set(func(h *hubtest.Hub) { h.Fail = http.StatusServiceUnavailable })
	if err := e.client.Sync(ctx, false); err == nil {
		t.Fatal("no error from a failing hub")
	}
	if due, _ := e.client.Due(ctx); due {
		t.Fatal("due during backoff")
	}
	e.hub.Set(func(h *hubtest.Hub) { h.Fail = 0 })
	e.now = e.now.Add(EarlyEvery)
	if err := e.client.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	p, _ := e.counters.Pending(ctx)
	if len(p.Days) != 0 {
		t.Fatalf("pending after send = %+v", p.Days)
	}
}

func TestSyncClockSkew(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	hubNow := e.now.Add(time.Hour)
	e.hub.Close()
	e.hub = hubtest.New(func() time.Time { return hubNow })
	e.client.opts.URL = e.hub.URL
	_ = e.counters.Add(ctx, "devices.created", 1)
	if err := e.client.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(e.hub.Batches) != 1 {
		t.Fatalf("batches = %d", len(e.hub.Batches))
	}
}

func TestSupport(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.hub.Set(func(h *hubtest.Hub) { h.Fail = http.StatusBadGateway })
	if _, err := e.client.Support(ctx); err == nil {
		t.Fatal("no error without a cache")
	}
	e.hub.Set(func(h *hubtest.Hub) { h.Fail = 0 })
	info, err := e.client.Support(ctx)
	if err != nil || len(info.Tips) == 0 {
		t.Fatalf("support = %+v, %v", info, err)
	}
	e.hub.Set(func(h *hubtest.Hub) { h.Fail = http.StatusBadGateway })
	e.now = e.now.Add(time.Hour)
	if info, err := e.client.Support(ctx); err != nil || len(info.Tips) == 0 {
		t.Fatalf("stale support = %+v, %v", info, err)
	}
}
