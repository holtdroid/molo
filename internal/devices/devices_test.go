package devices

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSpecNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Spec
		want Spec
		ok   bool
	}{
		{"default mode", Spec{Name: " Pixel "}, Spec{Name: "Pixel", Mode: ModeAlwaysOn}, true},
		{"on-demand", Spec{Name: "a", Mode: ModeOnDemand}, Spec{Name: "a", Mode: ModeOnDemand}, true},
		{"empty name", Spec{Name: "  "}, Spec{}, false},
		{"long name", Spec{Name: strings.Repeat("я", MaxNameLen+1)}, Spec{}, false},
		{"unicode at limit", Spec{Name: strings.Repeat("я", MaxNameLen)}, Spec{Name: strings.Repeat("я", MaxNameLen), Mode: ModeAlwaysOn}, true},
		{"bad mode", Spec{Name: "a", Mode: "scheduled"}, Spec{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Normalize()
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
			if tt.ok && got != tt.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestFake(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	f := NewFake(func() time.Time { return now })
	var p Provider = f

	always, err := p.Create(ctx, Spec{Name: "always"})
	if err != nil || always.State != StateRunning || always.StartedAt == nil {
		t.Fatalf("always-on = %+v, %v", always, err)
	}
	now = now.Add(time.Second)
	lazy, err := p.Create(ctx, Spec{Name: "lazy", Mode: ModeOnDemand})
	if err != nil || lazy.State != StateStopped {
		t.Fatalf("on-demand = %+v, %v", lazy, err)
	}
	if _, err := p.Create(ctx, Spec{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid spec: %v", err)
	}
	list, _ := p.List(ctx)
	if len(list) != 2 || list[0].ID != always.ID || list[1].ID != lazy.ID {
		t.Fatalf("list = %+v", list)
	}

	steps := []struct {
		name string
		op   func(string) (Device, error)
		id   string
		want State
		err  error
	}{
		{"wake", func(id string) (Device, error) { return p.Start(ctx, id) }, lazy.ID, StateRunning, nil},
		{"wake again", func(id string) (Device, error) { return p.Start(ctx, id) }, lazy.ID, StateRunning, nil},
		{"sleep", func(id string) (Device, error) { return p.Stop(ctx, id) }, lazy.ID, StateStopped, nil},
		{"get", func(id string) (Device, error) { return p.Get(ctx, id) }, lazy.ID, StateStopped, nil},
		{"wake unknown", func(id string) (Device, error) { return p.Start(ctx, id) }, "dev_nope", "", ErrNotFound},
		{"sleep unknown", func(id string) (Device, error) { return p.Stop(ctx, id) }, "dev_nope", "", ErrNotFound},
		{"get unknown", func(id string) (Device, error) { return p.Get(ctx, id) }, "dev_nope", "", ErrNotFound},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			d, err := s.op(s.id)
			if !errors.Is(err, s.err) || d.State != s.want {
				t.Fatalf("%+v, %v", d, err)
			}
		})
	}

	if err := p.Delete(ctx, always.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(ctx, always.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if list, _ := p.List(ctx); len(list) != 1 {
		t.Fatalf("list after delete = %+v", list)
	}
}
