package scripthost_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
)

const hostEnv = "MOLO_TEST_SCRIPT_HOST"

func TestMain(m *testing.M) {
	if os.Getenv(hostEnv) == "1" {
		if err := scripthost.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
			os.Stderr.WriteString(err.Error())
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

type call struct {
	method string
	params map[string]any
}

type fake struct {
	mu     sync.Mutex
	calls  []call
	answer func(method string, params map[string]any) (any, error)
}

func (f *fake) Call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var p map[string]any
	_ = json.Unmarshal(raw, &p)
	f.mu.Lock()
	f.calls = append(f.calls, call{method, p})
	n := len(f.calls)
	f.mu.Unlock()
	if f.answer != nil {
		return f.answer(method, p)
	}
	switch method {
	case "step.begin":
		return n, nil
	case "device.look":
		return "[e1] Button \"Active SAVE10\"", nil
	case "device.do":
		return map[string]any{"ok": true, "completed": 2, "device": "d1"}, nil
	}
	return nil, nil
}

func (f *fake) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.method)
	}
	return out
}

func compileTS(t *testing.T, src string) string {
	t.Helper()
	s, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Save(studio.SaveInput{Slug: "t", Files: map[string]string{"main.ts": src}, Note: "test"})
	if err != nil || !res.Saved {
		t.Fatalf("save: %+v, %v", res, err)
	}
	_, bundle, err := s.Bundle("t", "")
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

const promo = `export const meta = { name: "Promo" } as const satisfies Meta

interface P { code: string; skip?: boolean }

// Activates the code; a rerun skips it
export async function run(p: P) {
  log("start", { code: p.code })
  await sleep(10)
  const r = await step({
    why: ` + "`Type the promo code ${p.code} on the promo tab`" + `,
    done: async () => !!p.skip,
    act: async () => {
      await device.do([{ tap: "text~=Promo" }, { type: p.code, submit: true }], { observe: "none" })
    },
    verify: async () => (await device.look("ui", { find: p.code })).includes("Active"),
  })
  return { status: r.status, params: params.code }
}
`

func TestRoundTrip(t *testing.T) {
	bundle := compileTS(t, promo)
	tests := []struct {
		name    string
		params  string
		status  string
		methods []string
	}{
		{"runs the step", `{"code":"SAVE10"}`, "ok", []string{"log", "step.begin", "device.do", "device.look", "step.end"}},
		{"skips a done step", `{"code":"SAVE10","skip":true}`, "skipped", []string{"log", "step.begin", "step.end"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fake{}
			res := scripthost.Run(context.Background(), scripthost.Options{Command: self, Bundle: bundle, Params: json.RawMessage(tt.params), Backend: f, Timeout: 20 * time.Second})
			if res.Error != "" {
				t.Fatalf("run: %+v", res)
			}
			var out map[string]any
			if err := json.Unmarshal(res.Value, &out); err != nil || out["status"] != tt.status || out["params"] != "SAVE10" {
				t.Fatalf("result %s, %v", res.Value, err)
			}
			if got := strings.Join(f.methods(), ","); got != strings.Join(tt.methods, ",") {
				t.Fatalf("calls %s, want %s", got, strings.Join(tt.methods, ","))
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.calls[0].params["text"] != `start {"code":"SAVE10"}` {
				t.Errorf("log = %v", f.calls[0].params)
			}
			if why := f.calls[1].params["why"]; why != "Type the promo code SAVE10 on the promo tab" {
				t.Errorf("why = %v", why)
			}
			last := f.calls[len(f.calls)-1].params
			if last["status"] != tt.status {
				t.Errorf("step.end = %v", last)
			}
			if tt.status == "ok" {
				do := f.calls[2].params
				if steps, _ := do["steps"].([]any); len(steps) != 2 || do["observe"] != "none" {
					t.Errorf("device.do = %v", do)
				}
			}
		})
	}
}

func TestFailures(t *testing.T) {
	verifyFails := compileTS(t, `export const meta = { name: "V" }
// Fails verification
export async function run() {
  await step({ why: "Tap the button that never works", done: () => false, act: () => device.do([{ tap: "x" }]), verify: async () => false })
}
`)
	doFails := compileTS(t, `export const meta = { name: "D" }
// The device call fails
export async function run() {
  await step({ why: "Tap something that is not there", done: () => false, act: () => device.do([{ tap: "x" }]), verify: () => true })
}
`)
	tests := []struct {
		name   string
		bundle string
		answer func(string, map[string]any) (any, error)
		opts   func(*scripthost.Options)
		reason string
		error  string
	}{
		{name: "verify fails", bundle: verifyFails, reason: scripthost.ReasonError, error: "verify failed: Tap the button that never works"},
		{
			name: "device call fails", bundle: doFails, reason: scripthost.ReasonError, error: "no element matches x",
			answer: func(m string, _ map[string]any) (any, error) {
				if m == "device.do" {
					return nil, errors.New("no element matches x")
				}
				return 1, nil
			},
		},
		{name: "throws", bundle: `var __molo_script = { run: async () => { throw new Error("boom") } }`, reason: scripthost.ReasonError, error: "boom"},
		{
			name: "an oversized call kills the host", reason: scripthost.ReasonCrashed, error: "message over 1024 KiB",
			bundle: `var __molo_script = { run: () => device.do([{ type: "x".repeat(2e6) }]) }`,
		},
		{name: "a huge error is cut", bundle: `var __molo_script = { run: () => { throw "x".repeat(1e6) } }`, reason: scripthost.ReasonError, error: "xxx…"},
		{name: "no run", bundle: `var __molo_script = {}`, reason: scripthost.ReasonError, error: "export function run"},
		{name: "eval is gone", bundle: `var __molo_script = { run: () => globalThis["ev" + "al"]("1") }`, reason: scripthost.ReasonError, error: "no member 'eval'"},
		{name: "Function is gone", bundle: `var __molo_script = { run: () => (function(){}).constructor("return 1")() }`, reason: scripthost.ReasonError, error: "TypeError"},
		{name: "no network or files", bundle: `var __molo_script = { run: () => [typeof fetch, typeof require, typeof process, typeof XMLHttpRequest].join(",") }`},
		{
			name: "busy loop times out", bundle: `var __molo_script = { run: () => { for (;;) {} } }`, reason: scripthost.ReasonTimeout, error: "ran out of time",
			opts: func(o *scripthost.Options) { o.Timeout = 300 * time.Millisecond },
		},
		{
			name: "sleep times out", bundle: `var __molo_script = { run: async () => { for (;;) await sleep(50000) } }`, reason: scripthost.ReasonTimeout, error: "ran out of time",
			opts: func(o *scripthost.Options) { o.Timeout = 300 * time.Millisecond },
		},
		{
			name: "too many calls", bundle: `var __molo_script = { run: () => { for (let i = 0; i < 100; i++) log(i) } }`, reason: scripthost.ReasonStepLimit, error: "more than 5 calls",
			opts: func(o *scripthost.Options) { o.MaxCalls = 5 },
		},
		{
			name: "a silent host is killed", reason: scripthost.ReasonTimeout, error: "longer than",
			opts: func(o *scripthost.Options) {
				o.Timeout, o.Grace = 200*time.Millisecond, 200*time.Millisecond
				o.Command = func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, "sleep", "30") }
			},
		},
		{
			name: "a host that exits", reason: scripthost.ReasonCrashed,
			opts: func(o *scripthost.Options) {
				o.Command = func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, "true") }
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := scripthost.Options{Command: self, Bundle: tt.bundle, Backend: &fake{answer: tt.answer}, Timeout: 20 * time.Second}
			if tt.opts != nil {
				tt.opts(&o)
			}
			start := time.Now()
			res := scripthost.Run(context.Background(), o)
			if time.Since(start) > 10*time.Second {
				t.Fatalf("took %s", time.Since(start))
			}
			if res.Reason != tt.reason || !strings.Contains(res.Error, tt.error) {
				t.Fatalf("result %+v, want reason %q and error with %q", res, tt.reason, tt.error)
			}
			if tt.name == "no network or files" && string(res.Value) != `"undefined,undefined,undefined,undefined"` {
				t.Fatalf("globals: %s", res.Value)
			}
		})
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	res := scripthost.Run(ctx, scripthost.Options{Command: self, Bundle: `var __molo_script = { run: () => { for (;;) {} } }`, Backend: &fake{}, Timeout: 20 * time.Second})
	if res.Reason != scripthost.ReasonCanceled {
		t.Fatalf("result %+v", res)
	}
}

func TestMemoryLimit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the RSS watchdog reads /proc; elsewhere only GOMEMLIMIT and the timeout apply")
	}
	res := scripthost.Run(context.Background(), scripthost.Options{
		Command: self, Backend: &fake{}, Timeout: 20 * time.Second, MaxRSS: 48 << 20, Poll: 20 * time.Millisecond,
		Bundle: `var __molo_script = { run: () => { const a = []; for (;;) a.push(new Array(1e5).fill(a.length)) } }`,
	})
	if res.Reason != scripthost.ReasonMemoryLimit {
		t.Fatalf("result %+v", res)
	}
}
