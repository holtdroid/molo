package devices

import (
	"context"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/provider"
)

func TestReconcileSkipsDeviceInFlight(t *testing.T) {
	ctx := context.Background()
	base, err := provider.StartFake(t.Context(), 2, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	p := contract.NewProviderClient(base, nil)
	if _, err := p.PutDevice(ctx, "busy", contract.DeviceSpec{Owner: Owner, Mode: contract.DeviceAlwaysOn}); err != nil {
		t.Fatal(err)
	}
	c := New(p, Options{})
	tests := []struct {
		name    string
		held    bool
		started int
	}{
		{"owner call in flight", true, 0},
		{"free", false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := c.lock("busy")
			if tt.held {
				m.Lock()
				defer m.Unlock()
			}
			n, err := c.Reconcile(ctx)
			if err != nil || n != tt.started {
				t.Fatalf("started %d, %v; want %d", n, err, tt.started)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	tests := []struct {
		attempts int
		want     time.Duration
	}{
		{1, 30 * time.Second}, {2, time.Minute}, {3, 2 * time.Minute}, {5, 8 * time.Minute}, {6, 15 * time.Minute}, {40, 15 * time.Minute},
	}
	for _, tt := range tests {
		if got := backoff(tt.attempts); got != tt.want {
			t.Errorf("backoff(%d) = %s, want %s", tt.attempts, got, tt.want)
		}
	}
}
