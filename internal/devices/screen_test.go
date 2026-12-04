package devices_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
)

type screenTimers struct {
	mu    sync.Mutex
	fires []chan time.Time
	offs  chan string
}

func newScreenTimers() *screenTimers { return &screenTimers{offs: make(chan string, 16)} }

func (s *screenTimers) after(d time.Duration) <-chan time.Time {
	if d != devices.ScreenOffDelay {
		panic(d)
	}
	ch := make(chan time.Time, 1)
	s.mu.Lock()
	s.fires = append(s.fires, ch)
	s.mu.Unlock()
	return ch
}

func (s *screenTimers) armed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.fires)
}

func (s *screenTimers) fire() {
	s.mu.Lock()
	fires := s.fires
	s.fires = nil
	s.mu.Unlock()
	for _, ch := range fires {
		ch <- time.Time{}
	}
}

func (s *screenTimers) screenOff(_ context.Context, agentURL string) error {
	s.offs <- agentURL
	return nil
}

func (s *screenTimers) expectOff(t *testing.T, want bool) {
	t.Helper()
	wait := 100 * time.Millisecond
	if want {
		wait = 5 * time.Second
	}
	select {
	case <-s.offs:
		if !want {
			t.Fatal("the screen went off")
		}
	case <-time.After(wait):
		if want {
			t.Fatal("the screen did not go off")
		}
	}
}

func TestScreenOffWhenNobodyWatches(t *testing.T) {
	ctx := context.Background()
	d0, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d0.Close() })
	tm := newScreenTimers()
	c := devices.New(fakeProvider(t, 2), devices.Options{
		ScreenAfter: tm.after, ScreenOff: tm.screenOff, Screens: devices.DBScreen{DB: d0},
	})
	d, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	if !d.ScreenOff {
		t.Fatal("screen-off is on by default")
	}
	waitState(t, c, d.ID, devices.StateRunning)

	if err := c.SweepScreens(ctx); err != nil {
		t.Fatal(err)
	}
	if tm.armed() != 1 {
		t.Fatalf("sweep armed %d timers", tm.armed())
	}
	tm.fire()
	tm.expectOff(t, true)
	if err := c.SweepScreens(ctx); err != nil || tm.armed() != 0 {
		t.Fatalf("sweep re-armed a screen that is off: %d, %v", tm.armed(), err)
	}

	release := c.Watch(d.ID)
	second := c.Watch(d.ID)
	release()
	if tm.armed() != 0 {
		t.Fatal("armed while someone still watches")
	}
	second()
	second()
	if tm.armed() != 1 {
		t.Fatalf("armed %d after the last viewer left", tm.armed())
	}
	back := c.Watch(d.ID)
	tm.fire()
	tm.expectOff(t, false)
	back()
	tm.fire()
	tm.expectOff(t, true)

	c.UseScreen(d.ID)()
	c.UseScreen(d.ID)()
	tm.fire()
	tm.expectOff(t, true)
	tm.expectOff(t, false)

	call := c.UseScreen(d.ID)
	c.Watch(d.ID)()
	tm.fire()
	tm.expectOff(t, false)
	call()
	tm.fire()
	tm.expectOff(t, true)

	got, err := c.SetScreenOff(ctx, d.ID, false)
	if err != nil || got.ScreenOff {
		t.Fatalf("turn off: %+v, %v", got, err)
	}
	c.UseScreen(d.ID)()
	tm.fire()
	tm.expectOff(t, false)
	if err := c.SweepScreens(ctx); err != nil || tm.armed() != 0 {
		t.Fatalf("sweep armed a device that keeps its screen: %d, %v", tm.armed(), err)
	}
	if got, err := c.SetScreenOff(ctx, d.ID, true); err != nil || !got.ScreenOff || tm.armed() != 1 {
		t.Fatalf("turn on: %+v, %v, armed %d", got, err, tm.armed())
	}
	tm.fire()
	tm.expectOff(t, true)

	if _, err := c.SetScreenOff(ctx, d.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if rows, err := d0.ListDeviceScreen(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("setting left after delete: %v, %v", rows, err)
	}
	if _, err := c.SetScreenOff(ctx, "missing", true); err == nil {
		t.Fatal("screen-off of a missing device")
	}
}

func TestScreenOffSkipsSleepingDevice(t *testing.T) {
	ctx := context.Background()
	tm := newScreenTimers()
	c := devices.New(fakeProvider(t, 2), devices.Options{ScreenAfter: tm.after, ScreenOff: tm.screenOff})
	d, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	c.Watch(d.ID)()
	if _, err := c.Stop(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateStopped)
	tm.fire()
	tm.expectOff(t, false)
}
