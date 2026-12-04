package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type harness struct {
	srv    *Server
	http   *httptest.Server
	client *Client
	clock  *clock
	bin    string
	tmp    string
}

func newHarness(t *testing.T, mod func(*Config)) *harness {
	t.Helper()
	h := &harness{clock: &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}, bin: t.TempDir(), tmp: t.TempDir()}
	cfg := Config{
		Secret:    testSecret,
		Fake:      true,
		Version:   "test",
		BinDir:    h.bin,
		TmpDir:    h.tmp,
		Env:       []string{"PATH=" + os.Getenv("PATH"), "MOLO_AGENTD_SECRET=" + testSecret, "ANTHROPIC_API_KEY=inherited", "KEEP=1"},
		Logger:    slog.New(slog.DiscardHandler),
		Now:       h.clock.Now,
		KillAfter: 300 * time.Millisecond,
		KeepAlive: 50 * time.Millisecond,
	}
	if mod != nil {
		mod(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.srv = s
	h.http = httptest.NewServer(s.Handler())
	h.client = NewClient(h.http.URL, testSecret, h.http.Client())
	t.Cleanup(func() {
		h.http.Close()
		s.Close()
	})
	return h
}

func (h *harness) wait(t *testing.T, id string) Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var res *Result
	err := h.client.Events(ctx, id, 0, func(e Event) error {
		if e.Type == EventResult {
			res = e.Result
		}
		return nil
	})
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	return *res
}

func apiErr(t *testing.T, err error, status int, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Status != status || e.Code != code {
		t.Fatalf("err = %v, want %d %s", err, status, code)
	}
}

func TestNewNeedsLongSecret(t *testing.T) {
	if _, err := New(Config{Secret: "short"}); err == nil {
		t.Fatal("a short secret was accepted")
	}
}

func TestAuth(t *testing.T) {
	h := newHarness(t, nil)
	cases := []struct {
		name, header string
		want         int
	}{
		{"none", "", http.StatusUnauthorized},
		{"wrong", "Bearer " + strings.Repeat("x", 32), http.StatusUnauthorized},
		{"no scheme", testSecret, http.StatusUnauthorized},
		{"right", "Bearer " + testSecret, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, h.http.URL+"/v1/health", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			resp, err := h.http.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.want == http.StatusUnauthorized {
				var eb ErrorBody
				_ = json.NewDecoder(resp.Body).Decode(&eb)
				if eb.Code != CodeUnauthorized {
					t.Fatalf("code = %q", eb.Code)
				}
			}
		})
	}
}

func TestHealth(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Proxy = "egress:3128" })
	got, err := h.client.Health(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "test" || got.Proxy != "egress" || len(got.Backends) != 4 {
		t.Fatalf("health = %+v", got)
	}
	for _, b := range got.Backends[:3] {
		if b.Installed || b.LoggedIn != nil {
			t.Errorf("%s = %+v, want not installed", b.Name, b)
		}
	}
	if !got.Backends[2].Experiment || got.Backends[3].Name != BackendFake || !got.Backends[3].Installed {
		t.Fatalf("backends = %+v", got.Backends)
	}
}

