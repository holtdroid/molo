package mcp_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/vars"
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

func newStudioEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	base, err := provider.StartFake(t.Context(), 4, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, tokens: tokens.New(d, nil, nil), hub: activity.New(0, nil), agent: &recorder{}}
	e.devices = devices.New(contract.NewProviderClient(base, nil), devices.Options{})
	e.vars, err = vars.New(ctx, d, []byte(strings.Repeat("k", 32)), nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	e.hub.SetMask(e.vars.Mask)
	srv := mcp.New(mcp.Options{
		Tokens: e.tokens, Devices: e.devices, Activity: e.hub, Poll: 10 * time.Millisecond, HTTP: &http.Client{Transport: e.agent},
		Mask: e.vars.Mask, Vars: e.vars,
	})
	st, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := runs.New(ctx, runs.Options{
		DB: d, Studio: st, Device: srv, Activity: e.hub, Vars: e.vars, Logger: slog.New(slog.DiscardHandler),
		Command: func(ctx context.Context) *exec.Cmd {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
			cmd.Env = []string{hostEnv + "=1"}
			return cmd
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	srv.Attach(st, runner)
	e.sched = scheduler.New(scheduler.Options{DB: d, Studio: st, Runs: runner, Logger: slog.New(slog.DiscardHandler)})
	e.notes = notify.New(notify.Options{DB: d, Mask: e.vars.Mask})
	srv.AttachScheduler(e.sched, e.notes)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	e.url = ts.URL
	return e
}

const signIn = `export const meta = { name: "Sign in", description: "Signs in with the test account", needs: ["screen", "input"] } satisfies Meta

// Signs in with params.email; a rerun on the home screen does nothing
export async function run(p: { email: string }) {
  await step({
    why: "Sign in with the test account on the welcome screen",
    done: async () => (await device.look("ui", { find: "Balance" })).includes("Balance"),
    act: async () => {
      await device.do([
        { type: p.email, into: "desc=Email address" },
        { tap: "role=button[name~=sign]" },
        { wait_for: "text~=balance" },
      ])
    },
    verify: async () => (await device.look("ui", { find: "Balance" })).includes("Balance: 100.00"),
  })
  log("signed in as", p.email)
  return { signedIn: true }
}
`

func TestStudio(t *testing.T) {
	e := newStudioEnv(t)
	d := e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetAssistant))

	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Tools, func(tool *sdk.Tool) bool { return tool.Name == "molo_studio" }) {
		t.Fatal("no molo_studio")
	}
	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "studio"}); isErr || !strings.Contains(text, "script.save") {
		t.Fatalf("help: %s", text)
	}

	bad := strings.Replace(signIn, `    done: async () => (await device.look("ui", { find: "Balance" })).includes("Balance"),`+"\n", "", 1)
	text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": bad}, "note": "first try"})
	if !isErr || !strings.Contains(text, "step-done") || !strings.Contains(text, `"saved":false`) {
		t.Fatalf("save without done: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": signIn}, "note": "sign in with the test account"})
	if isErr || !strings.Contains(text, `"saved":true`) {
		t.Fatalf("save: %s", text)
	}

	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "params": map[string]any{"email": "me@example.com"}, "device": d.Name})
	if isErr {
		t.Fatalf("run: %s", text)
	}
	var out struct {
		Run runs.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	if out.Run.Status != runs.StatusOK || string(out.Run.Result) != `{"signedIn":true}` || out.Run.Device != d.ID {
		t.Fatalf("run = %+v", out.Run)
	}
	var kinds []string
	for _, ev := range e.hub.Since(d.ID, 0) {
		kinds = append(kinds, string(ev.Actor.Kind)+"/"+string(ev.Type))
		if ev.Actor.Kind == activity.ActorScript && !strings.HasPrefix(ev.Actor.Name, "sign-in · Claude assistant") {
			t.Fatalf("actor %+v", ev.Actor)
		}
	}
	if !slices.Contains(kinds, "script/step") || slices.Contains(kinds, "agent/step") {
		t.Fatalf("activity %v", kinds)
	}

	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "params": map[string]any{"email": "me@example.com"}})
	if isErr || !strings.Contains(text, "already done") {
		t.Fatalf("rerun: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.log", "slug": "sign-in"})
	if isErr || strings.Count(text, `"id":"r_`) != 2 {
		t.Fatalf("log: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "history", "slug": "sign-in"})
	if isErr || !strings.Contains(text, "sign in with the test account") || !strings.Contains(text, `"author":"Claude assistant"`) {
		t.Fatalf("history: %s", text)
	}
	for _, action := range []string{"script.list", "script.get", "types"} {
		if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": action, "slug": "sign-in"}); isErr || text == "" {
			t.Fatalf("%s: %s", action, text)
		}
	}

	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "script.list"}); isErr || !strings.Contains(text, "sign-in") {
		t.Fatalf("viewer list: %s", text)
	}
	for _, action := range []string{"script.save", "script.run"} {
		if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": action, "slug": "sign-in"}); !isErr || !strings.Contains(text, "capability") {
			t.Fatalf("viewer %s: %s", action, text)
		}
	}
}

