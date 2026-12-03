package devices_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/provider"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func reconcile(t *testing.T, c *devices.Client) int {
	t.Helper()
	n, err := c.Reconcile(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func get(t *testing.T, c *devices.Client, id string) devices.Device {
	t.Helper()
	d, err := c.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestReconcileFollowsIntent(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 4)
	c := devices.New(p, devices.Options{})
	always, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	lazy, err := c.Create(ctx, devices.Spec{Name: "lazy", Mode: devices.ModeOnDemand})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, always.ID, devices.StateRunning)

	steps := []struct {
		name    string
		act     func() error
		started int
		state   map[string]devices.State
		asleep  bool
	}{
		{"running is left alone", func() error { return nil }, 0, map[string]devices.State{always.ID: devices.StateRunning, lazy.ID: devices.StateStopped}, false},
		{"stopped by the provider is started", func() error { _, err := p.StopDevice(ctx, always.ID); return err }, 1, map[string]devices.State{always.ID: devices.StateRunning}, false},
		{"put to sleep stays asleep", func() error { _, err := c.Stop(ctx, always.ID); return err }, 0, map[string]devices.State{always.ID: devices.StateStopped}, true},
		{"on-demand stays stopped", func() error { _, err := c.Stop(ctx, lazy.ID); return err }, 0, map[string]devices.State{lazy.ID: devices.StateStopped}, true},
		{"woken is kept running", func() error {
			if _, err := c.Start(ctx, always.ID); err != nil {
				return err
			}
			waitState(t, c, always.ID, devices.StateRunning)
			_, err := p.StopDevice(ctx, always.ID)
			return err
		}, 1, map[string]devices.State{always.ID: devices.StateRunning}, false},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			if err := s.act(); err != nil {
				t.Fatal(err)
			}
			if n := reconcile(t, c); n != s.started {
				t.Fatalf("started %d, want %d", n, s.started)
			}
			for id, want := range s.state {
				waitState(t, c, id, want)
			}
			if d := get(t, c, always.ID); d.Asleep != s.asleep || d.Retry != nil {
				t.Fatalf("always-on = %+v", d)
			}
			if d := get(t, c, lazy.ID); d.Asleep {
				t.Fatal("an on-demand device reports asleep")
			}
		})
	}
}

func TestSleepSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 2)
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := devices.DBSleep{DB: d, Now: time.Now}
	tests := []struct {
		name    string
		sleep   devices.SleepStore
		started int
	}{
		{"database", store, 0},
		{"memory forgets", nil, 1},
	}
	first := devices.New(p, devices.Options{Sleep: store})
	dev, err := first.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Stop(ctx, dev.ID); err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restarted := devices.New(p, devices.Options{Sleep: tt.sleep})
			if n := reconcile(t, restarted); n != tt.started {
				t.Fatalf("started %d, want %d", n, tt.started)
			}
		})
	}
}

func TestReconcileBacksOff(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 1)
	clk := newClock()
	c := devices.New(p, devices.Options{Now: clk.Now})
	if _, err := p.PutDevice(ctx, "squatter", contract.DeviceSpec{Owner: "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.StartDevice(ctx, "squatter"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PutDevice(ctx, "mine", contract.DeviceSpec{Name: "mine", Owner: devices.Owner, Mode: contract.DeviceAlwaysOn}); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		after    time.Duration
		attempts int
		wait     time.Duration
	}{
		{0, 1, 30 * time.Second},
		{10 * time.Second, 1, 20 * time.Second},
		{20 * time.Second, 2, time.Minute},
		{59 * time.Second, 2, time.Second},
		{time.Second, 3, 2 * time.Minute},
		{2 * time.Minute, 4, 4 * time.Minute},
		{4 * time.Minute, 5, 8 * time.Minute},
		{8 * time.Minute, 6, 15 * time.Minute},
		{15 * time.Minute, 7, 15 * time.Minute},
	}
	for i, s := range steps {
		clk.Add(s.after)
		if n := reconcile(t, c); n != 0 {
			t.Fatalf("step %d: started %d", i, n)
		}
		r := get(t, c, "mine").Retry
		if r == nil || r.Attempts != s.attempts || !r.NextAttemptAt.Equal(clk.Now().Add(s.wait)) || !strings.Contains(r.Reason, "no free slot") {
			t.Fatalf("step %d: retry = %+v, want %d attempts, next in %s", i, r, s.attempts, s.wait)
		}
	}

	if _, err := p.StopDevice(ctx, "squatter"); err != nil {
		t.Fatal(err)
	}
	clk.Add(15 * time.Minute)
	if n := reconcile(t, c); n != 1 {
		t.Fatalf("started %d once there is room", n)
	}
	waitState(t, c, "mine", devices.StateRunning)
	reconcile(t, c)
	if r := get(t, c, "mine").Retry; r != nil {
		t.Fatalf("retry after running = %+v", r)
	}
}

func TestReconcileLeavesStartingAlone(t *testing.T) {
	ctx := context.Background()
	base, err := provider.StartFake(t.Context(), 2, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := contract.NewProviderClient(base, nil)
	c := devices.New(p, devices.Options{})
	d, err := c.Create(ctx, devices.Spec{Name: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	if n := reconcile(t, c); n != 0 {
		t.Fatalf("started %d", n)
	}
	if got := get(t, c, d.ID); got.State != devices.StateStarting || got.Retry != nil {
		t.Fatalf("device = %+v", got)
	}
}

func TestRunReconcilesUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := fakeProvider(t, 2)
	ticks := make(chan time.Time)
	var waits atomic.Int32
	c := devices.New(p, devices.Options{After: func(time.Duration) <-chan time.Time { waits.Add(1); return ticks }})
	d, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	var started atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, func(n int) { started.Add(int32(n)) })
	}()
	for waits.Load() < 1 {
		time.Sleep(time.Millisecond)
	}
	if _, err := p.StopDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	ticks <- time.Time{}
	for waits.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	if started.Load() != 1 {
		t.Fatalf("started = %d", started.Load())
	}
	waitState(t, c, d.ID, devices.StateRunning)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestAgentURLCache(t *testing.T) {
	ctx := context.Background()
	base, err := provider.StartFake(t.Context(), 2, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse(base)
	var gets atomic.Int32
	rp := httputil.NewSingleHostReverseProxy(target)
	counting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/devices/") {
			gets.Add(1)
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(counting.Close)
	clk := newClock()
	c := devices.New(contract.NewProviderClient(counting.URL, nil), devices.Options{Now: clk.Now})
	d, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)

	steps := []struct {
		name  string
		act   func()
		calls int
		gets  int32
		err   error
	}{
		{"first call asks the provider", func() {}, 1, 1, nil},
		{"calls within the ttl are cached", func() { clk.Add(time.Second) }, 20, 0, nil},
		{"after the ttl it asks again", func() { clk.Add(2 * time.Second) }, 5, 1, nil},
		{"sleep drops the entry", func() {
			if _, err := c.Stop(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
		}, 3, 3, devices.ErrNotRunning},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			s.act()
			gets.Store(0)
			for range s.calls {
				u, err := c.AgentURL(ctx, d.ID)
				if !errors.Is(err, s.err) || (err == nil && u == "") {
					t.Fatalf("agent url = %q, %v", u, err)
				}
			}
			if got := gets.Load(); got != s.gets {
				t.Fatalf("provider calls = %d, want %d", got, s.gets)
			}
		})
	}
}