func TestFakeAnswer(t *testing.T) {
	h := newHarness(t, nil)
	st, err := h.client.Start(t.Context(), TaskRequest{ID: "t1", Backend: BackendFake, Prompt: "What is on the screen of the first device right now, please tell me", Schema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if st.ID != "t1" || st.Status != StatusRunning {
		t.Fatalf("start = %+v", st)
	}
	res := h.wait(t, "t1")
	if res.Status != StatusOK || res.Answer != "fake: What is on the screen of the first device right now, please " || string(res.Structured) != `{"n":0}` || res.Turns != 1 {
		t.Fatalf("result = %+v %s", res, res.Structured)
	}
	got, err := h.client.Task(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusOK || got.Result == nil || len(got.Events) != 3 || got.Events[2].Seq != 3 {
		t.Fatalf("task = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(h.tmp, "molo-tasks", "t1")); !os.IsNotExist(err) {
		t.Fatalf("task dir left: %v", err)
	}
}

func TestInvalid(t *testing.T) {
	h := newHarness(t, nil)
	cases := []struct {
		name string
		req  TaskRequest
	}{
		{"unknown backend", TaskRequest{Backend: "gpt", Prompt: "x"}},
		{"not installed", TaskRequest{Backend: BackendClaude, Prompt: "x"}},
		{"empty prompt", TaskRequest{Backend: BackendFake, Prompt: " "}},
		{"act without mcp", TaskRequest{Backend: BackendFake, Mode: ModeAct, Prompt: "x"}},
		{"act with a bad url", TaskRequest{Backend: BackendFake, Mode: ModeAct, Prompt: "x", MCP: &MCPServer{URL: "file:///x", Token: "t"}}},
		{"bad mode", TaskRequest{Backend: BackendFake, Mode: "dream", Prompt: "x"}},
		{"bad id", TaskRequest{ID: "../x", Backend: BackendFake, Prompt: "x"}},
		{"bad schema", TaskRequest{Backend: BackendFake, Prompt: "x", Schema: json.RawMessage(`[1]`)}},
		{"bad tool", TaskRequest{Backend: BackendFake, Mode: ModeAct, Prompt: "x", MCP: &MCPServer{URL: "http://s/mcp", Token: "t"}, Tools: []string{"a,b"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.client.Start(t.Context(), tc.req)
			apiErr(t, err, http.StatusBadRequest, CodeInvalid)
		})
	}
	_, err := h.client.Task(t.Context(), "nope")
	apiErr(t, err, http.StatusNotFound, CodeNotFound)
}

func TestFakeDisabled(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Fake = false })
	_, err := h.client.Start(t.Context(), TaskRequest{Backend: BackendFake, Prompt: "x"})
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)
	_, err = h.client.Backend(t.Context(), BackendFake)
	apiErr(t, err, http.StatusNotFound, CodeNotFound)
}

func TestBusyAndCancel(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "a", Backend: BackendFake, Prompt: "[fake:sleep 10s]"}); err != nil {
		t.Fatal(err)
	}
	_, err := h.client.Start(t.Context(), TaskRequest{ID: "b", Backend: BackendFake, Prompt: "x"})
	apiErr(t, err, http.StatusConflict, CodeBusy)
	b, err := h.client.Backend(t.Context(), BackendFake)
	if err != nil || !b.Busy {
		t.Fatalf("backend = %+v, %v", b, err)
	}
	_, err = h.client.Start(t.Context(), TaskRequest{ID: "a", Backend: BackendFake, Prompt: "x"})
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)
	if err := h.client.Cancel(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	if res := h.wait(t, "a"); res.Status != StatusCanceled {
		t.Fatalf("result = %+v", res)
	}
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "b", Backend: BackendFake, Prompt: "x"}); err != nil {
		t.Fatalf("start after cancel: %v", err)
	}
	h.wait(t, "b")
}

func TestTimeout(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "slow", Backend: BackendFake, Prompt: "[fake:sleep 10s]", TimeoutSec: 1}); err != nil {
		t.Fatal(err)
	}
	if res := h.wait(t, "slow"); res.Status != StatusTimeout || res.Code != CodeTimeout {
		t.Fatalf("result = %+v", res)
	}
}

func TestEventsReplay(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "r", Backend: BackendFake, Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	h.wait(t, "r")
	cases := []struct {
		after int
		seqs  []int
	}{{0, []int{1, 2, 3}}, {1, []int{2, 3}}, {2, []int{3}}, {-5, []int{1, 2, 3}}}
	for _, tc := range cases {
		var seqs []int
		err := h.client.Events(t.Context(), "r", tc.after, func(e Event) error {
			seqs = append(seqs, e.Seq)
			return nil
		})
		if err != nil || len(seqs) != len(tc.seqs) || seqs[0] != tc.seqs[0] {
			t.Fatalf("after %d: seqs %v, err %v", tc.after, seqs, err)
		}
	}
}

