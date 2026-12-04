package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/tokens"
)

type fakeAgent struct {
	mu     sync.Mutex
	pkg    string
	next   []string
	inputs []string
}

func (f *fakeAgent) setPkg(p string) {
	f.mu.Lock()
	f.pkg = p
	f.mu.Unlock()
}

func (f *fakeAgent) taken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.inputs
	f.inputs = nil
	return out
}

func (f *fakeAgent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/v1/device/ui":
		if len(f.next) > 0 {
			f.pkg, f.next = f.next[0], f.next[1:]
		}
		nodes := []contract.UINode{{Parent: -1, Class: "android.widget.FrameLayout", Package: f.pkg, W: 360, H: 780}}
		if f.pkg != "com.example.launcher" {
			nodes = append(nodes, contract.UINode{Parent: 0, Class: "android.widget.Button", Text: "Pay now", Package: f.pkg, Clickable: true, Enabled: true, X: 24, Y: 300, W: 312, H: 48})
		}
		_ = json.NewEncoder(w).Encode(contract.UIHierarchy{Package: f.pkg, Nodes: nodes})
	case "/v1/device/input":
		f.inputs = append(f.inputs, "input")
		_, _ = w.Write([]byte(`{}`))
	case "/v1/camera", "/v1/camera/file":
		f.inputs = append(f.inputs, strings.TrimPrefix(r.URL.Path, "/v1/"))
		_ = json.NewEncoder(w).Encode(contract.Camera{Available: true, Source: contract.CameraBars})
	case "/v1/adb/run":
		_ = json.NewEncoder(w).Encode(contract.ADBRunResult{Output: "package:com.revolut.revolut versionCode:3\npackage:com.example.shop versionCode:1\n"})
	default:
		if strings.HasPrefix(r.URL.Path, "/v1/device/actions/") && !strings.HasSuffix(r.URL.Path, "/unlock") {
			f.inputs = append(f.inputs, strings.TrimPrefix(r.URL.Path, "/v1/device/actions/"))
		}
		_, _ = w.Write([]byte(`{}`))
	}
}

type fixedBlocks struct{ l appblock.Blocklist }

func (b fixedBlocks) Get(context.Context, string) (appblock.Blocklist, error) { return b.l, nil }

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

type safetyEnv struct {
	s     *Server
	agent *fakeAgent
	hub   *activity.Hub
	asks  *approvals.Store
	clk   *clock
	c     caller
}

func newSafetyEnv(t *testing.T, blocks appblock.Blocklist) *safetyEnv {
	t.Helper()
	fa := &fakeAgent{pkg: "com.example.shop"}
	srv := httptest.NewServer(fa)
	t.Cleanup(srv.Close)
	e := &safetyEnv{agent: fa, hub: activity.New(0, nil), clk: &clock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}}
	e.asks = approvals.New(e.clk.now, ApprovalEvents(e.hub))
	f := &scripted{states: []devices.State{devices.StateRunning}, agent: srv.URL}
	e.s = New(Options{Devices: f, Activity: e.hub, Poll: time.Millisecond, ApprovalWait: 50 * time.Millisecond})
	e.s.AttachSafety(e.asks, fixedBlocks{blocks})
	e.c = caller{token: tokens.Token{ID: "t1", Name: "Claude", Capabilities: tokens.All()}, name: "Claude"}
	return e
}

func resultJSON(t *testing.T, res *sdk.CallToolResult) map[string]any {
	t.Helper()
	text := firstText(res)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return out
}

func steps(raw ...map[string]any) []map[string]any { return raw }

