package traffic_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/traffic"
)

type agent struct {
	mu        sync.Mutex
	available bool
	inspect   bool
	sets      []bool
	flows     []contract.DevToolsRequest
}

func (a *agent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	state := func() contract.MITMState {
		return contract.MITMState{Available: a.available, InspectHTTPS: a.inspect, CAInstalled: a.inspect, Flows: len(a.flows)}
	}
	switch {
	case r.URL.Path == "/v1/mitm" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(state())
	case r.URL.Path == "/v1/mitm" && r.Method == http.MethodPut:
		var in contract.SetMITM
		_ = json.NewDecoder(r.Body).Decode(&in)
		a.inspect = in.InspectHTTPS
		a.sets = append(a.sets, in.InspectHTTPS)
		_ = json.NewEncoder(w).Encode(state())
	case r.URL.Path == "/v1/mitm/flows":
		out := contract.MITMFlows{Flows: []contract.DevToolsRequest{}}
		host := r.URL.Query().Get("host")
		for _, f := range a.flows {
			out.Last = max(out.Last, f.Seq)
			if host == "" || strings.Contains(f.URL, host) {
				g := f
				g.Body = ""
				out.Flows = append(out.Flows, g)
			}
		}
		if r.URL.Query().Get("limit") == "1" && len(out.Flows) > 1 {
			out.Flows = out.Flows[len(out.Flows)-1:]
		}
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(r.URL.Path, "/v1/mitm/flows/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/mitm/flows/")
		for _, f := range a.flows {
			if f.ID == id {
				_ = json.NewEncoder(w).Encode(f)
				return
			}
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status":404,"detail":"no flow"}`))
	default:
		http.NotFound(w, r)
	}
}

func (a *agent) setsNow() []bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]bool{}, a.sets...)
}

type fleet struct {
	url     string
	running bool
	started time.Time
}

func (f *fleet) List(context.Context) ([]devices.Device, error) {
	d := devices.Device{ID: "d1", State: devices.StateStopped}
	if f.running {
		d.State, d.StartedAt = devices.StateRunning, &f.started
	}
	return []devices.Device{d}, nil
}

