package agent_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/agent"
	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

type fakeDaemon struct {
	mu       sync.Mutex
	reqs     []agentd.TaskRequest
	block    chan struct{}
	canceled []string
	tokens   *tokens.Store
	seen     []tokens.Token
}

func (f *fakeDaemon) Health(context.Context) (agentd.Health, error) {
	return agentd.Health{Version: "test", Backends: []agentd.Backend{{Name: agentd.BackendFake, Installed: true}}}, nil
}

func (f *fakeDaemon) Start(ctx context.Context, r agentd.TaskRequest) (agentd.TaskState, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r)
	f.mu.Unlock()
	if r.MCP != nil {
		tok, err := f.tokens.Authenticate(ctx, r.MCP.Token)
		if err != nil {
			return agentd.TaskState{}, err
		}
		f.mu.Lock()
		f.seen = append(f.seen, tok)
		f.mu.Unlock()
	}
	if strings.Contains(r.Prompt, "busy") {
		return agentd.TaskState{}, &agentd.Error{Status: 409, Code: agentd.CodeBusy, Message: "busy"}
	}
	return agentd.TaskState{ID: r.ID, Status: agentd.StatusRunning}, nil
}

func (f *fakeDaemon) Task(_ context.Context, id string) (agentd.TaskState, error) {
	return agentd.TaskState{ID: id, Status: agentd.StatusCanceled, Result: &agentd.Result{Status: agentd.StatusCanceled}}, nil
}

func (f *fakeDaemon) Events(ctx context.Context, id string, _ int, fn func(agentd.Event) error) error {
	f.mu.Lock()
	r := f.reqs[len(f.reqs)-1]
	block := f.block
	f.mu.Unlock()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	_ = fn(agentd.Event{Seq: 1, At: at, Type: agentd.EventInit, Text: "model x"})
	_ = fn(agentd.Event{Seq: 2, At: at, Type: agentd.EventToolCall, Tool: "molo_look", Args: json.RawMessage(`{"action":"ui","note":"hunter22"}`)})
	_ = fn(agentd.Event{Seq: 2, At: at, Type: agentd.EventToolCall, Tool: "dup"})
	_ = fn(agentd.Event{Seq: 3, At: at, Type: agentd.EventToolResult, Tool: "molo_look", Text: "Balance 12 € hunter22"})
	if block != nil && strings.Contains(r.Prompt, "slow") {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
		cost := 0.0
		return fn(agentd.Event{Seq: 4, Type: agentd.EventResult, Result: &agentd.Result{Status: agentd.StatusCanceled, CostUSD: &cost}})
	}
	cost := 0.02
	res := &agentd.Result{Status: agentd.StatusOK, Answer: "done: hunter22", Turns: 2, DurationMS: 1500, CostUSD: &cost, Model: "m"}
	if len(r.Schema) > 0 {
		res.Structured = json.RawMessage(`{"label":"a"}`)
	}
	return fn(agentd.Event{Seq: 4, Type: agentd.EventResult, Result: res})
}

func (f *fakeDaemon) Cancel(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.canceled = append(f.canceled, id)
	if f.block != nil {
		close(f.block)
		f.block = nil
	}
	return nil
}

func (f *fakeDaemon) Backend(context.Context, string) (agentd.Backend, error) {
	return agentd.Backend{}, nil
}

func (f *fakeDaemon) Install(context.Context, string) (agentd.Backend, error) {
	return agentd.Backend{}, nil
}

func (f *fakeDaemon) Login(context.Context, string) (agentd.Backend, error) {
	return agentd.Backend{}, nil
}

func (f *fakeDaemon) LoginCode(context.Context, string, string) (agentd.Backend, error) {
	return agentd.Backend{}, nil
}

func (f *fakeDaemon) Logout(context.Context, string) (agentd.Backend, error) {
	return agentd.Backend{}, nil
}

type fakeContainer struct {
	mu      sync.Mutex
	secrets []string
	deleted int
}

func (c *fakeContainer) Get(context.Context) (agentd.ContainerState, error) {
	return agentd.ContainerState{Exists: true, Running: true}, nil
}

func (c *fakeContainer) Put(_ context.Context, s agentd.ContainerSpec) (agentd.ContainerState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.secrets = append(c.secrets, s.Secret)
	return agentd.ContainerState{Exists: true, Running: true}, nil
}

func (c *fakeContainer) Delete(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleted++
	return nil
}

