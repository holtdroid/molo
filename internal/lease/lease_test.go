package lease_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/lease"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newManager(t *testing.T, d *db.DB) (*lease.Manager, *clock, *[]string) {
	t.Helper()
	c := &clock{now: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	var mu sync.Mutex
	var changes []string
	m := lease.New(lease.Options{DB: d, Now: c.Now, Poll: time.Millisecond, OnChange: func(ch lease.Change) {
		mu.Lock()
		changes = append(changes, ch.What+":"+ch.By.ID)
		mu.Unlock()
	}})
	return m, c, &changes
}

func mcpReq(token string) lease.Request {
	return lease.Request{Kind: lease.KindMCP, ID: token, Name: token, Token: token, Priority: lease.PriorityMCP, Sticky: lease.Sticky}
}

func runReq(id, token string, prio int) lease.Request {
	return lease.Request{Kind: lease.KindRun, ID: id, Name: id, Token: token, Priority: prio}
}

func code(err error) string {
	if e, ok := errors.AsType[*lease.Error](err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestAcquireNow(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		setup func(m *lease.Manager, c *clock)
		req   lease.Request
		want  string
	}{
		{"free device", func(*lease.Manager, *clock) {}, mcpReq("t1"), ""},
		{"same agent again while active", func(m *lease.Manager, _ *clock) { _, _ = m.Acquire(ctx, "d1", mcpReq("t1")) }, mcpReq("t1"), ""},
		{"another agent while active", func(m *lease.Manager, _ *clock) { _, _ = m.Acquire(ctx, "d1", mcpReq("t1")) }, mcpReq("t2"), lease.CodeBusy},
		{"another agent within the sticky window", func(m *lease.Manager, _ *clock) {
			l, _ := m.Acquire(ctx, "d1", mcpReq("t1"))
			l.Release()
		}, mcpReq("t2"), lease.CodeBusy},
		{"another agent after the sticky window", func(m *lease.Manager, c *clock) {
			l, _ := m.Acquire(ctx, "d1", mcpReq("t1"))
			l.Release()
			c.Add(lease.Sticky)
		}, mcpReq("t2"), ""},
		{"a run of the sticky agent's own token", func(m *lease.Manager, _ *clock) {
			l, _ := m.Acquire(ctx, "d1", mcpReq("t1"))
			l.Release()
		}, runReq("r1", "t1", lease.PriorityRun), ""},
		{"a run behind another agent's sticky lease", func(m *lease.Manager, _ *clock) {
			l, _ := m.Acquire(ctx, "d1", mcpReq("t1"))
			l.Release()
		}, runReq("r1", "t2", lease.PriorityRun), lease.CodeBusy},
		{"an agent while a run is active", func(m *lease.Manager, _ *clock) {
			_, _ = m.Acquire(ctx, "d1", runReq("r1", "", lease.PriorityRun))
		}, mcpReq("t1"), lease.CodeBusy},
		{"a run ends without lingering", func(m *lease.Manager, _ *clock) {
			l, _ := m.Acquire(ctx, "d1", runReq("r1", "", lease.PriorityRun))
			l.Release()
		}, runReq("r2", "", lease.PrioritySchedule), ""},
		{"a dead holder expires after its ttl", func(m *lease.Manager, c *clock) {
			_, _ = m.Acquire(ctx, "d1", runReq("r1", "", lease.PriorityRun))
			c.Add(lease.DefaultTTL)
		}, mcpReq("t1"), ""},
		{"paused", func(m *lease.Manager, _ *clock) { m.Pause("d1") }, mcpReq("t1"), lease.CodePaused},
		{"stopped", func(m *lease.Manager, _ *clock) { m.Stop("d1") }, runReq("r1", "", lease.PriorityRun), lease.CodeStopped},
		{"resumed", func(m *lease.Manager, _ *clock) { m.Stop("d1"); m.Resume("d1") }, mcpReq("t1"), ""},
		{"owner took over", func(m *lease.Manager, _ *clock) { m.Takeover("d1") }, mcpReq("t1"), lease.CodeBusy},
		{"owner released", func(m *lease.Manager, _ *clock) { m.Takeover("d1"); m.Release("d1") }, mcpReq("t1"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, c, _ := newManager(t, nil)
			tt.setup(m, c)
			_, err := m.Acquire(ctx, "d1", tt.req)
			if got := code(err); got != tt.want {
				t.Fatalf("Acquire = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBusyError(t *testing.T) {
	ctx := context.Background()
	m, c, _ := newManager(t, nil)
	l, _ := m.Acquire(ctx, "d1", mcpReq("t1"))
	l.Release()
	c.Add(20 * time.Second)
	_, err := m.Acquire(ctx, "d1", mcpReq("t2"))
	var e *lease.Error
	if !errors.As(err, &e) || e.Holder == nil || e.Holder.ID != "t1" || e.Position != 1 || e.RetryAfter != 100*time.Second {
		t.Fatalf("err = %+v", e)
	}
}

func TestQueueOrder(t *testing.T) {
	ctx := t.Context()
	m, _, _ := newManager(t, nil)
	first, err := m.Acquire(ctx, "d1", runReq("r0", "", lease.PriorityRun))
	if err != nil {
		t.Fatal(err)
	}
	reqs := []lease.Request{
		runReq("sched1", "", lease.PrioritySchedule),
		runReq("run1", "", lease.PriorityRun),
		runReq("sched2", "", lease.PrioritySchedule),
		runReq("run2", "", lease.PriorityRun),
	}
	got := make(chan string, len(reqs))
	for i, r := range reqs {
		r.Wait = time.Hour
		go func() {
			l, err := m.Acquire(ctx, "d1", r)
			if err != nil {
				got <- err.Error()
				return
			}
			got <- l.Holder().ID
			l.Release()
		}()
		waitFor(t, func() bool { return len(m.State("d1").Queue) == i+1 })
	}
	st := m.State("d1")
	var queued []string
	for _, w := range st.Queue {
		queued = append(queued, w.ID)
	}
	if want := "run1 run2 sched1 sched2"; join(queued) != want {
		t.Fatalf("queue %q", join(queued))
	}
	first.Release()
	var order []string
	for range reqs {
		order = append(order, <-got)
	}
	if want := "run1 run2 sched1 sched2"; join(order) != want {
		t.Fatalf("granted %q", join(order))
	}
}

func TestWaitTimesOut(t *testing.T) {
	ctx := context.Background()
	m, c, changes := newManager(t, nil)
	if _, err := m.Acquire(ctx, "d1", runReq("r0", "", lease.PriorityRun)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		req := runReq("r1", "", lease.PriorityRun)
		req.Wait = time.Minute
		_, err := m.Acquire(ctx, "d1", req)
		done <- err
	}()
	waitFor(t, func() bool { return len(m.State("d1").Queue) == 1 })
	c.Add(time.Minute)
	var e *lease.Error
	if err := <-done; !errors.As(err, &e) || e.Code != lease.CodeBusy || e.Position != 1 || e.Holder.ID != "r0" {
		t.Fatalf("err = %v", err)
	}
	if len(m.State("d1").Queue) != 0 || !slices.Contains(*changes, "skipped:r1") {
		t.Fatalf("queue %+v, changes %v", m.State("d1").Queue, *changes)
	}
}

func TestPreemption(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		act    func(m *lease.Manager, c *clock, run *lease.Lease) (resume func())
		check  string
		held   string
		yields bool
	}{
		{"agent waits for the run's next call", func(m *lease.Manager, c *clock, _ *lease.Lease) func() {
			agent := make(chan *lease.Lease, 1)
			go func() {
				req := mcpReq("t1")
				req.Wait = time.Hour
				l, _ := m.Acquire(ctx, "d1", req)
				agent <- l
			}()
			waitFor(t, func() bool { return len(m.State("d1").Queue) == 1 })
			return func() {
				(<-agent).Release()
				c.Add(lease.Sticky)
			}
		}, lease.CodePreempted, "", true},
		{"atomic step is not preempted", func(m *lease.Manager, _ *clock, run *lease.Lease) func() {
			run.Atomic(true)
			go func() {
				req := mcpReq("t1")
				req.Wait = time.Hour
				_, _ = m.Acquire(ctx, "d1", req)
			}()
			waitFor(t, func() bool { return len(m.State("d1").Queue) == 1 })
			return nil
		}, "", "", false},
		{"atomic step lapses after 30 s", func(m *lease.Manager, c *clock, run *lease.Lease) func() {
			run.Atomic(true)
			go func() {
				req := mcpReq("t1")
				req.Wait = time.Hour
				l, _ := m.Acquire(ctx, "d1", req)
				l.Release()
			}()
			waitFor(t, func() bool { return len(m.State("d1").Queue) == 1 })
			c.Add(lease.AtomicMax)
			return func() {
				waitFor(t, func() bool {
					st := m.State("d1")
					return st.Holder != nil && st.Holder.ID == "t1" && !st.Active
				})
				c.Add(lease.Sticky)
			}
		}, lease.CodePreempted, "", true},
		{"owner pause", func(m *lease.Manager, _ *clock, _ *lease.Lease) func() {
			m.Pause("d1")
			return func() { m.Resume("d1") }
		}, lease.CodePaused, "", true},
		{"owner takeover", func(m *lease.Manager, _ *clock, _ *lease.Lease) func() {
			m.Takeover("d1")
			return func() { m.Release("d1") }
		}, lease.CodePreemptedByOwner, lease.CodePreemptedByOwner, true},
		{"owner stop", func(m *lease.Manager, _ *clock, _ *lease.Lease) func() {
			m.Stop("d1")
			return nil
		}, lease.CodeStopped, lease.CodeStopped, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, c, _ := newManager(t, nil)
			req := runReq("r1", "", lease.PriorityRun)
			req.TTL = time.Hour
			run, err := m.Acquire(ctx, "d1", req)
			if err != nil {
				t.Fatal(err)
			}
			resume := tt.act(m, c, run)
			if got := code(run.Check()); got != tt.check {
				t.Fatalf("Check = %q, want %q", got, tt.check)
			}
			if got := code(run.Held()); got != tt.held {
				t.Fatalf("Held = %q, want %q", got, tt.held)
			}
			if tt.check == "" {
				return
			}
			yielded := make(chan error, 1)
			var waited bool
			go func() {
				var err error
				waited, err = run.Yield(ctx)
				yielded <- err
			}()
			if resume != nil {
				waitFor(t, func() bool {
					st := m.State("d1")
					return st.Holder == nil || st.Holder.ID != "r1"
				})
				resume()
			}
			err = <-yielded
			if tt.yields != (err == nil) || (err == nil && !waited) {
				t.Fatalf("Yield = %v, %v", waited, err)
			}
			if err == nil {
				if st := m.State("d1"); st.Holder == nil || st.Holder.ID != "r1" || !st.Active {
					t.Fatalf("after yield %+v", st)
				}
			}
		})
	}
}

func TestStopEmptiesQueue(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t, nil)
	if _, err := m.Acquire(ctx, "d1", runReq("r0", "", lease.PriorityRun)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		req := runReq("r1", "", lease.PriorityRun)
		req.Wait = time.Hour
		_, err := m.Acquire(ctx, "d1", req)
		done <- err
	}()
	waitFor(t, func() bool { return len(m.State("d1").Queue) == 1 })
	st := m.Stop("d1")
	if err := <-done; code(err) != lease.CodeStopped || !st.Stopped || st.Holder != nil {
		t.Fatalf("err = %v, state %+v", err, st)
	}
}

func TestPersisted(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	m, _, changes := newManager(t, d)
	m.Pause("d1")
	m.Takeover("d1")
	if _, err := m.Acquire(ctx, "d2", runReq("r1", "", lease.PriorityRun)); err != nil {
		t.Fatal(err)
	}
	m.Stop("d3")
	m.Pause("gone")
	m.Forget("gone")
	if want := "paused:owner takeover:owner acquired:r1 stopped:owner paused:owner"; join(*changes) != want {
		t.Fatalf("changes %q", join(*changes))
	}

	again, _, _ := newManager(t, d)
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if st := again.State("d1"); !st.Paused || st.Holder == nil || st.Holder.Kind != lease.KindOwner || st.ExpiresAt != nil {
		t.Fatalf("d1 %+v", st)
	}
	if st := again.State("d2"); st.Holder != nil {
		t.Fatalf("d2 kept a run's lease across a restart: %+v", st)
	}
	if st := again.State("d3"); !st.Stopped {
		t.Fatalf("d3 %+v", st)
	}
	if st := again.State("gone"); st.Paused {
		t.Fatalf("forgotten device %+v", st)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func join(s []string) string { return strings.Join(s, " ") }

func TestStickyHolderAheadOfWaiters(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t, nil)
	a, err := m.Acquire(ctx, "d1", mcpReq("t1"))
	if err != nil {
		t.Fatal(err)
	}
	a.Release()
	waiting := make(chan error, 1)
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		req := mcpReq("t2")
		req.Wait = time.Hour
		_, err := m.Acquire(wctx, "d1", req)
		waiting <- err
	}()
	for len(m.State("d1").Queue) == 0 {
		time.Sleep(time.Millisecond)
	}
	again, err := m.Acquire(ctx, "d1", mcpReq("t1"))
	if err != nil {
		t.Fatalf("the sticky agent's next call: %v", err)
	}
	again.Release()
	run, err := m.Acquire(ctx, "d1", runReq("r1", "t1", lease.PriorityRun))
	if code(err) != lease.CodeBusy || run != nil {
		t.Fatalf("a run of the sticky token behind a waiting agent of higher priority: %v", err)
	}
	cancel()
	<-waiting
}

func TestStaleLeaseReleaseKeepsNewHold(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t, nil)
	old, err := m.Acquire(ctx, "d1", mcpReq("t1"))
	if err != nil {
		t.Fatal(err)
	}
	m.Takeover("d1")
	m.Release("d1")
	cur, err := m.Acquire(ctx, "d1", mcpReq("t1"))
	if err != nil {
		t.Fatal(err)
	}
	old.Release()
	if !m.State("d1").Active {
		t.Fatal("releasing the stale lease ended the new one")
	}
	if err := old.Check(); code(err) != lease.CodePreempted {
		t.Fatalf("stale lease Check = %v", err)
	}
	if err := cur.Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Acquire(ctx, "d1", runReq("r1", "t1", lease.PriorityRun)); code(err) != lease.CodeBusy {
		t.Fatalf("a run while the agent is inside a call: %v", err)
	}
}

func TestWaitingAgentLeavesOnOwnerAction(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name  string
		owner func(m *lease.Manager)
		want  string
	}{
		{"takeover", func(m *lease.Manager) { m.Takeover("d1") }, lease.CodeBusy},
		{"pause", func(m *lease.Manager) { m.Pause("d1") }, lease.CodePaused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _, _ := newManager(t, nil)
			if _, err := m.Acquire(ctx, "d1", runReq("r1", "", lease.PriorityRun)); err != nil {
				t.Fatal(err)
			}
			got := make(chan error, 1)
			go func() {
				req := mcpReq("t1")
				req.Wait = time.Hour
				_, err := m.Acquire(ctx, "d1", req)
				got <- err
			}()
			for len(m.State("d1").Queue) == 0 {
				time.Sleep(time.Millisecond)
			}
			tt.owner(m)
			select {
			case err := <-got:
				if code(err) != tt.want {
					t.Fatalf("Acquire = %v, want %s", err, tt.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the agent kept waiting")
			}
		})
	}
}

func TestRevokeFreesStickyLease(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t, nil)
	l, err := m.Acquire(ctx, "d1", mcpReq("t1"))
	if err != nil {
		t.Fatal(err)
	}
	m.Revoke("t1")
	if m.State("d1").Holder == nil {
		t.Fatal("revoke dropped a lease inside a call")
	}
	l.Release()
	m.Revoke("t1")
	if h := m.State("d1").Holder; h != nil {
		t.Fatalf("revoked token still holds the device: %+v", h)
	}
}
