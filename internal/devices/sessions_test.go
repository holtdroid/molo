package devices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/provider"
)

func fakeProvider(t *testing.T, slots int) *contract.ProviderClient {
	t.Helper()
	base, err := provider.StartFake(t.Context(), slots, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return contract.NewProviderClient(base, nil)
}

var artifact = devices.Artifact{URL: "http://apks.example.dev/device.apk", Package: "dev.example.device"}

func waitState(t *testing.T, p devices.Provider, id string, want devices.State) devices.Device {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, err := p.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.State == want {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %s, want %s", d.State, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func sessions(t *testing.T, c contract.Provider) []contract.Session {
	t.Helper()
	list, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	client := fakeProvider(t, 2)
	p := devices.NewSessions(client, artifact, nil)

	always, err := p.Create(ctx, devices.Spec{Name: "always"})
	if err != nil || always.State != devices.StateStarting || always.StartedAt == nil {
		t.Fatalf("always-on = %+v, %v", always, err)
	}
	waitState(t, p, always.ID, devices.StateRunning)
	lazy, err := p.Create(ctx, devices.Spec{Name: "lazy one/2", Mode: devices.ModeOnDemand})
	if err != nil || lazy.State != devices.StateStopped {
		t.Fatalf("on-demand = %+v, %v", lazy, err)
	}
	if got := sessions(t, client); len(got) != 1 || got[0].Owner != devices.SessionOwner || got[0].ArtifactRef != "molo-device/"+always.ID+"/always" {
		t.Fatalf("sessions = %+v", got)
	}

	tests := []struct {
		name     string
		op       func() (devices.Device, error)
		state    devices.State
		sessions int
		err      error
	}{
		{"wake on-demand", func() (devices.Device, error) { return p.Start(ctx, lazy.ID) }, devices.StateStarting, 2, nil},
		{"wake twice keeps one session", func() (devices.Device, error) { return p.Start(ctx, lazy.ID) }, "", 2, nil},
		{"no room for a third", func() (devices.Device, error) {
			d, err := p.Create(ctx, devices.Spec{Name: "third"})
			return d, err
		}, "", 2, devices.ErrNoRoom},
		{"sleep", func() (devices.Device, error) { return p.Stop(ctx, always.ID) }, devices.StateStopped, 1, nil},
		{"sleep twice", func() (devices.Device, error) { return p.Stop(ctx, always.ID) }, devices.StateStopped, 1, nil},
		{"wake unknown", func() (devices.Device, error) { return p.Start(ctx, "dev_missing") }, "", 1, devices.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := tt.op()
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if tt.state != "" && d.State != tt.state {
				t.Fatalf("state = %s, want %s", d.State, tt.state)
			}
			if got := sessions(t, client); len(got) != tt.sessions {
				t.Fatalf("%d sessions, want %d", len(got), tt.sessions)
			}
		})
	}

	list, err := p.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != always.ID || list[1].ID != lazy.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	restored := devices.NewSessions(client, artifact, nil)
	if n, err := restored.Restore(ctx); err != nil || n != 1 {
		t.Fatalf("restore = %d, %v", n, err)
	}
	got, err := restored.Get(ctx, lazy.ID)
	if err != nil || got.Name != "lazy one/2" {
		t.Fatalf("restored = %+v, %v", got, err)
	}

	if err := client.Delete(ctx, sessions(t, client)[0].ID); err != nil {
		t.Fatal(err)
	}
	if d, err := p.Get(ctx, lazy.ID); err != nil || d.State != devices.StateStopped || d.StartedAt != nil {
		t.Fatalf("after the session went away = %+v, %v", d, err)
	}
	if err := p.Delete(ctx, always.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(ctx, always.ID); !errors.Is(err, devices.ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}
