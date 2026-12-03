package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/devices"
)

func TestTapPauseHonoursCancellation(t *testing.T) {
	tests := []struct {
		name   string
		cancel bool
		pause  bool
		taps   int
		err    string
	}{
		{"all taps", false, false, 3, ""},
		{"cancelled after the first", true, false, 1, "context canceled"},
		{"paused after the first", false, true, 1, "paused_by_owner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hub := activity.New(0, nil)
			var mu sync.Mutex
			taps := 0
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				mu.Lock()
				taps++
				mu.Unlock()
				if tt.cancel {
					cancel()
				}
				if tt.pause {
					hub.SetControl("d1", activity.Paused, activity.Actor{Kind: activity.ActorOwner})
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{}`))
			}))
			defer agent.Close()
			r := &run{s: New(Options{Activity: hub}), dev: devices.Device{ID: "d1"}, a: contract.NewAgentClient(agent.URL, nil)}
			err := r.exec(ctx, step{verb: "tap", target: target{point: &[2]int{10, 20}}, count: 3}, &activity.Step{})
			if tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
				t.Fatalf("err = %v, want %q", err, tt.err)
			}
			mu.Lock()
			defer mu.Unlock()
			if taps != tt.taps {
				t.Fatalf("taps = %d, want %d", taps, tt.taps)
			}
		})
	}
}