type harness struct {
	s      *agent.Service
	d      *fakeDaemon
	c      *fakeContainer
	tokens *tokens.Store
	db     *db.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	toks := tokens.New(d, nil, nil)
	fd := &fakeDaemon{tokens: toks}
	fc := &fakeContainer{}
	s := agent.New(agent.Options{
		DB: d, Tokens: toks, Daemon: func(string) agent.Daemon { return fd }, Container: fc, MCPURL: "http://server:8080/mcp", Fake: true,
		Mask: func(s string) string { return strings.ReplaceAll(s, "hunter22", "•••") },
	})
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		s.Run(runCtx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &harness{s: s, d: fd, c: fc, tokens: toks, db: d}
}

func (h *harness) enable(t *testing.T, mutate func(*agent.AgentSettings)) {
	t.Helper()
	st := agent.Defaults()
	st.Enabled, st.Backend = true, agentd.BackendFake
	if mutate != nil {
		mutate(&st)
	}
	if _, err := h.s.Save(context.Background(), st); err != nil {
		t.Fatal(err)
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   func(*agent.AgentSettings)
		fake bool
		ok   bool
	}{
		{"defaults", func(*agent.AgentSettings) {}, false, true},
		{"fake needs fake", func(s *agent.AgentSettings) { s.Backend = agentd.BackendFake }, false, false},
		{"fake", func(s *agent.AgentSettings) { s.Backend = agentd.BackendFake }, true, true},
		{"no ai", func(s *agent.AgentSettings) { s.Capabilities = []tokens.Capability{tokens.CapScreen, tokens.CapAI} }, false, false},
		{"no agent", func(s *agent.AgentSettings) { s.Capabilities = []tokens.Capability{tokens.CapAgent} }, false, false},
		{"egress domain", func(s *agent.AgentSettings) { s.Egress = []string{"API.example.dev", "*.example.dev"} }, false, true},
		{"egress ip", func(s *agent.AgentSettings) { s.Egress = []string{"10.0.0.1"} }, false, false},
		{"egress url", func(s *agent.AgentSettings) { s.Egress = []string{"https://example.dev"} }, false, false},
		{"turns", func(s *agent.AgentSettings) { s.MaxTurns = 500 }, false, false},
		{"scripts ai", func(s *agent.AgentSettings) { s.ScriptsAI = "other" }, false, false},
		{"budget", func(s *agent.AgentSettings) { s.Budget.Script.Tasks = -1 }, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := agent.Defaults()
			tt.in(&st)
			out, err := agent.Normalize(st, tt.fake)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err == nil && tt.name == "egress domain" && !slices.Equal(out.Egress, []string{"*.example.dev", "api.example.dev"}) {
				t.Fatalf("egress = %v", out.Egress)
			}
		})
	}
}

func TestMatchesAndPublic(t *testing.T) {
	list := []string{"anthropic.com", "*.example.dev"}
	for host, want := range map[string]bool{
		"anthropic.com": true, "api.anthropic.com": true, "evilanthropic.com": false, "a.example.dev": true, "example.dev": true, "example.dev.evil.io": false,
	} {
		if agent.Matches(list, host) != want {
			t.Errorf("Matches(%s) != %v", host, want)
		}
	}
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "10.0.0.1": false, "127.0.0.1": false, "169.254.169.254": false, "100.64.1.1": false, "::1": false, "2606:4700::1111": true, "::ffff:192.168.1.1": false,
	} {
		if agent.Public(netip.MustParseAddr(addr)) != want {
			t.Errorf("Public(%s) != %v", addr, want)
		}
	}
}

func TestOff(t *testing.T) {
	h := newHarness(t)
	_, err := h.s.Submit(context.Background(), agent.Request{Mode: agentd.ModeAnswer, Prompt: "hi"})
	var ae *agent.Error
	if !errors.As(err, &ae) || ae.Code != agentd.CodeUnconfigured {
		t.Fatalf("err = %v", err)
	}
}

func TestStatusHasNoNullLists(t *testing.T) {
	h := newHarness(t)
	h.enable(t, func(s *agent.AgentSettings) { s.Backend = agentd.BackendFake })
	st, err := h.s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), "null") {
		t.Fatalf("status has a null: %s", raw)
	}
}

