package integrations

import (
	"context"
	"errors"
	"testing"

	"github.com/holtdroid/molo/internal/db"
)

func TestIntegrations(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		off   bool
		set   *bool
		want  State
		error error
	}{
		{"default on", false, nil, State{Enabled: true, Achievements: true, Relay: true, UpdateCheck: true}, nil},
		{"achievements paused", false, new(false), State{Enabled: true, Relay: true, UpdateCheck: true}, nil},
		{"achievements back on", false, new(true), State{Enabled: true, Achievements: true, Relay: true, UpdateCheck: true}, nil},
		{"off", true, nil, State{Locked: true}, nil},
		{"off refuses changes", true, new(true), State{Locked: true}, ErrLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := db.OpenMemory(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			s := New(d, tt.off)
			if tt.set != nil {
				if _, err := s.SetAchievements(ctx, *tt.set); !errors.Is(err, tt.error) {
					t.Fatalf("err = %v", err)
				}
			}
			got, err := s.State(ctx)
			if err != nil || got != tt.want {
				t.Fatalf("state = %+v, %v", got, err)
			}
		})
	}
}
