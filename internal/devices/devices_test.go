package devices_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/provider"
)

func TestSpecNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   devices.Spec
		want devices.Spec
		ok   bool
	}{
		{"default mode", devices.Spec{Name: " Pixel "}, devices.Spec{Name: "Pixel", Mode: devices.ModeAlwaysOn}, true},
		{"on-demand", devices.Spec{Name: "a", Mode: devices.ModeOnDemand}, devices.Spec{Name: "a", Mode: devices.ModeOnDemand}, true},
		{"empty name", devices.Spec{Name: "  "}, devices.Spec{}, false},
		{"long name", devices.Spec{Name: strings.Repeat("я", devices.MaxNameLen+1)}, devices.Spec{}, false},
		{"unicode at limit", devices.Spec{Name: strings.Repeat("я", devices.MaxNameLen)}, devices.Spec{Name: strings.Repeat("я", devices.MaxNameLen), Mode: devices.ModeAlwaysOn}, true},
		{"bad mode", devices.Spec{Name: "a", Mode: "scheduled"}, devices.Spec{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Normalize()
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil && !errors.Is(err, devices.ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
			if tt.ok && got != tt.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func fakeProvider(t *testing.T, slots int) *contract.ProviderClient {
	t.Helper()
	base, err := provider.StartFake(t.Context(), slots, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return contract.NewProviderClient(base, nil)
}

func waitState(t *testing.T, c *devices.Client, id string, want devices.State) devices.Device {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, err := c.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.State == want {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %s, want %s", d.State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 2)
	c := devices.New(p, devices.Options{Android: "16"})

	always, err := c.Create(ctx, devices.Spec{Name: "always"})
	if err != nil || always.State == devices.StateStopped || always.StartedAt == nil || always.Android != "15" || always.AgentPath != "/d/"+always.ID+"/agent" {
		t.Fatalf("always-on = %+v, %v", always, err)
	}
	waitState(t, c, always.ID, devices.StateRunning)
	lazy, err := c.Create(ctx, devices.Spec{Name: "lazy one/2", Mode: devices.ModeOnDemand})
	if err != nil || lazy.State != devices.StateStopped || lazy.StartedAt != nil {
		t.Fatalf("on-demand = %+v, %v", lazy, err)
	}
	if _, err := p.PutDevice(ctx, "someone-else", contract.DeviceSpec{Owner: "other"}); err != nil {
		t.Fatal(err)
	}
	if raw, err := p.GetDevice(ctx, lazy.ID); err != nil || raw.Owner != devices.Owner || raw.Mode != contract.DeviceOnDemand || raw.Name != "lazy one/2" {
		t.Fatalf("provider device = %+v, %v", raw, err)
	}

	steps := []struct {
		name  string
		op    func() (devices.Device, error)
		state devices.State
		err   error
	}{
		{"wake on-demand", func() (devices.Device, error) { return c.Start(ctx, lazy.ID) }, "", nil},
		{"no room for a third", func() (devices.Device, error) { return c.Create(ctx, devices.Spec{Name: "third"}) }, "", devices.ErrNoRoom},
		{"sleep", func() (devices.Device, error) { return c.Stop(ctx, always.ID) }, devices.StateStopped, nil},
		{"sleep twice", func() (devices.Device, error) { return c.Stop(ctx, always.ID) }, devices.StateStopped, nil},
		{"wake unknown", func() (devices.Device, error) { return c.Start(ctx, "missing") }, "", devices.ErrNotFound},
		{"bad id", func() (devices.Device, error) { return c.Get(ctx, "dev_nope") }, "", devices.ErrNotFound},
		{"another owner's", func() (devices.Device, error) { return c.Get(ctx, "someone-else") }, "", devices.ErrNotFound},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			d, err := s.op()
			if !errors.Is(err, s.err) {
				t.Fatalf("err = %v, want %v", err, s.err)
			}
			if s.state != "" && d.State != s.state {
				t.Fatalf("state = %s, want %s", d.State, s.state)
			}
		})
	}
	list, err := c.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != always.ID || list[1].ID != lazy.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	waitState(t, c, lazy.ID, devices.StateRunning)
	if u, err := c.AgentURL(ctx, lazy.ID); err != nil || !strings.Contains(u, "/agents/") {
		t.Fatalf("agent url = %q, %v", u, err)
	}
	if _, err := c.AgentURL(ctx, always.ID); !errors.Is(err, devices.ErrNotRunning) {
		t.Fatalf("stopped agent url: %v", err)
	}

	restarted := devices.New(p, devices.Options{})
	if n, err := restarted.Reconcile(ctx); err != nil || n != 1 {
		t.Fatalf("reconcile = %d, %v", n, err)
	}
	waitState(t, restarted, always.ID, devices.StateRunning)
	if n, err := restarted.Reconcile(ctx); err != nil || n != 0 {
		t.Fatalf("second reconcile = %d, %v", n, err)
	}

	if err := c.Delete(ctx, always.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, always.ID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if err := c.Delete(ctx, "someone-else"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("delete another owner's: %v", err)
	}
}

func TestInfoVersionAndRename(t *testing.T) {
	ctx := context.Background()
	p := fakeProvider(t, 2)
	c := devices.New(p, devices.Options{Android: "16"})

	info, err := c.Info(ctx)
	if err != nil || info.Slots != (devices.Slots{Used: 0, Total: 2}) || info.Default != "15" || len(info.Versions) != 3 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if _, err := c.Create(ctx, devices.Spec{Name: "x", Android: "9"}); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("unknown version: %v", err)
	}
	d, err := c.Create(ctx, devices.Spec{Name: "old", Android: "13"})
	if err != nil || d.Android != "13" {
		t.Fatalf("create = %+v, %v", d, err)
	}
	waitState(t, c, d.ID, devices.StateRunning)
	if info, err := c.Info(ctx); err != nil || info.Slots.Used != 1 {
		t.Fatalf("info after start = %+v, %v", info, err)
	}

	tests := []struct {
		name, id, to string
		err          error
	}{
		{"rename", d.ID, "  New name ", nil},
		{"empty", d.ID, " ", devices.ErrInvalid},
		{"unknown", "missing", "x", devices.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.Rename(ctx, tt.id, tt.to)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v", err)
			}
			if err == nil && (got.Name != "New name" || got.Android != "13" || got.State != devices.StateRunning) {
				t.Fatalf("renamed = %+v", got)
			}
		})
	}
}
