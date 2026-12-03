package activity_test

import (
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
)

func TestRing(t *testing.T) {
	h := activity.New(3, func() time.Time { return time.Unix(0, 0) })
	for range 5 {
		h.Publish(activity.Event{Device: "a", Type: activity.TypeStep, Status: activity.StatusOK})
	}
	h.Publish(activity.Event{Device: "b", Type: activity.TypeCall, Status: activity.StatusOK})
	tests := []struct {
		device string
		since  int64
		ids    []int64
	}{
		{"a", 0, []int64{3, 4, 5}},
		{"a", 4, []int64{5}},
		{"a", 5, nil},
		{"b", 0, []int64{6}},
		{"c", 0, nil},
	}
	for _, tt := range tests {
		got := h.Since(tt.device, tt.since)
		if len(got) != len(tt.ids) {
			t.Fatalf("%s since %d: %+v", tt.device, tt.since, got)
		}
		for i, e := range got {
			if e.ID != tt.ids[i] || e.Device != tt.device {
				t.Fatalf("%s since %d: %+v", tt.device, tt.since, got)
			}
		}
	}
}

func TestSubscribeAndControl(t *testing.T) {
	h := activity.New(0, nil)
	h.Publish(activity.Event{Device: "a", Type: activity.TypeCall, Status: activity.StatusRunning})
	past, ch, cancel := h.Subscribe("a", 0)
	defer cancel()
	if len(past) != 1 {
		t.Fatalf("past = %+v", past)
	}
	owner := activity.Actor{Kind: activity.ActorOwner, Name: "owner"}
	tests := []struct {
		set    activity.Control
		status activity.Status
	}{
		{activity.Paused, activity.StatusPaused},
		{activity.Stopped, activity.StatusStopped},
		{activity.Running, activity.StatusRunning},
	}
	for _, tt := range tests {
		h.SetControl("a", tt.set, owner)
		if got := h.Control("a"); got != tt.set {
			t.Fatalf("control = %s, want %s", got, tt.set)
		}
		select {
		case e := <-ch:
			if e.Type != activity.TypeControl || e.Status != tt.status || e.Actor != owner {
				t.Fatalf("event = %+v", e)
			}
		case <-time.After(time.Second):
			t.Fatal("no event")
		}
	}
	if h.Control("b") != activity.Running {
		t.Fatal("devices start running")
	}
}