func TestStudioSchedulesAndNotify(t *testing.T) {
	ctx := context.Background()
	e := newStudioEnv(t)
	cs := e.connect(e.token(tokens.PresetAssistant))
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": signIn}, "note": "first"}); isErr {
		t.Fatalf("save: %s", text)
	}
	text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "schedule.add", "slug": "sign-in", "cron": "*/5 * * * *"})
	if !isErr || !strings.Contains(text, "15m") {
		t.Fatalf("too often: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{
		"action": "schedule.add", "slug": "sign-in", "cron": "0 9 * * 1-5", "tz": "Europe/Berlin", "params": map[string]any{"email": "me@example.com"}, "note": "weekday sign-in",
	})
	if isErr || !strings.Contains(text, `"state":"pending"`) || !strings.Contains(text, "approval") {
		t.Fatalf("add: %s", text)
	}
	sc := decode[struct{ Schedule scheduler.Schedule }](t, text).Schedule
	if !strings.HasPrefix(sc.CreatedBy, "Claude assistant") || sc.TZ != "Europe/Berlin" {
		t.Fatalf("schedule %+v", sc)
	}
	if _, err := e.sched.Approve(ctx, sc.ID, sc.Rev); err != nil {
		t.Fatal(err)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": strings.Replace(signIn, "Sign in", "Sign in again", 1)}, "note": "rename"})
	if isErr || !strings.Contains(text, "new approval") {
		t.Fatalf("save with a schedule: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "schedule.list", "slug": "sign-in"})
	if isErr || !strings.Contains(text, `"state":"needs_approval"`) {
		t.Fatalf("list: %s", text)
	}
	if text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "schedule.remove", "schedule": sc.ID}); isErr {
		t.Fatalf("remove: %s", text)
	}

	if _, err := e.vars.Put(ctx, vars.Input{Name: "PIN", Kind: vars.KindSecret, Value: "4242-secret"}); err != nil {
		t.Fatal(err)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{
		"action": "notify", "title": "Signed in", "body": "PIN 4242-secret, see https://example.dev", "level": "success", "task": "t_5b1e0c9a7d21",
		"actions": []map[string]any{{"kind": "open-task", "ref": "t_5b1e0c9a7d21"}},
	})
	if isErr || !strings.Contains(text, `"sent":"n_`) {
		t.Fatalf("notify: %s", text)
	}
	inbox, err := e.notes.List(ctx, 0)
	if err != nil || inbox.Unread != 1 {
		t.Fatalf("inbox %+v, %v", inbox, err)
	}
	n := inbox.Notifications[0]
	if !strings.HasPrefix(n.Sender, "Claude assistant") || n.SenderKind != notify.SenderToken || strings.Contains(n.Body, "4242") || strings.Contains(n.Body, "https") || n.Task != "t_5b1e0c9a7d21" {
		t.Fatalf("notification %+v", n)
	}
	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "notify", "title": "x"}); !isErr || !strings.Contains(text, "capability") {
		t.Fatalf("viewer notify: %s", text)
	}
}

