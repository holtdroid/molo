package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/vars"
)

type env struct {
	t       *testing.T
	url     string
	tokens  *tokens.Store
	devices *devices.Client
	hub     *activity.Hub
	leases  *lease.Manager
	woken   int
	agent   *recorder
	vars    *vars.Store
	sched   *scheduler.Scheduler
	notes   *notify.Store
}

type recorder struct {
	mu     sync.Mutex
	posts  []string
	bodies []string
	puts   []string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if _, path, ok := strings.Cut(req.URL.Path, "/v1/"); ok && req.Method == http.MethodPost {
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
			req.Body = io.NopCloser(bytes.NewReader(body))
		}
		r.mu.Lock()
		r.posts = append(r.posts, path)
		r.bodies = append(r.bodies, string(body))
		r.mu.Unlock()
	}
	if strings.Contains(req.URL.Path, "/v1/camera") && req.Method == http.MethodPut {
		var n int64
		if req.Body != nil {
			body, _ := io.ReadAll(req.Body)
			n = int64(len(body))
			req.Body = io.NopCloser(bytes.NewReader(body))
		}
		r.mu.Lock()
		_, path, _ := strings.Cut(req.URL.Path, "/v1/")
		r.puts = append(r.puts, fmt.Sprintf("/v1/%s %s %s %d", path, req.URL.Query().Get("file"), req.Header.Get("Content-Type"), n))
		r.mu.Unlock()
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (r *recorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.posts
	r.posts = nil
	return out
}

func newEnv(t *testing.T) *env {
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
	e := &env{t: t, tokens: tokens.New(d, nil, nil), hub: activity.New(0, nil), leases: lease.New(lease.Options{DB: d, Poll: 5 * time.Millisecond}), agent: &recorder{}}
	e.devices = devices.New(contract.NewProviderClient(base, nil), devices.Options{})
	srv := mcp.New(mcp.Options{
		ResourceMetadataURL: "https://molo.example.dev/.well-known/oauth-protected-resource",
		Tokens:              e.tokens, Devices: e.devices, Activity: e.hub, Leases: e.leases, Poll: 10 * time.Millisecond, CodeBudget: 20 * time.Second, HTTP: &http.Client{Transport: e.agent},
		OnWake: func(context.Context, devices.Device, devices.Device) { e.woken++ },
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	e.url = ts.URL
	return e
}

func (e *env) token(preset tokens.Preset) string {
	e.t.Helper()
	_, secret, err := e.tokens.Create(context.Background(), "Claude "+string(preset), preset)
	if err != nil {
		e.t.Fatal(err)
	}
	return secret
}

func (e *env) device(mode devices.Mode) devices.Device {
	e.t.Helper()
	d, err := e.devices.Create(context.Background(), devices.Spec{Name: "Pixel " + string(mode), Mode: mode})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	r.Header.Set("X-Molo-Client", "laptop")
	return http.DefaultTransport.RoundTrip(r)
}

func (e *env) connect(secret string) *sdk.ClientSession {
	e.t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint: e.url, HTTPClient: &http.Client{Transport: bearer{secret}}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (string, bool, []sdk.Content) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var text []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text = append(text, tc.Text)
		}
	}
	return strings.Join(text, "\n"), res.IsError, res.Content
}

func TestAuth(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name   string
		header string
	}{
		{"none", ""},
		{"basic", "Basic eDp5"},
		{"unknown token", "Bearer mo_unknown"},
		{"not a molo token", "Bearer hd_123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodPost, e.url, strings.NewReader(`{}`))
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized || !strings.Contains(res.Header.Get("WWW-Authenticate"), `resource_metadata="https://molo.example.dev/.well-known/oauth-protected-resource"`) {
				t.Fatalf("status %d", res.StatusCode)
			}
		})
	}
}