func TestEventsLive(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "l", Backend: BackendFake, Prompt: "[fake:sleep 300ms] hi"}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, h.http.URL+"/v1/tasks/l/events", nil)
	req.Header.Set("Authorization", "Bearer "+testSecret)
	resp, err := h.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	if resp.Header.Get("Content-Type") != "text/event-stream" || !strings.Contains(s, "id: 1\ndata: {") ||
		!strings.Contains(s, ": keep-alive") || !strings.Contains(s, `"type":"result"`) {
		t.Fatalf("stream = %q", s)
	}
}

func TestForget(t *testing.T) {
	h := newHarness(t, nil)
	if _, err := h.client.Start(t.Context(), TaskRequest{ID: "f", Backend: BackendFake, Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	h.wait(t, "f")
	h.clock.Add(59 * time.Minute)
	if _, err := h.client.Task(t.Context(), "f"); err != nil {
		t.Fatalf("forgotten too early: %v", err)
	}
	h.clock.Add(2 * time.Minute)
	_, err := h.client.Task(t.Context(), "f")
	apiErr(t, err, http.StatusNotFound, CodeNotFound)
}

func TestFakeAct(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "molo-test", Version: "1"}, nil)
	var gotNote string
	mcp.AddTool(srv, &mcp.Tool{Name: "molo_look"}, func(_ context.Context, _ *mcp.CallToolRequest, in struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	},
	) (*mcp.CallToolResult, any, error) {
		gotNote = in.Note
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pixel-1 running\nmore"}}}, nil, nil
	})
	inner := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mcpHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer task-token" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer mcpHTTP.Close()

	h := newHarness(t, nil)
	cases := []struct {
		token  string
		status string
	}{{"task-token", StatusOK}, {"wrong", StatusFailed}}
	for i, tc := range cases {
		id := "act" + string(rune('0'+i))
		_, err := h.client.Start(t.Context(), TaskRequest{ID: id, Backend: BackendFake, Mode: ModeAct, Prompt: "look", MCP: &MCPServer{URL: mcpHTTP.URL, Token: tc.token}})
		if err != nil {
			t.Fatal(err)
		}
		res := h.wait(t, id)
		if res.Status != tc.status {
			t.Fatalf("%s: result = %+v", tc.token, res)
		}
		if tc.status != StatusOK {
			continue
		}
		if res.Answer != "fake: looked at the devices\npixel-1 running" || gotNote != "fake agent: listing devices" {
			t.Fatalf("answer = %q note %q", res.Answer, gotNote)
		}
		st, _ := h.client.Task(t.Context(), id)
		var types []string
		for _, e := range st.Events {
			types = append(types, e.Type)
		}
		if strings.Join(types, ",") != "init,log,tool_call,tool_result,text,result" {
			t.Fatalf("events = %v", types)
		}
		if call := st.Events[2]; call.Tool != "molo_look" || !strings.Contains(string(call.Args), `"devices"`) {
			t.Fatalf("call = %+v", call)
		}
	}
}

func writeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeScript(t *testing.T) {
	logDir := t.TempDir()
	h := newHarness(t, func(c *Config) { c.Proxy = "egress:3128" })
	writeScript(t, h.bin, "claude", `
env > `+logDir+`/env
printf '%s\n' "$@" > `+logDir+`/args
cat > `+logDir+`/stdin
pwd > `+logDir+`/pwd
echo '{"type":"system","subtype":"init","model":"claude-test"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Hi."}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Hi.","total_cost_usd":0.01,"num_turns":1,"duration_ms":5,"usage":{"input_tokens":3,"output_tokens":2}}'
`)
	_, err := h.client.Start(t.Context(), TaskRequest{
		ID: "c1", Backend: BackendClaude, Mode: ModeAct, Prompt: "say hi", APIKey: "sk-task",
		MCP: &MCPServer{URL: "http://server:8080/mcp", Token: "tok-1"}, Tools: []string{"molo_look"},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := h.wait(t, "c1")
	if res.Status != StatusOK || res.Answer != "Hi." || res.CostUSD == nil || *res.CostUSD != 0.01 || res.Model != "claude-test" {
		t.Fatalf("result = %+v", res)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(logDir, name))
		return string(b)
	}
	env := read("env")
	for _, want := range []string{"ANTHROPIC_API_KEY=sk-task", "KEEP=1", "HTTPS_PROXY=http://agent:" + ProxyPassword(testSecret) + "@egress:3128", "NO_PROXY=server,localhost,127.0.0.1"} {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("env lacks %s", want)
		}
	}
	for _, bad := range []string{"MOLO_AGENTD_SECRET", "ANTHROPIC_API_KEY=inherited", testSecret} {
		if strings.Contains(env, bad) {
			t.Errorf("env has %s", bad)
		}
	}
	if read("stdin") != "say hi" || !strings.Contains(read("args"), "mcp__molo__molo_look") || !strings.Contains(read("pwd"), "molo-tasks/c1") {
		t.Fatalf("stdin %q args %q pwd %q", read("stdin"), read("args"), read("pwd"))
	}
	if _, err := os.Stat(filepath.Join(h.tmp, "molo-tasks", "c1")); !os.IsNotExist(err) {
		t.Fatal("task dir with the MCP config left behind")
	}
}