func TestConfirmFlow(t *testing.T) {
	ctx := context.Background()
	e := newSafetyEnv(t, appblock.Blocklist{})
	pay := steps(map[string]any{"confirm": "Pay 4.99 €", "note": "checkout"}, map[string]any{"tap": "Pay now"})
	ask := func(t *testing.T, batch []map[string]any) string {
		t.Helper()
		res := e.s.do(ctx, e.c, DoInput{Steps: batch, Observe: "none"})
		out := resultJSON(t, res)
		if res.IsError || out["status"] != CodeAwaiting || out["completed"].(float64) != 0 || out["approval"] == nil {
			t.Fatalf("ask = %v (isError %v)", out, res.IsError)
		}
		if len(e.agent.taken()) != 0 {
			t.Fatal("nothing runs before the owner answers")
		}
		return out["approval"].(string)
	}
	tests := []struct {
		name    string
		answer  func(id string)
		status  string
		taps    int
		isError bool
	}{
		{"approved", func(id string) { _, _ = e.asks.Decide(id, true) }, "", 1, false},
		{"denied", func(id string) { _, _ = e.asks.Decide(id, false) }, CodeDenied, 0, true},
		{"expired", func(string) { e.clk.add(approvals.TTL) }, CodeDenied, 0, true},
		{"still pending", func(string) {}, CodeAwaiting, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := ask(t, pay)
			pending := e.asks.Pending()
			if len(pending) != 1 || pending[0].Text != "Pay 4.99 €" || pending[0].Note != "checkout" || pending[0].Agent != "Claude" {
				t.Fatalf("pending = %+v", pending)
			}
			tt.answer(id)
			res := e.s.do(ctx, e.c, DoInput{Steps: pay, Observe: "none", Approval: id})
			out := resultJSON(t, res)
			if res.IsError != tt.isError || (tt.status == "" && out["ok"] != true) || (tt.status != "" && out["status"] != tt.status) {
				t.Fatalf("resume = %v (isError %v)", out, res.IsError)
			}
			if got := len(e.agent.taken()); got != tt.taps {
				t.Fatalf("taps = %d", got)
			}
			if tt.name == "approved" {
				if out["completed"].(float64) != 2 || out["resumedAt"].(float64) != 1 {
					t.Fatalf("approved = %v", out)
				}
				again := resultJSON(t, e.s.do(ctx, e.c, DoInput{Steps: pay, Observe: "none", Approval: id}))
				if again["status"] != CodeDenied || !strings.Contains(again["hint"].(string), "already used") {
					t.Fatalf("reused approval = %v", again)
				}
			}
			if tt.name == "expired" && out["reason"] != "expired" {
				t.Fatalf("expired = %v", out)
			}
			if tt.name == "still pending" {
				_, _ = e.asks.Decide(id, false)
			}
		})
	}

	foreign := e.asks.Ask(approvals.Ask{Device: "d1", Token: "t1", Text: "Pay 4.99 €", Call: "x"})
	other := e.s.do(ctx, e.c, DoInput{Steps: steps(map[string]any{"tap": "Pay now"}), Approval: foreign.ID})
	if !other.IsError || !strings.Contains(firstText(other), "another call") {
		t.Fatalf("approval of another call: %s", firstText(other))
	}
	_, _ = e.asks.Decide(foreign.ID, false)

	go func() {
		for len(e.asks.Pending()) == 0 {
			time.Sleep(time.Millisecond)
		}
		_, _ = e.asks.Decide(e.asks.Pending()[0].ID, true)
	}()
	e.s.opts.ApprovalWait = 5 * time.Second
	res := e.s.do(ctx, e.c, DoInput{Steps: pay, Observe: "none"})
	if out := resultJSON(t, res); res.IsError || out["ok"] != true || out["completed"].(float64) != 2 {
		t.Fatalf("answered while waiting = %v", out)
	}
	e.agent.taken()

	e.s.opts.ApprovalWait = time.Millisecond
	res = e.s.do(ctx, e.c, DoInput{Steps: pay, Observe: "none"})
	if out := resultJSON(t, res); out["status"] != "rate_limited" {
		t.Fatalf("sixth request in 10 minutes = %v", out)
	}

	var actions []string
	for _, ev := range e.hub.Since("d1", 0) {
		if ev.Type == activity.TypeApproval {
			actions = append(actions, ev.Action)
			if ev.Approval == "" || ev.Note != "Pay 4.99 €" {
				t.Fatalf("approval event = %+v", ev)
			}
		}
	}
	want := "pending approved pending denied pending expired pending denied pending denied pending approved"
	if strings.Join(actions, " ") != want {
		t.Fatalf("approval events = %v", actions)
	}
}

