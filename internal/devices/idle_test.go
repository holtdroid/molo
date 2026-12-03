package devices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
)

func TestIdle(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		last    time.Duration
		holds   int
		timeout time.Duration
		want    bool
	}{
		{"used just now", 0, 0, 15 * time.Minute, false},
		{"one second short", 15*time.Minute - time.Second, 0, 15 * time.Minute, false},
		{"exactly the timeout", 15 * time.Minute, 0, 15 * time.Minute, true},
		{"long unused", 3 * time.Hour, 0, 15 * time.Minute, true},
		{"an open screen keeps it awake", 3 * time.Hour, 1, 15 * time.Minute, false},
		{"zero timeout never sleeps", 3 * time.Hour, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := devices.Idle(now.Add(-tt.last), tt.holds, tt.timeout, now); got != tt.want {
				t.Fatalf("Idle = %v, want %v", got, tt.want)
			}
		})
	}
}

func sleepIdle(t *testing.T, c *devices.Client) []string {
	t.Helper()
	stopped, err := c.SleepIdle(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range stopped {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestSleepIdle(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 4)
	clk := &clock{t: time.Now()}
	c := devices.New(p, devices.Options{Now: clk.Now, IdleTimeout: 15 * time.Minute})
	always, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	lazy, err := c.Create(ctx, devices.Spec{Name: "lazy", Mode: devices.ModeOnDemand})
	if err != nil {
		t.Fatal(err)
	}
	if lazy.Idle == nil || *lazy.Idle != 900 || always.Idle != nil {
		t.Fatalf("idle timeouts: lazy %v, always %v", lazy.Idle, always.Idle)
	}
	if _, err := c.SetIdleTimeout(ctx, always.ID, time.Hour); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("idle timeout on always-on = %v", err)
	}
	for _, bad := range []time.Duration{-time.Minute, 30 * time.Second, 25 * time.Hour} {
		if _, err := c.SetIdleTimeout(ctx, lazy.ID, bad); !errors.Is(err, devices.ErrInvalid) {
			t.Fatalf("idle timeout %s = %v", bad, err)
		}
	}
	wake := func() {
		if _, err := c.Start(ctx, lazy.ID); err != nil {
			t.Fatal(err)
		}
		waitState(t, c, lazy.ID, devices.StateRunning)
		waitState(t, c, always.ID, devices.StateRunning)
	}
	var release func()
	steps := []struct {
		name    string
		act     func()
		stopped bool
	}{
		{"woken just now stays up", wake, false},
		{"used within the timeout stays up", func() {
			clk.Add(10 * time.Minute)
			if _, err := c.AgentURL(ctx, lazy.ID); err != nil {
				t.Fatal(err)
			}
			clk.Add(10 * time.Minute)
		}, false},
		{"an open screen keeps it up", func() {
			release = c.Hold(lazy.ID)
			clk.Add(2 * time.Hour)
		}, false},
		{"closing the screen starts the timeout", func() {
			release()
			clk.Add(14 * time.Minute)
		}, false},
		{"idle for the timeout sleeps", func() { clk.Add(time.Minute) }, true},
		{"woken again gets a fresh timeout", func() { wake(); clk.Add(14 * time.Minute) }, false},
		{"its own timeout wins over the default", func() {
			if _, err := c.SetIdleTimeout(ctx, lazy.ID, 0); err != nil {
				t.Fatal(err)
			}
			clk.Add(48 * time.Hour)
		}, false},
		{"a shorter own timeout", func() {
			if _, err := c.SetIdleTimeout(ctx, lazy.ID, 5*time.Minute); err != nil {
				t.Fatal(err)
			}
			clk.Add(5 * time.Minute)
		}, true},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			s.act()
			got := sleepIdle(t, c)
			if s.stopped != (len(got) == 1 && got[0] == lazy.ID) || len(got) > 1 {
				t.Fatalf("stopped %v, want lazy stopped: %v", got, s.stopped)
			}
			if s.stopped {
				d := waitState(t, c, lazy.ID, devices.StateStopped)
				if d.Asleep {
					t.Fatal("an idle sleep set the owner's sleep intent")
				}
			}
			if d := get(t, c, always.ID); d.State != devices.StateRunning {
				t.Fatalf("always-on = %s", d.State)
			}
		})
	}
	if n := reconcile(t, c); n != 0 {
		t.Fatalf("reconcile started %d after an idle sleep", n)
	}
}

func TestSleepIdleGraceAfterRestart(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 2)
	clk := &clock{t: time.Now()}
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	store := devices.DBIdle{DB: d}
	first := devices.New(p, devices.Options{Now: clk.Now, IdleTimeout: 15 * time.Minute, Idle: store})
	lazy, err := first.Create(ctx, devices.Spec{Name: "lazy", Mode: devices.ModeOnDemand})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.SetIdleTimeout(ctx, lazy.ID, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Start(ctx, lazy.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, first, lazy.ID, devices.StateRunning)
	clk.Add(3 * time.Hour)

	restarted := devices.New(p, devices.Options{Now: clk.Now, IdleTimeout: 15 * time.Minute, Idle: store})
	if got := get(t, restarted, lazy.ID); got.Idle == nil || *got.Idle != 1800 {
		t.Fatalf("idle timeout after restart = %v", got.Idle)
	}
	steps := []struct {
		after   time.Duration
		stopped bool
	}{
		{0, false},
		{29 * time.Minute, false},
		{time.Minute, true},
	}
	for i, s := range steps {
		clk.Add(s.after)
		if got := sleepIdle(t, restarted); (len(got) == 1) != s.stopped {
			t.Fatalf("step %d: stopped %v, want %v", i, got, s.stopped)
		}
	}
	if err := restarted.Delete(ctx, lazy.ID); err != nil {
		t.Fatal(err)
	}
	if left, err := store.IdleTimeouts(ctx); err != nil || len(left) != 0 {
		t.Fatalf("idle timeouts after delete = %v, %v", left, err)
	}
}
