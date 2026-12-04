package scheduler_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/studio"
)

type fakeRuns struct {
	mu      sync.Mutex
	started []runs.StartInput
	status  string
	err     error
}

func (f *fakeRuns) Start(_ context.Context, in runs.StartInput) (runs.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return runs.Run{}, f.err
	}
	f.started = append(f.started, in)
	return runs.Run{ID: "r_" + string(rune('0'+len(f.started))), Status: runs.StatusRun}, nil
}

func (f *fakeRuns) Get(_ context.Context, id string) (runs.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return runs.Run{ID: id, Status: f.status}, nil
}

const src = `export const meta = { name: "Promo", needs: ["screen"] } as const satisfies Meta

// Version %s
export async function run() { log("promo") }
`

type env struct {
	now   time.Time
	st    *studio.Studio
	runs  *fakeRuns
	sched *scheduler.Scheduler
}

func (e *env) save(t *testing.T, slug, version string) string {
	t.Helper()
	res, err := e.st.Save(studio.SaveInput{Slug: slug, Files: map[string]string{"main.ts": strings.Replace(src, "%s", version, 1)}, Note: version})
	if err != nil || !res.Saved {
		t.Fatalf("save: %+v, %v", res, err)
	}
	return res.Rev
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e := &env{now: at("2026-12-04T10:07:00Z"), runs: &fakeRuns{status: runs.StatusOK}}
	clock := func() time.Time { return e.now }
	if e.st, err = studio.Open("", clock); err != nil {
		t.Fatal(err)
	}
	e.sched = scheduler.New(scheduler.Options{DB: d, Studio: e.st, Runs: e.runs, Now: clock, Logger: slog.New(slog.DiscardHandler)})
	return e
}

