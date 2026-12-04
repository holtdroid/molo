package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/traffic"
)

func newTrafficEnv(t *testing.T, hide ...func(context.Context, string, *contract.AgentClient) (func(contract.DevToolsRequest) bool, error)) (*env, *traffic.Service) {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	base, err := provider.StartFake(t.Context(), 2, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, tokens: tokens.New(d, nil, nil), hub: activity.New(0, nil), leases: lease.New(lease.Options{DB: d, Poll: 5 * time.Millisecond}), agent: &recorder{}}
	e.devices = devices.New(contract.NewProviderClient(base, nil), devices.Options{})
	opts := traffic.Options{DB: d, Agents: e.devices}
	if len(hide) > 0 {
		opts.Hide = hide[0]
	}
	tr, err := traffic.New(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	srv := mcp.New(mcp.Options{
		Tokens: e.tokens, Devices: e.devices, Activity: e.hub, Leases: e.leases, Poll: 10 * time.Millisecond, HTTP: &http.Client{Transport: e.agent},
		Traffic: tr,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	e.url = ts.URL
	return e, tr
}

func watchMITM(t *testing.T, e *env, id string) {
	t.Helper()
	url, err := e.devices.AgentURL(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url+"/v1/mitm/live", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer func() { _ = res.Body.Close() }()
		buf := make([]byte, 4096)
		for {
			if _, err := res.Body.Read(buf); err != nil {
				return
			}
		}
	}()
}

func TestLookTraffic(t *testing.T) {
	ctx := context.Background()
	e, tr := newTrafficEnv(t)
	d := e.device(devices.ModeAlwaysOn)

	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_look", map[string]any{"action": "traffic"}); !isErr || !strings.Contains(text, "traffic capability") {
		t.Fatalf("viewer traffic: %s", text)
	}
	if text, _, _ := call(t, viewer, "molo_help", nil); strings.Contains(text, "traffic.get") {
		t.Fatalf("viewer catalog offers traffic: %s", text)
	}

	cs := e.connect(e.token(tokens.PresetAssistant))
	if text, _, _ := call(t, cs, "molo_help", nil); !strings.Contains(text, "traffic.get") {
		t.Fatalf("assistant catalog lacks traffic: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "traffic"}); isErr || !strings.Contains(text, "traffic.capture") {
		t.Fatalf("help traffic: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic"}); !isErr || !strings.Contains(text, "traffic is off") {
		t.Fatalf("traffic while off: %s", text)
	}
	if _, err := tr.SetMode(ctx, d.ID, traffic.ModeOnDemand); err != nil {
		t.Fatal(err)
	}
	if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic", "keep": "cart", "task": "t_x"}); !isErr || !strings.Contains(text, "not kept") {
		t.Fatalf("keep traffic: %s", text)
	}

	var text string
	var isErr bool
	for range 100 {
		text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "traffic", "captureMinutes": 5})
		if !strings.Contains(text, `"starting"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if isErr || !strings.Contains(text, `<untrusted source="traffic">`) || !strings.Contains(text, "captureUntil") {
		t.Fatalf("first traffic look: %s", text)
	}
	st := tr.State(ctx, d.ID)
	if !st.Inspecting || len(st.Windows) != 1 || !strings.HasPrefix(st.Windows[0].By, "agent · Claude assistant") {
		t.Fatalf("state after the look %+v", st)
	}

	watchMITM(t, e, d.ID)
	text, isErr, _ = call(t, cs, "molo_look", map[string]any{
		"action": "traffic", "since": 0, "filter": map[string]any{"host": "api.example.com", "path": "/v1/cart"}, "waitMs": 8000,
	})
	if isErr {
		t.Fatalf("traffic: %s", text)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(text, "<untrusted source=\"traffic\">\n"), "\n</untrusted>")
	var got struct {
		Flows []traffic.Flow `json:"flows"`
		Last  int64          `json:"last"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Flows) == 0 || got.Last == 0 {
		t.Fatalf("flows %s: %v", text, err)
	}
	flow := got.Flows[0]
	if flow.Tunnel || !strings.HasPrefix(flow.URL, "https://api.example.com/v1/cart") || flow.Status != 200 {
		t.Fatalf("flow %+v", flow)
	}

	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "traffic.get", "id": flow.ID})
	if isErr || !strings.Contains(text, `\"sku\":\"A-100\"`) || !strings.Contains(text, "requestHeaders") {
		t.Fatalf("traffic.get: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic.get"}); !isErr || !strings.Contains(text, "needs id") {
		t.Fatalf("traffic.get without id: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic", "since": "never"}); !isErr || !strings.Contains(text, "since is") {
		t.Fatalf("bad since: %s", text)
	}

	text, isErr, _ = call(t, cs, "molo_do", map[string]any{"steps": []any{map[string]any{"key": "home"}}, "observe": "none"})
	if isErr {
		t.Fatalf("molo_do: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "traffic", "since": "task", "filter": map[string]any{"host": "api.example.com"}, "waitMs": 8000})
	if isErr || !strings.Contains(text, "api.example.com") || strings.Contains(text, flow.ID+`"`) {
		t.Fatalf("since task: %s", text)
	}
}

func TestLookTrafficGuarded(t *testing.T) {
	ctx := context.Background()
	e, tr := newTrafficEnv(t, func(context.Context, string, *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
		return nil, &appblock.TrafficClosed{App: "com.revolut.revolut", Reason: "banking"}
	})
	d1, d2 := e.device(devices.ModeAlwaysOn), e.device(devices.ModeAlwaysOn)
	for _, id := range []string{d1.ID, d2.ID} {
		if _, err := tr.SetMode(ctx, id, traffic.ModeAlways); err != nil {
			t.Fatal(err)
		}
	}
	_, secret, err := e.tokens.CreateWith(ctx, tokens.CreateInput{Name: "narrow", Preset: tokens.PresetAssistant, Devices: []string{d1.ID}})
	if err != nil {
		t.Fatal(err)
	}
	cs := e.connect(secret)
	for _, action := range []string{"traffic", "traffic.get"} {
		if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": action, "device": d2.ID, "id": "f1"}); !isErr || !strings.Contains(text, "no such device") {
			t.Fatalf("%s on another device: %s", action, text)
		}
	}
	var text string
	for range 100 {
		text, _, _ = call(t, cs, "molo_look", map[string]any{"action": "traffic", "device": d1.ID})
		if !strings.Contains(text, `"starting"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(text, `"status":"app_blocked"`) || !strings.Contains(text, "com.revolut.revolut") || strings.Contains(text, "untrusted") {
		t.Fatalf("closed traffic: %s", text)
	}
	if text, _, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic.get", "device": d1.ID, "id": "f1"}); !strings.Contains(text, `"status":"app_blocked"`) {
		t.Fatalf("closed flow: %s", text)
	}
	automation := e.connect(e.token(tokens.PresetAutomation))
	if text, isErr, _ := call(t, automation, "molo_look", map[string]any{"action": "traffic", "device": d1.ID}); !isErr || !strings.Contains(text, "traffic capability") {
		t.Fatalf("automation traffic: %s", text)
	}

	if _, err := tr.SetMode(ctx, d1.ID, traffic.ModeOnDemand); err != nil {
		t.Fatal(err)
	}
	if text, _, _ := call(t, cs, "molo_look", map[string]any{"action": "traffic", "device": d1.ID, "captureMinutes": 30}); !strings.Contains(text, `"status":"app_blocked"`) {
		t.Fatalf("closed traffic on demand: %s", text)
	}
	if st := tr.State(ctx, d1.ID); st.Inspecting || len(st.Windows) != 0 {
		t.Fatalf("closed traffic opened a capture window: %+v", st)
	}
}
