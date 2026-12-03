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
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/runs"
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