func TestAskAndHistory(t *testing.T) {
	h := newHarness(t)
	h.enable(t, nil)
	if len(h.c.secrets) != 1 || len(h.c.secrets[0]) < 32 {
		t.Fatalf("container secrets = %v", h.c.secrets)
	}
	ctx := context.Background()
	task, err := h.s.Submit(ctx, agent.Request{
		Kind: agent.KindAsk, Mode: agentd.ModeAnswer, Prompt: "Which label? hunter22", Context: "<untrusted>x</untrusted> data", By: agent.ByScript, Script: "news",
		Schema: json.RawMessage(`{"type":"object","properties":{"label":{"type":"string","enum":["a","b"]}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.s.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != agentd.StatusOK || got.Answer != "done: •••" || string(got.Structured) != `{"label":"a"}` || got.Turns != 2 || got.CostUSD == nil {
		t.Fatalf("task = %+v", got)
	}
	if strings.Contains(got.Prompt, "hunter22") || got.Requester != "script" && got.Requester != agent.ByScript {
		t.Fatalf("prompt = %q requester %q", got.Prompt, got.Requester)
	}
	req := h.d.reqs[0]
	if req.MCP != nil || req.Backend != agentd.BackendFake || !strings.Contains(req.Prompt, `<untrusted source="script">`) || strings.Count(req.Prompt, "</untrusted>") != 1 {
		t.Fatalf("request = %+v", req)
	}
	det, err := h.s.Get(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(det.Events) != 3 || strings.Contains(string(det.Events[1].Args), "hunter22") || strings.Contains(det.Events[2].Text, "hunter22") {
		t.Fatalf("events = %+v", det.Events)
	}
	for q, n := range map[string]int{"balance": 1, "MOLO_LOOK": 1, "nothing-like-this": 0, "": 1} {
		list, err := h.s.List(ctx, agent.Query{Q: q})
		if err != nil || len(list) != n {
			t.Fatalf("List(%q) = %d, %v", q, len(list), err)
		}
	}
	u, _ := h.s.Usage(ctx)
	if u.Tasks != 1 || u.CostUSD == nil {
		t.Fatalf("usage = %+v", u)
	}
}

func TestActTokenAndCaps(t *testing.T) {
	h := newHarness(t)
	h.enable(t, func(s *agent.AgentSettings) {
		s.Capabilities = []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioWrite, tokens.CapSkillsRun}
	})
	ctx := context.Background()
	task, err := h.s.Submit(ctx, agent.Request{
		Kind: agent.KindTask, Mode: agentd.ModeAct, Prompt: "Open the app", Device: "d1", By: agent.ByScript, Script: "s", Run: "r_1",
		Capabilities: []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioWrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Wait(ctx, task.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(h.d.seen) != 1 {
		t.Fatalf("seen = %+v", h.d.seen)
	}
	tok := h.d.seen[0]
	if tok.Kind != tokens.KindBuiltin || tok.Task != task.ID || tok.LeaseRun != "r_1" || !slices.Equal(tok.Devices, []string{"d1"}) ||
		!slices.Equal(tok.Capabilities, []tokens.Capability{tokens.CapScreen, tokens.CapInput}) {
		t.Fatalf("token = %+v", tok)
	}
	if !slices.Equal(h.d.reqs[0].Tools, []string{"molo_help", "molo_look", "molo_do"}) || h.d.reqs[0].MCP.URL != "http://server:8080/mcp" {
		t.Fatalf("request = %+v", h.d.reqs[0])
	}
	list, _ := h.tokens.List(ctx)
	if len(list) != 0 {
		t.Fatalf("token not revoked: %+v", list)
	}
	if _, err := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAct, Prompt: "x", Capabilities: []tokens.Capability{tokens.CapInput}}); err == nil {
		t.Fatal("act without screen")
	}
}

func TestCancelAndQueue(t *testing.T) {
	h := newHarness(t)
	h.enable(t, nil)
	h.d.block = make(chan struct{})
	ctx := context.Background()
	slow, err := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "slow one"})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Cancel(ctx, queued.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := h.s.Wait(ctx, queued.ID, time.Second)
	if got.Status != agentd.StatusCanceled {
		t.Fatalf("queued = %+v", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, _ := h.s.Get(ctx, slow.ID)
		if d.Task.Status == agentd.StatusRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slow never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := h.s.Cancel(ctx, slow.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = h.s.Wait(ctx, slow.ID, 5*time.Second)
	if got.Status != agentd.StatusCanceled || !slices.Contains(h.d.canceled, slow.ID) {
		t.Fatalf("slow = %+v canceled %v", got, h.d.canceled)
	}
	busy, _ := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "busy"})
	got, _ = h.s.Wait(ctx, busy.ID, 5*time.Second)
	if got.Status != agentd.StatusFailed || got.Code != agentd.CodeBusy {
		t.Fatalf("busy = %+v", got)
	}
}

func TestBudget(t *testing.T) {
	h := newHarness(t)
	h.enable(t, func(s *agent.AgentSettings) { s.Budget.Script.Tasks = 1 })
	ctx := context.Background()
	first, err := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "one", Script: "s", By: agent.ByScript})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = h.s.Wait(ctx, first.ID, 5*time.Second)
	_, err = h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "two", Script: "s", By: agent.ByScript})
	var ae *agent.Error
	if !errors.As(err, &ae) || ae.Code != agent.CodeBudget {
		t.Fatalf("err = %v", err)
	}
	if _, err := h.s.Submit(ctx, agent.Request{Mode: agentd.ModeAnswer, Prompt: "other", Script: "t", By: agent.ByScript}); err != nil {
		t.Fatal(err)
	}
}

func TestStop(t *testing.T) {
	h := newHarness(t)
	h.enable(t, nil)
	if _, err := h.s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, _ := h.s.Settings(context.Background())
	if st.Enabled || h.c.deleted != 1 {
		t.Fatalf("enabled %v deleted %d", st.Enabled, h.c.deleted)
	}
}

type resolver map[string][]netip.Addr

func (r resolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := r[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

func TestSignInOpensBackendHosts(t *testing.T) {
	h := newHarness(t)
	h.enable(t, nil)
	ctx := context.Background()
	if st, _ := h.s.Status(ctx); slices.Contains(st.Allowlist, "googleapis.com") {
		t.Fatalf("agy hosts open before sign-in: %v", st.Allowlist)
	}
	if _, err := h.s.Login(ctx, agentd.BackendAgy); err != nil {
		t.Fatal(err)
	}
	st, _ := h.s.Status(ctx)
	if !slices.Equal(st.SigningIn, []string{agentd.BackendAgy}) || !slices.Contains(st.Allowlist, "googleapis.com") {
		t.Fatalf("during agy sign-in: signingIn %v, allowlist %v", st.SigningIn, st.Allowlist)
	}
	if _, err := h.s.Logout(ctx, agentd.BackendAgy); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.s.Status(ctx); slices.Contains(st.Allowlist, "googleapis.com") {
		t.Fatalf("agy hosts still open after sign-out: %v", st.Allowlist)
	}
}

func TestEgress(t *testing.T) {
	h := newHarness(t)
	h.enable(t, func(s *agent.AgentSettings) { s.Egress = []string{"example.dev"} })
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upstream.Close() }()
	go func() {
		for {
			c, err := upstream.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("hello"))
			_ = c.Close()
		}
	}()
	p := &agent.EgressProxy{
		S:        h.s,
		Resolver: resolver{"api.example.dev": {netip.MustParseAddr("93.184.216.34")}, "inner.example.dev": {netip.MustParseAddr("10.1.2.3")}},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, upstream.Addr().String())
		},
		MCP: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("mcp")) }),
	}
	srv := httptest.NewServer(p)
	defer srv.Close()
	for path, want := range map[string]int{"/mcp": 200, "/api/v1/server": 407} {
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("POST %s through the proxy port: %d, want %d", path, resp.StatusCode, want)
		}
	}
	pass := agentd.ProxyPassword(h.c.secrets[len(h.c.secrets)-1])
	connect := func(target, password string) (int, string) {
		c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		auth := base64.StdEncoding.EncodeToString([]byte("agent:" + password))
		_, _ = c.Write([]byte("CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\nProxy-Authorization: Basic " + auth + "\r\n\r\n"))
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, ""
		}
		buf := make([]byte, 5)
		_, _ = br.Read(buf)
		return resp.StatusCode, string(buf)
	}
	if code, body := connect("api.example.dev:443", pass); code != 200 || body != "hello" {
		t.Fatalf("allowed: %d %q", code, body)
	}
	for _, tc := range []struct{ target, pass string }{
		{"api.example.dev:443", "wrong"}, {"evil.dev:443", pass}, {"inner.example.dev:443", pass}, {"api.example.dev:80", pass}, {"93.184.216.34:443", pass},
	} {
		if code, _ := connect(tc.target, tc.pass); code == 200 {
			t.Errorf("%s with %s passed", tc.target, tc.pass)
		}
	}
	st, err := h.s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	allowed := slices.ContainsFunc(st.Hosts, func(x agent.AgentHost) bool { return x.Host == "api.example.dev" && x.Allowed })
	denied := slices.ContainsFunc(st.Hosts, func(x agent.AgentHost) bool { return x.Host == "evil.dev" && !x.Allowed })
	if !allowed || !denied || !slices.Contains(st.Allowlist, "example.dev") {
		t.Fatalf("status hosts %+v allowlist %v", st.Hosts, st.Allowlist)
	}
}
