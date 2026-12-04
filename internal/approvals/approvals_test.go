package approvals_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/approvals"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestFlow(t *testing.T) {
	tests := []struct {
		name   string
		act    func(*approvals.Store, *clock, string) error
		status string
	}{
		{"approved", func(s *approvals.Store, _ *clock, id string) error { _, err := s.Decide(id, true); return err }, approvals.Approved},
		{"denied", func(s *approvals.Store, _ *clock, id string) error { _, err := s.Decide(id, false); return err }, approvals.Denied},
		{"expired", func(_ *approvals.Store, c *clock, _ string) error { c.add(approvals.TTL); return nil }, approvals.Expired},
		{"answer after expiry", func(s *approvals.Store, c *clock, id string) error {
			c.add(approvals.TTL + time.Second)
			if _, err := s.Decide(id, true); !errors.Is(err, approvals.ErrDecided) {
				t.Errorf("late decide: %v", err)
			}
			return nil
		}, approvals.Expired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &clock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
			var seen []string
			s := approvals.New(c.now, func(a approvals.Approval) { seen = append(seen, a.Status) })
			a := s.Ask(approvals.Ask{Device: "d1", Agent: "Claude", AgentKind: "agent", Text: "Pay 4.99 €", Step: 2, Call: "x"})
			if a.Status != approvals.Pending || !a.ExpiresAt.Equal(c.now().Add(approvals.TTL)) || len(s.Pending()) != 1 {
				t.Fatalf("asked = %+v", a)
			}
			if err := tt.act(s, c, a.ID); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(a.ID)
			if err != nil || got.Status != tt.status || got.DecidedAt == nil || got.Step != 2 || got.Call != "x" {
				t.Fatalf("got = %+v, %v", got, err)
			}
			if len(s.Pending()) != 0 || len(seen) != 2 || seen[1] != tt.status {
				t.Fatalf("pending %d, changes %v", len(s.Pending()), seen)
			}
			if _, err := s.Decide(a.ID, true); !errors.Is(err, approvals.ErrDecided) {
				t.Fatalf("second decide: %v", err)
			}
			if s.Consume(a.ID) != (tt.status == approvals.Approved) || s.Consume(a.ID) {
				t.Fatal("an approval lets one step through")
			}
			c.add(approvals.TTL + 11*time.Minute)
			s.Ask(approvals.Ask{Device: "d1"})
			if _, err := s.Get(a.ID); !errors.Is(err, approvals.ErrNotFound) {
				t.Fatalf("old answers are pruned: %v", err)
			}
		})
	}
}

func TestWait(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	s := approvals.New(c.now, nil)
	a := s.Ask(approvals.Ask{Device: "d1", Text: "Send"})
	got, err := s.Wait(context.Background(), a.ID, 20*time.Millisecond)
	if err != nil || got.Status != approvals.Pending {
		t.Fatalf("timeout = %+v, %v", got, err)
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		_, _ = s.Decide(a.ID, true)
	}()
	start := time.Now()
	got, err = s.Wait(context.Background(), a.ID, 5*time.Second)
	if err != nil || got.Status != approvals.Approved || time.Since(start) > 2*time.Second {
		t.Fatalf("decided = %+v, %v", got, err)
	}
	if _, err := s.Wait(context.Background(), "ap_nope", time.Millisecond); !errors.Is(err, approvals.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	b := s.Ask(approvals.Ask{Device: "d1", Text: "Send"})
	c.add(approvals.TTL)
	if got, _ := s.Wait(context.Background(), b.ID, time.Second); got.Status != approvals.Expired {
		t.Fatalf("expired wait = %+v", got)
	}
}

func TestUnwatchedRequestsAreDropped(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	var seen []string
	s := approvals.New(c.now, func(a approvals.Approval) { seen = append(seen, a.ID+":"+a.Status) })
	old := s.Ask(approvals.Ask{Device: "d1", Text: "Pay"})
	c.add(approvals.TTL + time.Second)
	fresh := s.Ask(approvals.Ask{Device: "d1", Text: "Pay"})
	want := []string{old.ID + ":pending", old.ID + ":expired", fresh.ID + ":pending"}
	if len(seen) != 3 || seen[0] != want[0] || seen[1] != want[1] || seen[2] != want[2] {
		t.Fatalf("events = %v, want %v", seen, want)
	}
	c.add(approvals.TTL)
	s.Ask(approvals.Ask{Device: "d1", Text: "Pay"})
	if _, err := s.Get(old.ID); !errors.Is(err, approvals.ErrNotFound) {
		t.Fatalf("old request still kept: %v", err)
	}
}
