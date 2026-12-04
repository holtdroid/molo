package runs_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/studio"
)

func leaf(name string) string {
	return `export const meta = { name: "` + name + `" } as const satisfies Meta

// Says who it is
export async function run(p: { who?: string }) {
  log("in", "` + name + `")
  return { ` + strings.ReplaceAll(name, "-", "_") + `: p.who ?? true }
}
`
}

func stager(name, target string) string {
	return `export const meta = { name: "` + name + `", needs: ["screen"] } as const satisfies Meta

// Runs ` + target + ` first and returns what it says
export async function run() {
  const inner = await stage("` + target + `", { who: "` + name + `" })
  return { inner }
}
`
}

func save(t *testing.T, st *studio.Studio, slug, src string) {
	t.Helper()
	res, err := st.Save(studio.SaveInput{Slug: slug, Files: map[string]string{"main.ts": src}, Note: "test"})
	if err != nil || !res.Saved {
		t.Fatalf("save %s: %+v, %v", slug, res.Diagnostics, err)
	}
}

func TestStage(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	save(t, e.studio, "gm-login", leaf("gm-login"))
	save(t, e.studio, "promo", stager("promo", "gm-login"))
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "promo"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK || string(run.Result) != `{"inner":{"gm_login":"promo"}}` {
		t.Fatalf("run %+v", run)
	}
	if len(run.Stages) != 1 || run.Stages[0].Slug != "gm-login" || run.Stages[0].Depth != 1 || run.Stages[0].Status != runs.StatusOK ||
		string(run.Stages[0].Result) != `{"gm_login":"promo"}` {
		t.Fatalf("stages %+v", run.Stages)
	}
	var lines []string
	for _, l := range run.Log {
		lines = append(lines, l.Text)
	}
	if !strings.Contains(strings.Join(lines, "|"), "[gm-login] in gm-login") {
		t.Fatalf("log %q", lines)
	}
	saved, err := e.runner.List(ctx, "promo", 1)
	if err != nil || len(saved) != 1 || len(saved[0].Stages) != 1 {
		t.Fatalf("journal %+v, %v", saved, err)
	}
}

func TestStageDepthLimit(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	save(t, e.studio, "x", leaf("x"))
	save(t, e.studio, "d", leaf("d"))
	save(t, e.studio, "c", stager("c", "d"))
	save(t, e.studio, "b", stager("b", "c"))
	save(t, e.studio, "a", stager("a", "b"))
	save(t, e.studio, "d", stager("d", "x"))
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "a"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusError || !strings.Contains(run.Error, "nest at most 3") {
		t.Fatalf("run %+v", run)
	}
	var depths []int
	for _, s := range run.Stages {
		depths = append(depths, s.Depth)
		if s.Status != runs.StatusError {
			t.Fatalf("stage %+v", s)
		}
	}
	if len(depths) != 3 || depths[0] != 1 || depths[2] != 3 {
		t.Fatalf("depths %v", depths)
	}
}

func TestStageOutsideMeta(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	save(t, e.studio, "gm-login", leaf("gm-login"))
	save(t, e.studio, "sneaky", `export const meta = { name: "Sneaky" } as const satisfies Meta

// Stages a script the lint never saw
export async function run() {
  const s = stage
  return await s("gm-login", {})
}
`)
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "sneaky"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusError || !strings.Contains(run.Error, "not in meta.stages") || len(run.Stages) != 0 {
		t.Fatalf("run %+v", run)
	}
}

type notes struct {
	mu  sync.Mutex
	got []notify.Input
}

func (n *notes) Send(_ context.Context, in notify.Input) (notify.AgentNotification, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if in.Title == "muted" {
		return notify.AgentNotification{}, notify.ErrMuted
	}
	n.got = append(n.got, in)
	return notify.AgentNotification{ID: "n_1", Title: in.Title, CreatedAt: time.Now()}, nil
}