func TestApprovalBoundToCommit(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.save(t, "promo", "1")
	sc, err := e.sched.Create(ctx, scheduler.CreateInput{Slug: "promo", Kind: "cron", Expr: "*/15  * * * *", Params: json.RawMessage(`{"code":"A"}`), Note: "every quarter", By: "Claude"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.State != scheduler.StatePending || sc.NextAt != nil || sc.Expr != "*/15 * * * *" || sc.Script != "Promo" || len(sc.Needs) != 1 {
		t.Fatalf("created %+v", sc)
	}
	e.now = e.now.Add(time.Hour)
	e.sched.Tick(ctx)
	if len(e.runs.started) != 0 {
		t.Fatal("a pending schedule ran")
	}
	if n, _ := e.sched.Pending(ctx); n != 1 {
		t.Fatalf("pending %d", n)
	}

	seen := sc.Rev
	e.save(t, "other", "1")
	sc, err = e.sched.Approve(ctx, sc.ID, seen)
	if err != nil || sc.State != scheduler.StateActive || sc.NextAt == nil || !sc.NextAt.Equal(at("2026-12-04T11:15:00Z")) {
		t.Fatalf("approved %+v, %v", sc, err)
	}
	approved := sc.ApprovedRev
	e.now = at("2026-12-04T11:14:00Z")
	e.sched.Tick(ctx)
	if len(e.runs.started) != 0 {
		t.Fatal("ran early")
	}
	e.now = at("2026-12-04T11:15:10Z")
	e.sched.Tick(ctx)
	e.sched.Tick(ctx)
	if len(e.runs.started) != 1 {
		t.Fatalf("started %d runs", len(e.runs.started))
	}
	got := e.runs.started[0]
	if got.Rev != approved || got.Priority != lease.PrioritySchedule || got.Schedule != sc.ID || string(got.Params) != `{"code":"A"}` || got.By != "schedule" {
		t.Fatalf("run input %+v", got)
	}
	if sc, _ = e.sched.Get(ctx, sc.ID); sc.LastRun != "r_1" || sc.LastStatus != runs.StatusOK || !sc.NextAt.Equal(at("2026-12-04T11:30:00Z")) {
		t.Fatalf("after firing %+v", sc)
	}

	e.save(t, "promo", "2")
	if sc, _ = e.sched.Get(ctx, sc.ID); sc.State != scheduler.StateNeedsApproval || sc.NextAt != nil {
		t.Fatalf("after a new save %+v", sc)
	}
	e.now = at("2026-12-04T12:00:00Z")
	e.sched.Tick(ctx)
	if sc, _ = e.sched.Get(ctx, sc.ID); len(e.runs.started) != 1 || !strings.Contains(sc.LastSkip, "approve it again") {
		t.Fatalf("a changed script ran: %d runs, %+v", len(e.runs.started), sc)
	}
	if n, _ := e.sched.Pending(ctx); n != 1 {
		t.Fatalf("pending %d", n)
	}
	if _, err := e.sched.Approve(ctx, sc.ID, approved); !errors.Is(err, scheduler.ErrChanged) {
		t.Fatalf("approved with the old commit: %v", err)
	}
	if _, err := e.sched.Approve(ctx, sc.ID, ""); !errors.Is(err, scheduler.ErrInvalid) {
		t.Fatalf("approved without a commit: %v", err)
	}
	if sc, _ = e.sched.Approve(ctx, sc.ID, sc.Rev); sc.ApprovedRev == approved || sc.State != scheduler.StateActive {
		t.Fatalf("approved again %+v", sc)
	}
	e.now = at("2026-12-04T12:15:00Z")
	e.sched.Tick(ctx)
	if len(e.runs.started) != 2 || e.runs.started[1].Rev != sc.ApprovedRev {
		t.Fatalf("runs %+v", e.runs.started)
	}
}

func TestFiringSkips(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.save(t, "promo", "1")
	sc, err := e.sched.Create(ctx, scheduler.CreateInput{Slug: "promo", Kind: "every", Expr: "1h"})
	if err != nil {
		t.Fatal(err)
	}
	if sc, err = e.sched.Approve(ctx, sc.ID, sc.Rev); err != nil || !sc.NextAt.Equal(at("2026-12-04T11:07:00Z")) {
		t.Fatalf("approved %+v, %v", sc, err)
	}
	e.now = at("2026-12-04T15:00:00Z")
	e.sched.Tick(ctx)
	if sc, _ = e.sched.Get(ctx, sc.ID); len(e.runs.started) != 1 || !sc.NextAt.Equal(at("2026-12-04T16:00:00Z")) {
		t.Fatalf("missed firings: %d runs, %+v", len(e.runs.started), sc)
	}

	e.runs.status = runs.StatusQueued
	e.now = at("2026-12-04T16:00:00Z")
	e.sched.Tick(ctx)
	if sc, _ = e.sched.Get(ctx, sc.ID); len(e.runs.started) != 1 || !strings.Contains(sc.LastSkip, "still going") {
		t.Fatalf("overlap: %d runs, %+v", len(e.runs.started), sc)
	}

	e.runs.status, e.runs.err = runs.StatusOK, &lease.Error{Code: lease.CodePaused}
	e.now = at("2026-12-04T17:00:00Z")
	e.sched.Tick(ctx)
	if sc, _ = e.sched.Get(ctx, sc.ID); !strings.Contains(sc.LastSkip, "paused") || !sc.NextAt.Equal(at("2026-12-04T18:00:00Z")) {
		t.Fatalf("paused device: %+v", sc)
	}

	e.runs.err = nil
	if sc, err = e.sched.SetEnabled(ctx, sc.ID, false); err != nil || sc.State != scheduler.StateDisabled {
		t.Fatalf("disabled %+v, %v", sc, err)
	}
	e.now = at("2026-12-04T19:00:00Z")
	e.sched.Tick(ctx)
	if len(e.runs.started) != 1 {
		t.Fatal("a disabled schedule ran")
	}
	if sc, _ = e.sched.SetEnabled(ctx, sc.ID, true); sc.State != scheduler.StateActive || !sc.NextAt.Equal(at("2026-12-04T20:00:00Z")) {
		t.Fatalf("enabled %+v", sc)
	}
	if err := e.sched.Delete(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.sched.Delete(ctx, sc.ID); !errors.Is(err, scheduler.ErrNotFound) {
		t.Fatalf("delete again: %v", err)
	}
}

func TestCreateRejects(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.save(t, "promo", "1")
	for range scheduler.MaxPerScript {
		if _, err := e.sched.Create(ctx, scheduler.CreateInput{Slug: "promo", Kind: "every", Expr: "1h"}); err != nil {
			t.Fatal(err)
		}
	}
	for name, in := range map[string]scheduler.CreateInput{
		"too many":   {Slug: "promo", Kind: "every", Expr: "1h"},
		"no script":  {Slug: "nope", Kind: "every", Expr: "1h"},
		"too often":  {Slug: "promo", Kind: "cron", Expr: "* * * * *"},
		"bad params": {Slug: "promo", Kind: "every", Expr: "1h", Params: json.RawMessage(`[1]`)},
		"long note":  {Slug: "promo", Kind: "every", Expr: "1h", Note: strings.Repeat("x", 201)},
		"unknown tz": {Slug: "promo", Kind: "cron", Expr: "0 9 * * *", TZ: "Nowhere/City"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := e.sched.Create(ctx, in); !errors.Is(err, scheduler.ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