func TestAppBlocked(t *testing.T) {
	ctx := context.Background()
	e := newSafetyEnv(t, appblock.Default())
	e.agent.setPkg("com.revolut.revolut")
	tests := []struct {
		name   string
		steps  []map[string]any
		status string
		inputs int
	}{
		{"tap in a bank app", steps(map[string]any{"tap": "Pay now"}), CodeAppBlocked, 0},
		{"back in a bank app", steps(map[string]any{"back": true}), CodeAppBlocked, 0},
		{"home leaves it", steps(map[string]any{"home": true}), "", 1},
		{"launch a password manager", steps(map[string]any{"launch": "com.x8bit.bitwarden"}), CodeAppBlocked, 0},
		{"a code to a bank app's camera", steps(map[string]any{"camera": map[string]any{"code": map[string]any{"text": "PAY-1"}}}), CodeAppBlocked, 0},
		{"camera off in a bank app", steps(map[string]any{"camera": "off"}), "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := e.s.do(ctx, e.c, DoInput{Steps: tt.steps, Observe: "diff"})
			out := resultJSON(t, res)
			if (tt.status == "") != (out["ok"] == true) || (tt.status != "" && out["status"] != tt.status) {
				t.Fatalf("do = %v", out)
			}
			if got := len(e.agent.taken()); got != tt.inputs {
				t.Fatalf("inputs = %d", got)
			}
			if tt.status == CodeAppBlocked && out["app"] == nil {
				t.Fatalf("no app in %v", out)
			}
			if strings.Contains(firstText(&sdk.CallToolResult{Content: res.Content[1:]}), "Pay now") {
				t.Fatal("the observed screen of a blocked app leaked")
			}
		})
	}

	for _, action := range []string{"ui", "screen", "codes", "images"} {
		res := e.s.look(ctx, e.c, LookInput{Action: action})
		out := resultJSON(t, res)
		if res.IsError || out["status"] != CodeAppBlocked || out["reason"] != "banking" || len(res.Content) != 1 {
			t.Fatalf("look %s = %v", action, out)
		}
	}
	res := e.s.look(ctx, e.c, LookInput{Action: "apps"})
	if text := firstText(res); !strings.Contains(text, `"package":"com.revolut.revolut","versionCode":3,"blocked":"banking"`) || strings.Contains(text, `"versionCode":1,"blocked"`) {
		t.Fatalf("apps = %s", text)
	}

	e.agent.setPkg("com.example.shop")
	if out := resultJSON(t, e.s.do(ctx, e.c, DoInput{Steps: steps(map[string]any{"tap": "Pay now"}), Observe: "none"})); out["ok"] != true {
		t.Fatalf("ordinary app = %v", out)
	}
	if res := e.s.look(ctx, e.c, LookInput{Action: "ui"}); res.IsError || !strings.Contains(firstText(res), "Pay now") {
		t.Fatalf("ordinary ui = %s", firstText(res))
	}

	e.s.opts.Leases.Revoke("t1")
	if _, err := e.s.ScriptDo(ctx, activity.Actor{Kind: activity.ActorScript, Name: "promo · owner"}, "d1", json.RawMessage(`{"steps":[{"launch":"com.revolut.revolut"}]}`)); err == nil || !strings.Contains(err.Error(), CodeAppBlocked) {
		t.Fatalf("script launch of a bank app: %v", err)
	}
}

func TestAppBlockedWhileResolving(t *testing.T) {
	ctx := context.Background()
	e := newSafetyEnv(t, appblock.Default())
	e.agent.mu.Lock()
	e.agent.pkg, e.agent.next = "com.example.launcher", []string{"com.example.launcher", "com.example.launcher", "com.revolut.revolut"}
	e.agent.mu.Unlock()
	res := e.s.do(ctx, e.c, DoInput{Steps: steps(map[string]any{"tap": "Pay now", "timeoutMs": 2000}), Observe: "none"})
	out := resultJSON(t, res)
	if out["status"] != CodeAppBlocked || out["app"] != "com.revolut.revolut" {
		t.Fatalf("do = %v", out)
	}
	if got := e.agent.taken(); len(got) != 0 {
		t.Fatalf("tapped inside a blocked app that opened while waiting: %v", got)
	}
}

func TestScriptConfirm(t *testing.T) {
	ctx := context.Background()
	e := newSafetyEnv(t, appblock.Blocklist{})
	actor := activity.Actor{Kind: activity.ActorScript, Name: "promo · owner"}
	raw := json.RawMessage(`{"steps":[{"tap":"Pay now"},{"confirm":"Send the order"},{"tap":"Pay now"}]}`)
	tests := []struct {
		name    string
		approve bool
		err     string
		taps    int
	}{
		{"approved", true, "", 2},
		{"denied", false, "step 2: denied_by_owner", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			go func() {
				for len(e.asks.Pending()) == 0 {
					time.Sleep(time.Millisecond)
				}
				p := e.asks.Pending()[0]
				if p.AgentKind != "script" || p.Text != "Send the order" {
					t.Errorf("pending = %+v", p)
				}
				_, _ = e.asks.Decide(p.ID, tt.approve)
			}()
			out, err := e.s.ScriptDo(ctx, actor, "d1", raw)
			if tt.err == "" && (err != nil || out.(map[string]any)["completed"] != 3) {
				t.Fatalf("out = %v, %v", out, err)
			}
			if tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
				t.Fatalf("err = %v", err)
			}
			if got := len(e.agent.taken()); got != tt.taps {
				t.Fatalf("taps = %d", got)
			}
		})
	}
}