func TestScriptCancelKillsGroup(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		cancel bool
		want   string
	}{
		{"sigterm", "echo '{\"type\":\"system\",\"subtype\":\"init\"}'\nsleep 30 &\nwait\n", true, StatusCanceled},
		{"ignores sigterm", "trap '' TERM\necho '{\"type\":\"system\",\"subtype\":\"init\"}'\nsleep 30\n", true, StatusCanceled},
		{"timeout", "echo '{\"type\":\"system\",\"subtype\":\"init\"}'\nsleep 30\n", false, StatusTimeout},
		{"no result", "echo garbage\nexit 3\n", false, StatusFailed},
		{"hangs after result", "echo '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":\"ok\"}'\nsleep 30\n", false, StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			writeScript(t, h.bin, "claude", tc.body)
			start := time.Now()
			if _, err := h.client.Start(t.Context(), TaskRequest{ID: "s", Backend: BackendClaude, Prompt: "x", TimeoutSec: 2}); err != nil {
				t.Fatal(err)
			}
			if tc.cancel {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				_ = h.client.Events(ctx, "s", 0, func(e Event) error {
					if e.Type == EventInit {
						return errors.New("started")
					}
					return nil
				})
				cancel()
				if err := h.client.Cancel(t.Context(), "s"); err != nil {
					t.Fatal(err)
				}
			}
			res := h.wait(t, "s")
			if res.Status != tc.want {
				t.Fatalf("result = %+v", res)
			}
			if d := time.Since(start); d > 6*time.Second {
				t.Fatalf("took %s", d)
			}
		})
	}
}

type scriptedInstall struct {
	claudeCLI
	script string
}

func (c scriptedInstall) installScript() string { return c.script }

func TestInstall(t *testing.T) {
	cases := []struct {
		name, script string
		installed    bool
		errPart      string
	}{
		{"ok", "mkdir -p \"$BIN\" && printf '#!/bin/sh\\necho 9.9.9\\n' > \"$BIN/claude\" && chmod +x \"$BIN/claude\"\n", true, ""},
		{"fails", "echo boom >&2; exit 4\n", false, "boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, func(c *Config) { c.Env = append(c.Env, "BIN="+c.BinDir) })
			h.srv.clis[BackendClaude] = scriptedInstall{script: tc.script}
			b, err := h.client.Install(t.Context(), BackendClaude)
			if err != nil {
				t.Fatal(err)
			}
			if !b.Installing {
				t.Fatalf("backend = %+v", b)
			}
			deadline := time.Now().Add(10 * time.Second)
			for b.Installing && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
				b, err = h.client.Backend(t.Context(), BackendClaude)
				if err != nil {
					t.Fatal(err)
				}
			}
			if b.Installed != tc.installed || !strings.Contains(b.Error, tc.errPart) {
				t.Fatalf("backend = %+v", b)
			}
			if tc.installed && b.Version != "9.9.9" {
				t.Fatalf("version = %q", b.Version)
			}
		})
	}
}