func TestCatalogByCapability(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		preset   tokens.Preset
		tools    []string
		catalog  []string
		absent   []string
		deniedTo string
	}{
		{tokens.PresetAssistant, []string{"molo_do", "molo_help", "molo_look"}, []string{"molo_look", "molo_do", "selectors"}, nil, ""},
		{tokens.PresetViewer, []string{"molo_help", "molo_look"}, []string{"molo_look", "look"}, []string{"molo_do", "selectors"}, "steps"},
	}
	for _, tt := range tests {
		t.Run(string(tt.preset), func(t *testing.T) {
			cs := e.connect(e.token(tt.preset))
			list, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tool := range list.Tools {
				names = append(names, tool.Name)
				if tool.Name == "molo_look" && !tool.Annotations.ReadOnlyHint {
					t.Fatal("molo_look is read-only")
				}
			}
			slices.Sort(names)
			if !slices.Equal(names, tt.tools) {
				t.Fatalf("tools = %v", names)
			}
			text, isErr, _ := call(t, cs, "molo_help", nil)
			if isErr || !strings.Contains(text, string(tt.preset)) {
				t.Fatalf("catalog: %s", text)
			}
			for _, want := range tt.catalog {
				if !strings.Contains(text, want) {
					t.Fatalf("catalog lacks %q: %s", want, text)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(text, absent) {
					t.Fatalf("catalog shows %q: %s", absent, text)
				}
			}
			if tt.deniedTo != "" {
				if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": tt.deniedTo}); !isErr || !strings.Contains(text, "capability") {
					t.Fatalf("help %s: %s", tt.deniedTo, text)
				}
			}
		})
	}
}

