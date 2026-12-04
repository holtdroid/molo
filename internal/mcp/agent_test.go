package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
)

type scripted struct {
	mu     sync.Mutex
	states []devices.State
	reason string
	agent  string
	starts int
}

func (f *scripted) state() devices.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.states[0]
	if len(f.states) > 1 {
		f.states = f.states[1:]
	}
	return st
}

func (f *scripted) List(ctx context.Context) ([]devices.Device, error) {
	d, err := f.Get(ctx, "d1")
	return []devices.Device{d}, err
}

func (f *scripted) Get(context.Context, string) (devices.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return devices.Device{ID: "d1", Name: "Pixel", Mode: devices.ModeOnDemand, State: f.states[0], Reason: f.reason}, nil
}

func (f *scripted) Start(context.Context, string) (devices.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	return devices.Device{ID: "d1", State: devices.StateStarting}, nil
}

func (f *scripted) UseScreen(string) func() { return func() {} }

func (f *scripted) AgentURL(context.Context, string) (string, error) {
	if f.state() != devices.StateRunning {
		return "", devices.ErrNotRunning
	}
	return f.agent, nil
}

func TestAgentWake(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer agent.Close()
	tests := []struct {
		name    string
		states  []devices.State
		paused  bool
		starts  int
		wantErr string
	}{
		{"running", []devices.State{devices.StateRunning}, false, 0, ""},
		{"asleep", []devices.State{devices.StateStopped, devices.StateStopped, devices.StateStarting, devices.StateRunning}, false, 1, ""},
		{"already starting", []devices.State{devices.StateStarting, devices.StateStarting, devices.StateRunning}, false, 0, ""},
		{"stopping is woken once stopped", []devices.State{
			devices.StateStopping, devices.StateStopping, devices.StateStopped, devices.StateStopped, devices.StateStarting, devices.StateRunning,
		}, false, 1, ""},
		{"a failed start ends the wait", []devices.State{devices.StateStopped, devices.StateStopped, devices.StateStarting, devices.StateFailed}, false, 1, "out of memory"},
		{"pause ends the wait", []devices.State{devices.StateStarting}, true, 0, "paused_by_owner"},
		{"never comes up", []devices.State{devices.StateStarting}, false, 0, errWaking.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &scripted{states: tt.states, reason: "out of memory", agent: agent.URL}
			s := New(Options{Devices: f, Activity: activity.New(0, nil), Poll: time.Millisecond})
			held, err := s.opts.Leases.Acquire(context.Background(), "d1", lease.Request{Kind: lease.KindMCP, ID: "t1", Priority: lease.PriorityMCP})
			if err != nil {
				t.Fatal(err)
			}
			if tt.paused {
				s.opts.Leases.Pause("d1")
			}
			r := &run{s: s, dev: devices.Device{ID: "d1"}, gate: held.Check}
			_, err = s.agent(context.Background(), r.dev, time.Now().Add(200*time.Millisecond), r.haltErr)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if f.starts != tt.starts {
				t.Fatalf("starts = %d, want %d", f.starts, tt.starts)
			}
			if tt.name == "a failed start ends the wait" && errors.Is(err, errWaking) {
				t.Fatal("a failed device is reported as still starting")
			}
		})
	}
}

func TestDoHonoursBudget(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ui") {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer hang.Close()
	budget := 300 * time.Millisecond
	tests := []struct {
		name    string
		observe string
		steps   []map[string]any
	}{
		{"diff before the steps", "diff", []map[string]any{{"back": true}}},
		{"selector wait then observe", "tree", []map[string]any{{"tap": "text=Missing"}}},
		{"timeoutMs above the budget", "tree", []map[string]any{{"wait_for": map[string]any{"ms": 10000.0}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &scripted{states: []devices.State{devices.StateRunning}, agent: hang.URL}
			s := New(Options{Devices: f, Activity: activity.New(0, nil), Poll: 5 * time.Millisecond, Budget: budget})
			start := time.Now()
			res := s.do(context.Background(), caller{}, DoInput{Steps: tt.steps, Observe: tt.observe, TimeoutMS: 50000})
			if took := time.Since(start); took > budget+200*time.Millisecond {
				t.Fatalf("molo_do took %s with a %s budget", took, budget)
			}
			if !res.IsError {
				t.Fatal("a batch that ran out of time is not an error")
			}
		})
	}
}
