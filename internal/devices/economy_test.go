package devices_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
)

func TestConstrained(t *testing.T) {
	const gib = int64(1 << 30)
	for _, tt := range []struct {
		name  string
		host  contract.HostInfo
		slots int
		want  bool
	}{
		{"small vps", contract.HostInfo{Cores: 2, MemoryTotal: 4 * gib}, 2, true},
		{"memory per slot", contract.HostInfo{Cores: 8, MemoryTotal: 8 * gib}, 4, true},
		{"two cores", contract.HostInfo{Cores: 2, MemoryTotal: 16 * gib}, 1, true},
		{"roomy", contract.HostInfo{Cores: 8, MemoryTotal: 16 * gib}, 2, false},
		{"unknown host", contract.HostInfo{}, 2, false},
		{"no slots", contract.HostInfo{Cores: 4, MemoryTotal: 3 * gib}, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := devices.Constrained(tt.host, tt.slots)
			if got != tt.want || (reason != "") != tt.want {
				t.Fatalf("Constrained = %v %q, want %v", got, reason, tt.want)
			}
		})
	}
}

type animations struct {
	mu     sync.Mutex
	scales []float64
}

func (a *animations) update(_ context.Context, _ string, in contract.DeviceSettings) (contract.DeviceState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.AnimationScale != nil {
		a.scales = append(a.scales, *in.AnimationScale)
	}
	return contract.DeviceState{}, nil
}

func (a *animations) got() []float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]float64(nil), a.scales...)
}

func TestEconomyMode(t *testing.T) {
	ctx := t.Context()
	anim := &animations{}
	c := devices.New(fakeProvider(t, 2), devices.Options{UpdateDevice: anim.update})

	on, off := true, false
	d, err := c.Create(ctx, devices.Spec{Name: "small", Economy: &on})
	if err != nil || !d.Economy {
		t.Fatalf("create with economy: %+v, %v", d, err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	plain, err := c.Create(ctx, devices.Spec{Name: "big", Economy: &off})
	if err != nil || plain.Economy {
		t.Fatalf("create without economy: %+v, %v", plain, err)
	}
	waitState(t, c, plain.ID, devices.StateRunning)

	for range 2 {
		if err := c.SweepEconomy(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := anim.got(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("sweep set animation scales %v, want one 0", got)
	}

	d, err = c.SetEconomy(ctx, d.ID, false)
	if err != nil || d.Economy {
		t.Fatalf("economy off: %+v, %v", d, err)
	}
	if got := anim.got(); len(got) != 2 || got[1] != 1 {
		t.Fatalf("turning economy off set %v, want animations back at 1", got)
	}
	plain, err = c.SetEconomy(ctx, plain.ID, true)
	if err != nil || !plain.Economy {
		t.Fatalf("economy on: %+v, %v", plain, err)
	}
	if got := anim.got(); len(got) != 3 || got[2] != 0 {
		t.Fatalf("turning economy on set %v, want animations off", got)
	}
	if again, err := c.Get(ctx, plain.ID); err != nil || !again.Economy {
		t.Fatalf("economy is kept in the device's spec: %+v, %v", again, err)
	}

	host, slots, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := devices.Constrained(host, slots)
	info, err := c.Info(ctx)
	if err != nil || info.Constrained != want {
		t.Fatalf("info constrained %v, want %v (%v)", info.Constrained, want, err)
	}
}

func TestSweepPrepare(t *testing.T) {
	ctx := t.Context()
	var mu sync.Mutex
	calls := map[string]int{}
	fail := true
	c := devices.New(fakeProvider(t, 2), devices.Options{Prepare: func(_ context.Context, id, agentURL string) error {
		mu.Lock()
		defer mu.Unlock()
		calls[id]++
		if agentURL == "" {
			t.Errorf("no agent URL for %s", id)
		}
		if fail {
			return errors.New("not yet")
		}
		return nil
	}})
	d, err := c.Create(ctx, devices.Spec{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	for range 4 {
		if err := c.SweepPrepare(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if calls[d.ID] != 3 {
		t.Fatalf("a failing prepare ran %d times, want 3 tries", calls[d.ID])
	}

	fail = false
	e, err := c.Create(ctx, devices.Spec{Name: "b"})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, c, e.ID, devices.StateRunning)
	for range 3 {
		if err := c.SweepPrepare(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if calls[e.ID] != 1 {
		t.Fatalf("a successful prepare ran %d times in one run, want once", calls[e.ID])
	}
}