func (f *fleet) AgentURL(context.Context, string) (string, error) {
	if !f.running {
		return "", devices.ErrNotRunning
	}
	return f.url, nil
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func setup(t *testing.T) (*traffic.Service, *agent, *fleet, *clock, *db.DB) {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	a := &agent{available: true, flows: []contract.DevToolsRequest{
		{ID: "f1", Seq: 1, Method: "GET", URL: "https://api.example.com/v1/cart", Status: 200, MimeType: "application/json", Body: `{ "items": [1, 2] }`, Start: 10, End: 50, WallEnd: 1_800_000_000_000},
		{ID: "f2", Seq: 2, Method: "GET", URL: "http://captive.example.org/generate_204", Status: 204},
	}}
	ts := httptest.NewServer(a)
	t.Cleanup(ts.Close)
	f := &fleet{url: ts.URL, running: true, started: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}
	c := &clock{now: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	s, err := traffic.New(ctx, traffic.Options{DB: d, Agents: f, Now: c.Now})
	if err != nil {
		t.Fatal(err)
	}
	return s, a, f, c, d
}

func TestModes(t *testing.T) {
	ctx := context.Background()
	s, a, _, c, d := setup(t)
	if s.Mode("d1") != traffic.ModeOff {
		t.Fatal("default mode is not off")
	}
	if _, err := s.Flows(ctx, "d1", contract.MITMQuery{}); !errors.Is(err, traffic.ErrOff) {
		t.Fatalf("flows while off: %v", err)
	}
	if _, err := s.Open(ctx, "d1", "agent", 0); !errors.Is(err, traffic.ErrOff) {
		t.Fatalf("open while off: %v", err)
	}
	if _, err := s.SetMode(ctx, "d1", "sometimes"); !errors.Is(err, traffic.ErrInvalid) {
		t.Fatalf("bad mode: %v", err)
	}

	st, err := s.SetMode(ctx, "d1", traffic.ModeAlways)
	if err != nil || !st.Running || !st.Available || !st.Inspecting {
		t.Fatalf("always: %+v, %v", st, err)
	}
	reopened, err := traffic.New(ctx, traffic.Options{DB: d, Agents: &fleet{}, Now: c.Now})
	if err != nil || reopened.Mode("d1") != traffic.ModeAlways {
		t.Fatalf("stored mode %v, %v", reopened.Mode("d1"), err)
	}

	st, _ = s.SetMode(ctx, "d1", traffic.ModeOnDemand)
	if st.Inspecting {
		t.Fatalf("on-demand without a window decrypts: %+v", st)
	}
	w, err := s.Open(ctx, "d1", "agent · Claude", 45*time.Minute)
	if err != nil || !w.Until.Equal(c.now.Add(traffic.MaxWindow)) {
		t.Fatalf("open %+v, %v", w, err)
	}
	if !s.State(ctx, "d1").Inspecting {
		t.Fatal("an open window does not decrypt")
	}
	c.now = c.now.Add(20 * time.Minute)
	again, _ := s.Open(ctx, "d1", "agent · Claude", 20*time.Minute)
	if again.ID != w.ID || !again.Until.Equal(w.Opened.Add(traffic.MaxWindow)) {
		t.Fatalf("extended window %+v, first %+v", again, w)
	}
	c.now = c.now.Add(11 * time.Minute)
	s.Sweep(ctx)
	if st := s.State(ctx, "d1"); st.Inspecting || len(st.Windows) != 0 {
		t.Fatalf("expired window still decrypts: %+v", st)
	}

	w, _ = s.Open(ctx, "d1", "owner", 0)
	if !w.Until.Equal(c.now.Add(traffic.DefaultWindow)) {
		t.Fatalf("default window %+v", w)
	}
	s.Close(ctx, "d1", w.ID)
	if s.State(ctx, "d1").Inspecting {
		t.Fatal("closed window still decrypts")
	}
	got := a.setsNow()
	want := []bool{true, false, true, false, true, false}
	if len(got) != len(want) {
		t.Fatalf("SetMITM calls %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SetMITM calls %v, want %v", got, want)
		}
	}
}

func TestSweepAppliesOncePerRun(t *testing.T) {
	ctx := context.Background()
	s, a, f, _, _ := setup(t)
	f.running = false
	if _, err := s.SetMode(ctx, "d1", traffic.ModeAlways); err != nil {
		t.Fatal(err)
	}
	f.running = true
	s.Sweep(ctx)
	a.mu.Lock()
	a.inspect = false
	a.mu.Unlock()
	s.Sweep(ctx)
	if got := a.setsNow(); len(got) != 1 || !got[0] {
		t.Fatalf("sweeps of one run set %v", got)
	}
	f.started = f.started.Add(time.Hour)
	s.Sweep(ctx)
	if got := a.setsNow(); len(got) != 2 {
		t.Fatalf("a new run was not applied: %v", got)
	}
}

func TestOpenOnSleepingDevice(t *testing.T) {
	ctx := context.Background()
	s, a, f, _, _ := setup(t)
	if _, err := s.SetMode(ctx, "d1", traffic.ModeOnDemand); err != nil {
		t.Fatal(err)
	}
	f.running = false
	w, err := s.Open(ctx, "d1", "script · login · r_1", 5*time.Minute)
	if err != nil || w.ID == "" {
		t.Fatalf("open on a sleeping device: %+v, %v", w, err)
	}
	if got := a.setsNow(); len(got) != 0 {
		t.Fatalf("a sleeping device was set %v", got)
	}
	f.running = true
	f.started = f.started.Add(time.Hour)
	s.Sweep(ctx)
	if got := a.setsNow(); len(got) != 1 || !got[0] {
		t.Fatalf("the window was not applied on wake: %v", got)
	}
}

func TestReads(t *testing.T) {
	ctx := context.Background()
	s, a, f, _, _ := setup(t)
	if _, err := s.SetMode(ctx, "d1", traffic.ModeAlways); err != nil {
		t.Fatal(err)
	}
	got, err := s.Flows(ctx, "d1", contract.MITMQuery{Host: "api.example.com"})
	if err != nil || len(got.Flows) != 1 || got.Flows[0].ID != "f1" || got.Last != 2 {
		t.Fatalf("flows %+v, %v", got, err)
	}
	if _, err := s.Flows(ctx, "d1", contract.MITMQuery{Status: "6xx"}); !errors.Is(err, traffic.ErrInvalid) {
		t.Fatalf("bad status: %v", err)
	}
	if last, err := s.Last(ctx, "d1"); err != nil || last != 2 {
		t.Fatalf("last %d, %v", last, err)
	}
	flow, err := s.Flow(ctx, "d1", "f1")
	if err != nil || flow.Body == "" {
		t.Fatalf("flow %+v, %v", flow, err)
	}
	if _, err := s.Flow(ctx, "d1", "nope"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("missing flow: %v", err)
	}

	closed := errors.New("closed")
	var shut bool
	hidden, err := traffic.New(ctx, traffic.Options{DB: mustDB(t, s), Agents: f, Hide: func(context.Context, string, *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
		if shut {
			return nil, closed
		}
		return func(r contract.DevToolsRequest) bool { return strings.Contains(r.URL, "captive") }, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hidden.SetMode(ctx, "d1", traffic.ModeAlways); err != nil {
		t.Fatal(err)
	}
	if got, _ := hidden.AgentFlows(ctx, "d1", contract.MITMQuery{}); len(got.Flows) != 1 || got.Flows[0].ID != "f1" {
		t.Fatalf("hidden flows %+v", got.Flows)
	}
	if got, _ := hidden.AgentFlows(ctx, "d1", contract.MITMQuery{Limit: 1}); len(got.Flows) != 1 || got.Flows[0].ID != "f1" {
		t.Fatalf("newest visible flow %+v", got.Flows)
	}
	if got, _ := hidden.Flows(ctx, "d1", contract.MITMQuery{}); len(got.Flows) != 2 {
		t.Fatalf("the owner sees every flow: %+v", got.Flows)
	}
	if _, err := hidden.AgentFlow(ctx, "d1", "f2"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("hidden flow: %v", err)
	}
	if _, err := hidden.Flow(ctx, "d1", "f2"); err != nil {
		t.Fatalf("owner's flow: %v", err)
	}
	shut = true
	if _, err := hidden.AgentFlows(ctx, "d1", contract.MITMQuery{}); !errors.Is(err, closed) {
		t.Fatalf("closed traffic: %v", err)
	}
	if _, err := hidden.AgentFlow(ctx, "d1", "f1"); !errors.Is(err, closed) {
		t.Fatalf("closed flow: %v", err)
	}

	a.mu.Lock()
	a.available = false
	a.mu.Unlock()
	if _, err := s.Flows(ctx, "d1", contract.MITMQuery{}); !errors.Is(err, traffic.ErrUnavailable) {
		t.Fatalf("no proxy: %v", err)
	}
	if st := s.State(ctx, "d1"); st.Available || !st.Running || st.Error != "" {
		t.Fatalf("state without a proxy %+v", st)
	}
	f.running = false
	if st := s.State(ctx, "d1"); st.Running || st.Error != "" {
		t.Fatalf("state of a sleeping device %+v", st)
	}
}

func TestAgentGuard(t *testing.T) {
	ctx := context.Background()
	_, a, f, c, _ := setup(t)
	var mu sync.Mutex
	shut := true
	s, err := traffic.New(ctx, traffic.Options{DB: mustDB(t, nil), Agents: f, Now: c.Now, Hide: func(context.Context, string, *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if shut {
			return nil, &appblock.TrafficClosed{App: "com.revolut.revolut", Reason: "banking"}
		}
		return nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	setShut := func(v bool) { mu.Lock(); shut = v; mu.Unlock() }
	if _, err := s.SetMode(ctx, "d1", traffic.ModeOnDemand); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgentOpen(ctx, "d1", "agent · Claude", 30*time.Minute); !errors.As(err, new(*appblock.TrafficClosed)) {
		t.Fatalf("agent window while closed: %v", err)
	}
	if st := s.State(ctx, "d1"); st.Inspecting || len(st.Windows) != 0 {
		t.Fatalf("closed traffic opened a window: %+v", st)
	}
	if got := a.setsNow(); len(got) != 0 {
		t.Fatalf("closed traffic turned decryption on: %v", got)
	}
	if _, err := s.AgentLast(ctx, "d1"); err == nil {
		t.Fatal("last seq while closed")
	}

	setShut(false)
	if _, err := s.AgentOpen(ctx, "d1", "agent · Claude", 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, "d1", "owner", 0); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentFlows(ctx, "d1", contract.MITMQuery{})
	if err != nil || len(got.Flows) != 0 {
		t.Fatalf("flows from before traffic opened: %+v, %v", got.Flows, err)
	}
	if _, err := s.AgentFlow(ctx, "d1", "f1"); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("a flow from before traffic opened: %v", err)
	}
	a.mu.Lock()
	a.flows = append(a.flows, contract.DevToolsRequest{ID: "f3", Seq: 3, URL: "https://api.example.com/v2"})
	a.mu.Unlock()
	if got, err := s.AgentFlows(ctx, "d1", contract.MITMQuery{}); err != nil || len(got.Flows) != 1 || got.Flows[0].ID != "f3" {
		t.Fatalf("new flows: %+v, %v", got.Flows, err)
	}

	setShut(true)
	if _, err := s.AgentFlows(ctx, "d1", contract.MITMQuery{}); err == nil {
		t.Fatal("flows while closed")
	}
	st := s.State(ctx, "d1")
	if len(st.Windows) != 1 || st.Windows[0].By != "owner" {
		t.Fatalf("closing traffic kept the agent's window or ended the owner's: %+v", st.Windows)
	}

	setShut(false)
	if got, err := s.AgentFlows(ctx, "d1", contract.MITMQuery{}); err != nil || len(got.Flows) != 0 {
		t.Fatalf("flows before reopening: %+v, %v", got.Flows, err)
	}
	a.mu.Lock()
	a.flows = []contract.DevToolsRequest{{ID: "r1", Seq: 1, URL: "https://api.example.com/v1"}}
	a.mu.Unlock()
	if got, err := s.AgentFlows(ctx, "d1", contract.MITMQuery{}); err != nil || len(got.Flows) != 1 {
		t.Fatalf("flows after the agent's ring restarted: %+v, %v", got.Flows, err)
	}
}

func mustDB(t *testing.T, _ *traffic.Service) *db.DB {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestMaskedBeforeCut(t *testing.T) {
	secret := "hunter2-very-secret"
	f := contract.DevToolsRequest{
		ID: "f1", Body: strings.Repeat("x", 30) + secret, PostData: "pin=" + secret,
		RequestHeaders: map[string]string{"Authorization": "Bearer " + secret},
	}
	mask := func(s string) string { return strings.ReplaceAll(s, secret, "***") }
	d := traffic.Details(traffic.Masked(f, mask), 40)
	for _, s := range []string{d.Body, d.RequestBody, d.RequestHeaders["Authorization"]} {
		if strings.Contains(s, "hunter2") {
			t.Fatalf("a cut left the secret's head: %q", s)
		}
	}
	if f.RequestHeaders["Authorization"] != "Bearer "+secret {
		t.Fatal("Masked changed the caller's headers")
	}
}

func TestViews(t *testing.T) {
	f := contract.DevToolsRequest{
		ID: "f1", Seq: 3, Method: "POST", URL: "https://api.example.com/v1/cart", Status: 200, MimeType: "application/json",
		PostData: `{"sku":"A"}`, Body: "{\n  \"items\": [1, 2, 3],\n  \"note\": \"" + strings.Repeat("x", 100) + "\"\n}", Start: 5, End: 47, WallEnd: 1_800_000_000_000,
	}
	s := traffic.Summary(f)
	if s.MS != 42 || s.At != "2027-01-15T08:00:00Z" || s.Seq != 3 {
		t.Fatalf("summary %+v", s)
	}
	d := traffic.Details(f, 40)
	if !d.Cut || !strings.HasPrefix(d.Body, `{"items":[1,2,3],"note":"`) || len(d.Body) > 44 || d.BodyBytes <= 40 {
		t.Fatalf("detail %+v", d)
	}
	if v, err := traffic.JSON(f); err != nil || v.(map[string]any)["items"] == nil {
		t.Fatalf("json %v, %v", v, err)
	}
	f.Body, f.BodyBase64 = "AAEC", true
	if d := traffic.Details(f, 40); d.Body != "" || d.BodySkipped != "base64" {
		t.Fatalf("base64 detail %+v", d)
	}
}

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		in      any
		seq     int64
		at      time.Time
		task    bool
		invalid bool
	}{
		{in: nil},
		{in: ""},
		{in: float64(42), seq: 42},
		{in: "17", seq: 17},
		{in: "task", task: true},
		{in: "2026-12-04T09:30:00Z", at: now.Add(-30 * time.Minute)},
		{in: "5m", at: now.Add(-5 * time.Minute)},
		{in: "-2m", at: now.Add(-2 * time.Minute)},
		{in: float64(1.5), invalid: true},
		{in: "yesterday", invalid: true},
		{in: true, invalid: true},
	}
	for _, tt := range tests {
		got, err := traffic.ParseSince(tt.in, now)
		if tt.invalid {
			if !errors.Is(err, traffic.ErrInvalid) {
				t.Errorf("%v: err %v", tt.in, err)
			}
			continue
		}
		if err != nil || got.Seq != tt.seq || !got.Time.Equal(tt.at) || got.Task != tt.task {
			t.Errorf("%v: %+v, %v", tt.in, got, err)
		}
	}
	var q contract.MITMQuery
	traffic.Since{Task: true}.Apply(&q, 9)
	if q.Since != 9 {
		t.Fatalf("task since %+v", q)
	}
}
