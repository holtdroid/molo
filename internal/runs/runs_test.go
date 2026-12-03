package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
)

const hostEnv = "MOLO_TEST_SCRIPT_HOST"

func TestMain(m *testing.M) {
	if os.Getenv(hostEnv) == "1" {
		if err := scripthost.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func self(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = []string{hostEnv + "=1"}
	return cmd
}

type fakeDevice struct {
	mu    sync.Mutex
	does  []string
	gate  chan struct{}
	fails bool
	echo  bool
}

func (f *fakeDevice) ScriptDevice(_ context.Context, ref string) (devices.Device, error) {
	if ref != "" && ref != "d1" && ref != "Pixel" {
		return devices.Device{}, errors.New("no such device")
	}
	return devices.Device{ID: "d1", Name: "Pixel"}, nil
}

func (f *fakeDevice) ScriptLook(_ context.Context, actor activity.Actor, device string, params json.RawMessage) (any, error) {
	if actor.Kind != activity.ActorScript || device != "d1" {
		return nil, errors.New("wrong actor or device")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.echo {
		return "screen: " + strings.Join(f.does, " "), nil
	}
	if len(f.does) > 0 {
		return `[e1] TextView "Code SAVE10 Active"`, nil
	}
	return `[e1] Button "Promo"`, nil
}

func (f *fakeDevice) ScriptDo(_ context.Context, _ activity.Actor, _ string, params json.RawMessage) (any, error) {
	if f.gate != nil {
		<-f.gate
	}
	if f.fails {
		return nil, errors.New("step 1: no element matches text~=Promo")
	}
	f.mu.Lock()
	f.does = append(f.does, string(params))
	f.mu.Unlock()
	return map[string]any{"ok": true, "completed": 1, "device": "d1"}, nil
}

const promo = `export const meta = { name: "Promo", needs: ["screen", "input"] } as const satisfies Meta

// Activates params.code on the promo tab; reruns skip it
export async function run(p: { code: string }) {
  log("activating", p.code)
  await step({
    why: "Type the promo code " + p.code + " on the promo tab",
    done: async () => (await device.look("ui", { find: p.code })).includes("Active"),
    act: async () => { await device.do([{ tap: "text~=Promo" }, { type: p.code, submit: true }]) },
    verify: async () => (await device.look("ui", { find: p.code })).includes("Active"),
  })
  return { activated: p.code }
}
`

type env struct {
	db     *db.DB
	studio *studio.Studio
	device *fakeDevice
	act    *activity.Hub
	runner *runs.Runner
}

func setup(t *testing.T, scripts map[string]string) *env {
	return setupWith(t, scripts, nil)
}

func setupWith(t *testing.T, scripts map[string]string, vs runs.Vars) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	st, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for slug, src := range scripts {
		if res, err := st.Save(studio.SaveInput{Slug: slug, Files: map[string]string{"main.ts": src}, Note: "test"}); err != nil || !res.Saved {
			t.Fatalf("save %s: %+v, %v", slug, res, err)
		}
	}
	e := &env{db: d, studio: st, device: &fakeDevice{}, act: activity.New(0, nil)}
	e.runner, err = runs.New(ctx, runs.Options{DB: d, Studio: st, Device: e.device, Activity: e.act, Vars: vs, Command: self, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.runner.Close)
	return e
}

func TestRun(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"promo": promo})
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "promo", Params: json.RawMessage(`{"code":"SAVE10"}`), Device: "Pixel", Caps: []string{"screen", "input"}, By: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != runs.StatusRun || run.Device != "d1" || !strings.HasPrefix(run.ID, "r_") {
		t.Fatalf("started %+v", run)
	}
	run, err = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != runs.StatusOK || string(run.Result) != `{"activated":"SAVE10"}` || run.FinishedAt == nil {
		t.Fatalf("finished %+v", run)
	}
	var texts []string
	for _, l := range run.Log {
		texts = append(texts, l.Kind+":"+l.Status+":"+l.Text)
	}
	want := []string{"log::activating SAVE10", "step:running:Type the promo code SAVE10 on the promo tab", "step:ok:Type the promo code SAVE10 on the promo tab"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("log %q", texts)
	}
	if len(e.device.does) != 1 || !strings.Contains(e.device.does[0], `"submit":true`) {
		t.Fatalf("device.do %v", e.device.does)
	}

	again, err := e.runner.Start(ctx, runs.StartInput{Slug: "promo", Params: json.RawMessage(`{"code":"SAVE10"}`), Caps: []string{"screen", "input"}})
	if err != nil {
		t.Fatal(err)
	}
	again, _ = e.runner.Wait(ctx, again.ID, 30*time.Second)
	if again.Status != runs.StatusOK || len(e.device.does) != 1 || again.Log[len(again.Log)-1].Status != "skipped" {
		t.Fatalf("rerun %+v, does %d", again, len(e.device.does))
	}

	list, err := e.runner.List(ctx, "promo", 10)
	if err != nil || len(list) != 2 || list[0].Log != nil {
		t.Fatalf("list %+v, %v", list, err)
	}
	var kinds []string
	for _, ev := range e.act.Since("d1", 0) {
		kinds = append(kinds, string(ev.Actor.Kind)+"/"+string(ev.Type)+"/"+string(ev.Status))
	}
	if !strings.HasPrefix(strings.Join(kinds, ","), "script/call/running,script/step/running,script/step/ok,script/call/ok") {
		t.Fatalf("activity %v", kinds)
	}
}

func TestRunFailures(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name   string
		caps   []string
		fails  bool
		reason string
		error  string
	}{
		{"device fails", []string{"screen", "input"}, true, scripthost.ReasonError, "no element matches"},
		{"token cannot act", []string{"screen"}, false, scripthost.ReasonError, `device.do needs "input"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := setup(t, map[string]string{"promo": promo})
			e.device.fails = tt.fails
			run, err := e.runner.Start(ctx, runs.StartInput{Slug: "promo", Params: json.RawMessage(`{"code":"X"}`), Caps: tt.caps})
			if err != nil {
				t.Fatal(err)
			}
			run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
			if run.Status != runs.StatusError || run.Reason != tt.reason || !strings.Contains(run.Error, tt.error) {
				t.Fatalf("run %+v", run)
			}
			last := run.Log[len(run.Log)-1]
			if last.Status != "failed" || !strings.Contains(last.Text, tt.error) {
				t.Fatalf("last line %+v", last)
			}
		})
	}
}

func TestStartRejects(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"promo": promo})
	e.device.gate = make(chan struct{})
	first, err := e.runner.Start(ctx, runs.StartInput{Slug: "promo", Params: json.RawMessage(`{"code":"X"}`), Caps: []string{"screen", "input"}})
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]runs.StartInput{
		"busy":       {Slug: "promo"},
		"no script":  {Slug: "nope"},
		"bad params": {Slug: "promo", Params: json.RawMessage(`[1]`)},
		"no device":  {Slug: "promo", Device: "Other"},
		"bad rev":    {Slug: "promo", Rev: "0000000"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := e.runner.Start(ctx, in); err == nil {
				t.Fatal("started")
			} else if name == "busy" && !errors.Is(err, runs.ErrBusy) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		mid, _ := e.runner.Get(ctx, first.ID)
		if mid.Status != runs.StatusRun {
			t.Fatalf("live run %+v", mid)
		}
		if len(mid.Log) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the live run shows no log")
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(e.device.gate)
	if done, _ := e.runner.Wait(ctx, first.ID, 30*time.Second); done.Status != runs.StatusOK {
		t.Fatalf("run %+v", done)
	}
	if _, err := e.runner.Get(ctx, "r_nope"); !errors.Is(err, runs.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestRestartEndsRunningRuns(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	now := time.Now().UTC()
	if err := e.db.CreateScriptRun(ctx, db.CreateScriptRunParams{ID: "r_old", Slug: "promo", Rev: "abc", DeviceID: "d1", StartedBy: "owner", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	r, err := runs.New(ctx, runs.Options{DB: e.db, Studio: e.studio, Device: e.device, Command: self, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	run, err := r.Get(ctx, "r_old")
	if err != nil || run.Status != runs.StatusError || run.Reason != scripthost.ReasonCanceled {
		t.Fatalf("run %+v, %v", run, err)
	}
}