func TestInstallBusy(t *testing.T) {
	h := newHarness(t, nil)
	h.srv.clis[BackendClaude] = scriptedInstall{script: "sleep 1\n"}
	if _, err := h.client.Install(t.Context(), BackendClaude); err != nil {
		t.Fatal(err)
	}
	_, err := h.client.Install(t.Context(), BackendClaude)
	apiErr(t, err, http.StatusConflict, CodeBusy)
	_, err = h.client.Install(t.Context(), BackendFake)
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)
}

func TestClaudeLoginFlow(t *testing.T) {
	h := newHarness(t, nil)
	state := t.TempDir()
	writeScript(t, h.bin, "claude", `
case "$1 $2" in
"--version ") echo "2.1.336 (Claude Code)" ;;
"auth status")
  if [ -f `+state+`/in ]; then echo '{"loggedIn":true,"email":"owner@example.dev","subscriptionType":"max","loginExpiresAt":"2027-01-01T00:00:00Z"}'; exit 0; fi
  echo '{"loggedIn":false,"authMethod":"none","loginExpiresAt":null}'; exit 1 ;;
"auth login")
  echo "If the browser didn't open, visit:"
  echo "https://claude.ai/oauth/authorize?code=true&state=abc"
  printf 'Paste code here if prompted > '
  read code
  echo "$code" > `+state+`/in ;;
"auth logout") rm -f `+state+`/in ;;
esac
`)
	b, err := h.client.Backend(t.Context(), BackendClaude)
	if err != nil || !b.Installed || b.LoggedIn == nil || *b.LoggedIn || b.Version != "2.1.336" {
		t.Fatalf("backend = %+v, %v", b, err)
	}
	b, err = h.client.Login(t.Context(), BackendClaude)
	if err != nil || b.Login == nil || b.Login.URL != "https://claude.ai/oauth/authorize?code=true&state=abc" || !b.Login.NeedsCode {
		t.Fatalf("login = %+v, %v", b, err)
	}
	b, err = h.client.LoginCode(t.Context(), BackendClaude, "the-code#1")
	if err != nil || b.LoggedIn == nil || !*b.LoggedIn || b.Account != "owner@example.dev" || b.Method != "max" || b.ExpiresAt == nil || !b.Login.Done {
		t.Fatalf("after code = %+v, %v", b, err)
	}
	if got, _ := os.ReadFile(filepath.Join(state, "in")); string(got) != "the-code#1\n" {
		t.Fatalf("code = %q", got)
	}
	_, err = h.client.LoginCode(t.Context(), BackendClaude, "again")
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)
	b, err = h.client.Logout(t.Context(), BackendClaude)
	if err != nil || b.LoggedIn == nil || *b.LoggedIn || b.Login != nil {
		t.Fatalf("after logout = %+v, %v", b, err)
	}
}

func TestLoginRestartAndNoURL(t *testing.T) {
	h := newHarness(t, nil)
	writeScript(t, h.bin, "codex", `
case "$1" in
--version) echo "codex-cli 0.174.0" ;;
login)
  if [ "$2" = status ]; then echo "Not logged in"; exit 1; fi
  printf '\033[94mhttps://auth.openai.com/codex/device\033[0m\n'
  printf '   \033[94mWXYZ-98765\033[0m\n'
  sleep 30 ;;
esac
`)
	first, err := h.client.Login(t.Context(), BackendCodex)
	if err != nil || first.Login == nil || first.Login.UserCode != "WXYZ-98765" || first.Login.NeedsCode {
		t.Fatalf("login = %+v, %v", first, err)
	}
	second, err := h.client.Login(t.Context(), BackendCodex)
	if err != nil || second.Login == nil || second.Login.Done {
		t.Fatalf("second login = %+v, %v", second, err)
	}
	_, err = h.client.LoginCode(t.Context(), BackendCodex, "x")
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)

	writeScript(t, h.bin, "agy", "echo 1.5.24\n")
	_, err = h.client.Logout(t.Context(), BackendAgy)
	apiErr(t, err, http.StatusBadRequest, CodeInvalid)
}