func TestDeviceRestrictedStudio(t *testing.T) {
	e := newStudioEnv(t)
	allowed, other := e.device(devices.ModeOnDemand), e.device(devices.ModeOnDemand)
	owner := e.connect(e.token(tokens.PresetAssistant))
	_, pair, err := e.tokens.CreateGrant(context.Background(), tokens.GrantInput{
		Name: "Claude", Client: "mc_1", Preset: tokens.PresetAssistant, Capabilities: tokens.PresetAssistant.Capabilities(), Devices: []string{allowed.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	grant := e.connect(pair.Access)
	if text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": signIn}, "note": "first"}); isErr {
		t.Fatalf("save: %s", text)
	}
	text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "schedule.add", "slug": "sign-in", "every": "6h", "device": other.ID})
	if isErr {
		t.Fatalf("add: %s", text)
	}
	theirs := decode[struct{ Schedule scheduler.Schedule }](t, text).Schedule
	text, isErr, _ = call(t, grant, "molo_studio", map[string]any{"action": "schedule.add", "slug": "sign-in", "every": "6h"})
	if isErr || !strings.Contains(text, allowed.ID) {
		t.Fatalf("add on the allowed device: %s", text)
	}
	text, isErr, _ = call(t, grant, "molo_studio", map[string]any{"action": "schedule.list", "slug": "sign-in"})
	if isErr || strings.Contains(text, theirs.ID) || !strings.Contains(text, allowed.ID) {
		t.Fatalf("list: %s", text)
	}
	if text, isErr, _ := call(t, grant, "molo_studio", map[string]any{"action": "schedule.remove", "schedule": theirs.ID}); !isErr || !strings.Contains(text, "may not use") {
		t.Fatalf("remove another device's schedule: %s", text)
	}
	if text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "schedule.list", "slug": "sign-in"}); isErr || !strings.Contains(text, theirs.ID) {
		t.Fatalf("owner list: %s", text)
	}

	text, isErr, _ = call(t, owner, "molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "params": map[string]any{"email": "me@example.com"}, "device": other.ID})
	if isErr {
		t.Fatalf("run: %s", text)
	}
	var out struct {
		Run runs.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	if text, isErr, _ := call(t, grant, "molo_studio", map[string]any{"action": "script.log", "run": out.Run.ID}); !isErr || !strings.Contains(text, "no such run") {
		t.Fatalf("log of another device's run: %s", text)
	}
	if text, isErr, _ := call(t, grant, "molo_studio", map[string]any{"action": "script.log", "slug": "sign-in"}); isErr || strings.Contains(text, out.Run.ID) {
		t.Fatalf("runs of another device listed: %s", text)
	}
	if text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.log", "slug": "sign-in"}); isErr || !strings.Contains(text, out.Run.ID) {
		t.Fatalf("owner runs: %s", text)
	}
}

const probe = `export const meta = { name: "Probe", description: "Returns what the cart API answered", needs: ["traffic"] } satisfies Meta

// Returns what the cart API answered
export async function run() {
  log("token s3cret-cart")
  return { token: "s3cret-cart" }
}
`

func TestTrafficRunHiddenFromTokensWithoutTraffic(t *testing.T) {
	e := newStudioEnv(t)
	d := e.device(devices.ModeAlwaysOn)
	owner := e.connect(e.token(tokens.PresetAssistant))
	if text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.save", "slug": "probe", "files": map[string]any{"main.ts": probe}, "note": "probe the cart API"}); isErr || !strings.Contains(text, `"saved":true`) {
		t.Fatalf("save: %s", text)
	}
	text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.run", "slug": "probe", "device": d.ID})
	if isErr || !strings.Contains(text, "s3cret-cart") || !strings.Contains(text, `"traffic":true`) {
		t.Fatalf("run: %s", text)
	}
	var out struct {
		Run runs.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	viewer := e.connect(e.token(tokens.PresetViewer))
	for _, args := range []map[string]any{{"run": out.Run.ID}, {"slug": "probe"}} {
		args["action"] = "script.log"
		text, isErr, _ := call(t, viewer, "molo_studio", args)
		if isErr || strings.Contains(text, "s3cret-cart") || !strings.Contains(text, out.Run.ID) {
			t.Fatalf("viewer's script.log %v: %s", args, text)
		}
	}
	if text, _, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.log", "run": out.Run.ID}); !strings.Contains(text, "s3cret-cart") {
		t.Fatalf("owner's script.log: %s", text)
	}
}

func TestHelpAI(t *testing.T) {
	e := newStudioEnv(t)
	cs := e.connect(e.token(tokens.PresetAssistant))
	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "ai"}); isErr || !strings.Contains(text, "ai_budget") || !strings.Contains(text, "s.nullable") {
		t.Fatalf("help ai: %s", text)
	}
	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_help", map[string]any{"topic": "ai"}); !isErr {
		t.Fatalf("viewer reads help ai: %s", text)
	}
}