func TestScriptNotify(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	n := &notes{}
	r, err := runs.New(ctx, runs.Options{DB: e.db, Studio: e.studio, Device: e.device, Leases: e.leases, Notify: n, Command: self})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	save(t, e.studio, "tell", `export const meta = { name: "Tell" } as const satisfies Meta

// Tells the owner the promo is ready
export async function run() {
  await notify({ title: "Promo ready", body: "Open [the app](https://example.dev) now", level: "success", actions: [{ kind: "open-device", ref: "d1" }] })
}
`)
	run, err := r.Start(ctx, runs.StartInput{Slug: "tell"})
	if err != nil {
		t.Fatal(err)
	}
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusOK {
		t.Fatalf("run %+v", run)
	}
	if len(n.got) != 1 || n.got[0].Sender != "tell" || n.got[0].SenderKind != notify.SenderScript || n.got[0].Level != "success" ||
		len(n.got[0].Actions) != 1 || n.got[0].Actions[0].Ref != "d1" {
		t.Fatalf("notified %+v", n.got)
	}
	save(t, e.studio, "muted", `export const meta = { name: "Muted" } as const satisfies Meta

// Notifies a sender the owner muted
export async function run() {
  await notify({ title: "muted" })
}
`)
	run, err = r.Start(ctx, runs.StartInput{Slug: "muted"})
	if err != nil {
		t.Fatal(err)
	}
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusError || !strings.Contains(run.Error, "muted") {
		t.Fatalf("a refused notify: %+v", run)
	}
}

const tapper = `export const meta = { name: "Tapper", needs: ["input"] } as const satisfies Meta

// Taps the code it is given, once per run
export async function run(p: { code: string }) {
  // molo:non-idempotent the test counts every tap
  await step({
    why: "Tap the code the test passed in",
    act: async () => { await device.do([{ tap: "text=" + p.code }]) },
    verify: async () => true,
  })
}
`

func TestSchedulePriority(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"tapper": tapper})
	e.leases.Takeover("d1")
	sched, err := e.runner.Start(ctx, runs.StartInput{Slug: "tapper", Params: json.RawMessage(`{"code":"SCHEDULE"}`), Priority: lease.PrioritySchedule, Schedule: "s_1"})
	if err != nil || sched.Status != runs.StatusQueued || sched.Schedule != "s_1" {
		t.Fatalf("scheduled %+v, %v", sched, err)
	}
	waitQueue(t, e.leases, 1)
	manual, err := e.runner.Start(ctx, runs.StartInput{Slug: "tapper", Params: json.RawMessage(`{"code":"OWNER"}`), Priority: lease.PriorityRun})
	if err != nil || manual.Status != runs.StatusQueued {
		t.Fatalf("manual %+v, %v", manual, err)
	}
	waitQueue(t, e.leases, 2)
	if q := e.leases.State("d1").Queue; q[0].ID != manual.ID {
		t.Fatalf("queue %+v", q)
	}
	e.leases.Release("d1")
	for _, id := range []string{manual.ID, sched.ID} {
		if r, _ := e.runner.Wait(ctx, id, 30*time.Second); r.Status != runs.StatusOK {
			t.Fatalf("run %+v", r)
		}
	}
	if len(e.device.does) != 2 || !strings.Contains(e.device.does[0], "OWNER") || !strings.Contains(e.device.does[1], "SCHEDULE") {
		t.Fatalf("order %v", e.device.does)
	}
	if r, _ := e.runner.Get(ctx, sched.ID); r.Schedule != "s_1" {
		t.Fatalf("journal %+v", r)
	}

	e.leases.Pause("d1")
	if _, err := e.runner.Start(ctx, runs.StartInput{Slug: "tapper", Params: json.RawMessage(`{"code":"X"}`), Priority: lease.PrioritySchedule}); !lease.IsCode(err, lease.CodePaused) {
		t.Fatalf("scheduled start on a paused device: %v", err)
	}
	if r, err := e.runner.Start(ctx, runs.StartInput{Slug: "tapper", Params: json.RawMessage(`{"code":"X"}`), Priority: lease.PriorityRun}); err != nil || r.Status != runs.StatusQueued {
		t.Fatalf("manual start on a paused device: %+v, %v", r, err)
	}
}
