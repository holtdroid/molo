package traffic

import (
	"context"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

func TestForgetKeepsApplySerialized(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s, err := New(ctx, Options{DB: d})
	if err != nil {
		t.Fatal(err)
	}
	unlock := s.lock("d1")
	forgotten := make(chan struct{})
	go func() { s.Forget(ctx, "d1"); close(forgotten) }()
	time.Sleep(50 * time.Millisecond)
	second := make(chan struct{})
	go func() { s.lock("d1")(); close(second) }()
	select {
	case <-second:
		t.Fatal("a second apply ran while the first held the device's lock")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	<-forgotten
	<-second
}

func TestSetModeHoldsDeviceLock(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s, err := New(ctx, Options{DB: d})
	if err != nil {
		t.Fatal(err)
	}
	unlock := s.lock("d1")
	stored := make(chan struct{})
	go func() { _ = s.store(ctx, "d1", ModeAlways); close(stored) }()
	time.Sleep(50 * time.Millisecond)
	rows, err := d.ListDeviceTraffic(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 || s.Mode("d1") != ModeOff {
		t.Fatalf("a mode change ran while another held the device's lock: rows %v, mode %s", rows, s.Mode("d1"))
	}
	unlock()
	<-stored
	if s.Mode("d1") != ModeAlways {
		t.Fatalf("mode %s", s.Mode("d1"))
	}
}