func TestLookAndDo(t *testing.T) {
	e := newEnv(t)
	d := e.device(devices.ModeOnDemand)
	cs := e.connect(e.token(tokens.PresetAssistant))

	text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "devices"})
	if isErr || !strings.Contains(text, d.ID) || !strings.Contains(text, `"stopped"`) {
		t.Fatalf("devices: %s", text)
	}

	text, isErr, _ = call(t, cs, "molo_do", map[string]any{
		"task": "Sign in", "note": "Signing in with the test account",
		"steps": []any{
			map[string]any{"type": "me@example.com", "into": "desc=Email address", "note": "Email"},
			map[string]any{"tap": "role=button[name~=sign]"},
			map[string]any{"wait_for": "text~=balance"},
		},
	})
	if isErr {
		t.Fatalf("do: %s", text)
	}
	var res struct {
		OK        bool   `json:"ok"`
		Completed int    `json:"completed"`
		Device    string `json:"device"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &res); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	if !res.OK || res.Completed != 3 || res.Device != d.ID || e.woken != 1 {
		t.Fatalf("result %+v woken %d: %s", res, e.woken, text)
	}
	if !strings.Contains(text, `<untrusted source="screen">`) || !strings.Contains(text, "Balance: 100.00") {
		t.Fatalf("observe: %s", text)
	}

	events := e.hub.Since(d.ID, 0)
	if len(events) != 8 || events[0].Type != activity.TypeCall || events[0].Note != "Signing in with the test account" ||
		events[0].Actor.Name != "Claude assistant · laptop" || events[len(events)-1].Status != activity.StatusOK {
		t.Fatalf("events = %+v", events)
	}
	typed := events[2]
	if typed.Step == nil || typed.Step.Kind != "type" || typed.Step.Chars != len("me@example.com") || typed.Step.At == nil {
		t.Fatalf("type event = %+v", typed)
	}
	for _, ev := range events {
		data, _ := json.Marshal(ev)
		if strings.Contains(string(data), "me@example.com") {
			t.Fatalf("typed text leaked into activity: %s", data)
		}
	}

	text, isErr, _ = call(t, cs, "molo_do", map[string]any{"device": "pixel on-demand", "steps": []any{map[string]any{"tap": "text=Missing", "timeoutMs": 50.0}}})
	if !isErr || !strings.Contains(text, `"failedStep":1`) || !strings.Contains(text, "no element matches") {
		t.Fatalf("missing element: %s", text)
	}

	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "ui", "find": "log out"})
	if isErr || !strings.Contains(text, "<untrusted") || !strings.Contains(text, "Log out") {
		t.Fatalf("ui: %s", text)
	}
	_, isErr, content := call(t, cs, "molo_look", map[string]any{"action": "screen", "maxSize": 256.0})
	if isErr || len(content) != 2 {
		t.Fatalf("screen: %+v", content)
	}
	if img, ok := content[0].(*sdk.ImageContent); !ok || img.MIMEType != "image/jpeg" || len(img.Data) == 0 {
		t.Fatalf("screen content: %+v", content[0])
	}
	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "activity", "limit": 3.0})
	if isErr || strings.Count(text, "\n") != 2 {
		t.Fatalf("activity: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "apps"})
	if isErr || !strings.Contains(text, `"apps":[`) || !strings.Contains(text, d.ID) {
		t.Fatalf("apps: %s", text)
	}
}

func TestOwnerControl(t *testing.T) {
	e := newEnv(t)
	d := e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetAssistant))
	tests := []struct {
		name   string
		action func(string) lease.DeviceLease
		status string
		isErr  bool
	}{
		{"pause", e.leases.Pause, "paused_by_owner", true},
		{"stop", e.leases.Stop, "stopped_by_owner", true},
		{"resume", e.leases.Resume, "", false},
		{"takeover", e.leases.Takeover, `"holder":{"kind":"owner","name":"owner"},"ok":false,"position":1,"retryAfterMs":60000,"status":"device_busy"`, true},
		{"release", e.leases.Release, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.action(d.ID)
			text, isErr, _ := call(t, cs, "molo_do", map[string]any{"steps": []any{map[string]any{"back": true}}, "observe": "none"})
			if isErr != tt.isErr || !strings.Contains(text, tt.status) {
				t.Fatalf("%s: %s", tt.name, text)
			}
			if _, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "state"}); isErr {
				t.Fatal("molo_look works while paused")
			}
		})
	}
}

func TestDeviceQueue(t *testing.T) {
	e := newEnv(t)
	d := e.device(devices.ModeAlwaysOn)
	first := e.connect(e.token(tokens.PresetAssistant))
	second := e.connect(e.token(tokens.PresetAssistant))
	back := []any{map[string]any{"back": true}}
	if text, isErr, _ := call(t, first, "molo_do", map[string]any{"steps": back, "observe": "none"}); isErr {
		t.Fatalf("first agent: %s", text)
	}
	text, isErr, _ := call(t, second, "molo_do", map[string]any{"steps": back, "observe": "none", "waitMs": 50.0})
	var out struct {
		Status       string
		Holder       struct{ Kind, Name string }
		Position     int
		RetryAfterMs int64
		Hint         string
	}
	_ = json.Unmarshal([]byte(text), &out)
	if !isErr || out.Status != "device_busy" || out.Holder.Kind != "mcp" || out.Position != 1 || out.RetryAfterMs <= 0 || out.RetryAfterMs > 120000 || out.Hint == "" {
		t.Fatalf("second agent: %s", text)
	}
	if text, _, _ := call(t, first, "molo_look", map[string]any{"action": "state"}); !strings.Contains(text, `"lease":{"holder":{"kind":"mcp"`) {
		t.Fatalf("state: %s", text)
	}
	if text, isErr, _ := call(t, first, "molo_do", map[string]any{"steps": back, "observe": "none"}); isErr {
		t.Fatalf("the holder's next call: %s", text)
	}

	done := make(chan string, 1)
	go func() {
		text, _, _ := call(t, first, "molo_do", map[string]any{"steps": []any{map[string]any{"wait_for": map[string]any{"ms": 2000.0}}}, "observe": "none"})
		done <- text
	}()
	deadline := time.Now().Add(5 * time.Second)
	for st := e.leases.State(d.ID); !st.Active; st = e.leases.State(d.ID) {
		if time.Now().After(deadline) {
			t.Fatal("the batch never took the device")
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.leases.Takeover(d.ID)
	if text := <-done; !strings.Contains(text, "preempted_by_owner") {
		t.Fatalf("taken over mid-batch: %s", text)
	}
}

func TestRateLimit(t *testing.T) {
	e := newEnv(t)
	e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetAssistant))
	steps := make([]any, 25)
	for i := range steps {
		steps[i] = map[string]any{"wait_for": map[string]any{"ms": 0.0}}
	}
	var last string
	for range 3 {
		last, _, _ = call(t, cs, "molo_do", map[string]any{"steps": steps, "observe": "none"})
	}
	if !strings.Contains(last, "rate_limited") || !strings.Contains(last, "retryAfterMs") {
		t.Fatalf("third batch: %s", last)
	}
}

func TestDoWakesTheScreen(t *testing.T) {
	e := newEnv(t)
	e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetAssistant))
	tests := []struct {
		name  string
		steps []any
		want  []string
	}{
		{"back", []any{map[string]any{"back": true}}, []string{"device/actions/unlock", "device/actions/back"}},
		{"home and back", []any{map[string]any{"home": true}, map[string]any{"back": true}}, []string{"device/actions/unlock", "device/actions/home", "device/actions/back"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e.agent.take()
			if text, isErr, _ := call(t, cs, "molo_do", map[string]any{"steps": tt.steps, "observe": "none"}); isErr {
				t.Fatal(text)
			}
			if got := e.agent.take(); !slices.Equal(got, tt.want) {
				t.Fatalf("agent POSTs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLookWakesTheScreen(t *testing.T) {
	e := newEnv(t)
	e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetViewer))
	tests := []struct {
		action string
		want   []string
	}{
		{"ui", []string{"device/actions/unlock"}},
		{"screen", []string{"device/actions/unlock"}},
		{"images", []string{"device/actions/unlock"}},
		{"state", nil},
		{"apps", nil},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			e.agent.take()
			if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": tt.action}); isErr {
				t.Fatal(text)
			}
			got := slices.DeleteFunc(e.agent.take(), func(p string) bool { return !strings.HasPrefix(p, "device/actions/") })
			if !slices.Equal(got, tt.want) {
				t.Fatalf("agent action POSTs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLookStateAfterWake(t *testing.T) {
	e := newEnv(t)
	e.device(devices.ModeOnDemand)
	cs := e.connect(e.token(tokens.PresetViewer))
	text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "state"})
	if isErr || !strings.Contains(text, `"power":"running"`) {
		t.Fatalf("state of a woken device: %s", text)
	}
}

func TestLookCodesAndImagesOnFake(t *testing.T) {
	e := newEnv(t)
	e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetViewer))
	tests := []struct {
		name  string
		args  map[string]any
		isErr bool
		want  []string
	}{
		{"codes", map[string]any{"action": "codes"}, false, []string{`<untrusted source="screen">`, `"codes":[]`, "DataMatrix"}},
		{"codes in an element", map[string]any{"action": "codes", "region": "id=sign_in"}, false, []string{`"codes":[]`}},
		{"codes in a rectangle", map[string]any{"action": "codes", "region": "0,0,360,400"}, false, []string{`"codes":[]`}},
		{"region that matches nothing", map[string]any{"action": "codes", "region": "text=Missing"}, true, []string{"no element matches"}},
		{"empty rectangle", map[string]any{"action": "codes", "region": "0,0,0,10"}, true, []string{"positive width"}},
		{"rectangle with extra numbers", map[string]any{"action": "codes", "region": "0,0,10,10,5"}, true, []string{"no element matches"}},
		{"rectangle out of range", map[string]any{"action": "codes", "region": "0,0,99999999,10"}, true, []string{"no element matches"}},
		{"images", map[string]any{"action": "images"}, false, []string{`"images":[]`, "Compose"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, isErr, _ := call(t, cs, "molo_look", tt.args)
			if isErr != tt.isErr {
				t.Fatalf("isError = %v: %s", isErr, text)
			}
			for _, w := range tt.want {
				if !strings.Contains(text, w) {
					t.Fatalf("lacks %q: %s", w, text)
				}
			}
		})
	}
	text, _, _ := call(t, cs, "molo_help", map[string]any{"topic": "codes"})
	if !strings.Contains(text, "ecLevel") {
		t.Fatalf("help codes: %s", text)
	}
}

func TestDeviceRestrictedGrant(t *testing.T) {
	e := newEnv(t)
	allowed, other := e.device(devices.ModeOnDemand), e.device(devices.ModeAlwaysOn)
	_, pair, err := e.tokens.CreateGrant(context.Background(), tokens.GrantInput{
		Name: "Claude", Client: "mc_1", Preset: tokens.PresetAssistant, Capabilities: tokens.PresetAssistant.Capabilities(), Devices: []string{allowed.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs := e.connect(pair.Access)
	tests := []struct {
		name   string
		tool   string
		args   map[string]any
		failed bool
		want   string
	}{
		{"devices lists the allowed one", "molo_look", map[string]any{"action": "devices"}, false, allowed.ID},
		{"the only allowed device by default", "molo_look", map[string]any{"action": "activity"}, false, ""},
		{"another device by id", "molo_look", map[string]any{"action": "activity", "device": other.ID}, true, "no such device"},
		{"another device in molo_do", "molo_do", map[string]any{"device": other.ID, "steps": []map[string]any{{"back": true}}}, true, "no such device"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, failed, _ := call(t, cs, tt.tool, tt.args)
			if failed != tt.failed || !strings.Contains(text, tt.want) || strings.Contains(text, other.Name) {
				t.Fatalf("failed=%v text=%s", failed, text)
			}
		})
	}
}
