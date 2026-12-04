//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpToken struct {
	Token struct {
		ID     string `json:"id"`
		Preset string `json:"preset"`
	} `json:"token"`
	Secret string `json:"secret"`
}

type bearer struct{ secret string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.secret)
	r.Header.Set("X-Molo-Client", "e2e")
	return http.DefaultTransport.RoundTrip(r)
}

type doResult struct {
	OK         bool   `json:"ok"`
	Completed  int    `json:"completed"`
	FailedStep int    `json:"failedStep"`
	Status     string `json:"status"`
	Error      string `json:"error"`
}

type toolResult struct {
	text    string
	isError bool
	content []sdk.Content
}

func (r toolResult) do(t *testing.T) (doResult, string) {
	t.Helper()
	head, rest, _ := strings.Cut(r.text, "\n")
	var res doResult
	if err := json.Unmarshal([]byte(head), &res); err != nil {
		t.Fatalf("molo_do result: %v: %.500s", err, r.text)
	}
	return res, rest
}

func (c *client) mcpToken(ctx context.Context, preset string) mcpToken {
	c.t.Helper()
	var tok mcpToken
	c.do(ctx, http.MethodPost, "/api/v1/mcp/tokens", map[string]string{"name": "e2e " + preset, "preset": preset}, &tok)
	if tok.Token.Preset != preset || !strings.HasPrefix(tok.Secret, "mo_") {
		c.t.Fatalf("token %s: %+v", preset, tok.Token)
	}
	c.t.Cleanup(func() {
		code, raw, err := c.call(context.Background(), http.MethodDelete, "/api/v1/mcp/tokens/"+tok.Token.ID, nil)
		if err != nil || code >= 300 && code != http.StatusNotFound {
			c.t.Errorf("revoke token %s: %d %s %v", tok.Token.ID, code, raw, err)
		}
	})
	return tok
}

func (c *client) mcpSession(ctx context.Context, secret string) *sdk.ClientSession {
	c.t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "molo-e2e", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint: c.base + "/mcp", HTTPClient: &http.Client{Transport: bearer{secret}}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		c.t.Fatalf("mcp connect: %v", err)
	}
	c.t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func tool(ctx context.Context, cs *sdk.ClientSession, name string, args map[string]any) (toolResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return toolResult{}, err
	}
	var text []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text = append(text, tc.Text)
		}
	}
	return toolResult{strings.Join(text, "\n"), res.IsError, res.Content}, nil
}

func mustTool(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) toolResult {
	t.Helper()
	res, err := tool(t.Context(), cs, name, args)
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return res
}

// act runs molo_do, calling again while the device answers starting and
// once more after dismissing Android's "no internet" dialog, which the
// devices' network may bring up at any moment after boot.
func act(t *testing.T, cs *sdk.ClientSession, args map[string]any) (doResult, string, time.Duration) {
	t.Helper()
	start := time.Now()
	retried := false
	for {
		r := mustTool(t, cs, "molo_do", args)
		res, rest := r.do(t)
		if res.Status == "starting" && time.Since(start) < 3*time.Minute {
			t.Logf("molo_do: device still starting after %s", time.Since(start).Round(100*time.Millisecond))
			continue
		}
		if !res.OK && res.Status == "" && !retried && noInternetDialog(t, cs, args["device"]) {
			t.Logf("molo_do failed after %s at step %d (%s); retrying without the dialog", time.Since(start).Round(100*time.Millisecond), res.FailedStep, res.Error)
			retried = true
			continue
		}
		return res, rest, time.Since(start).Round(100 * time.Millisecond)
	}
}

func noInternetDialog(t *testing.T, cs *sdk.ClientSession, device any) bool {
	t.Helper()
	r := mustTool(t, cs, "molo_look", map[string]any{"device": device, "action": "ui"})
	if !strings.Contains(r.text, "WifiNoInternetDialog") {
		return false
	}
	d := mustTool(t, cs, "molo_do", map[string]any{"device": device, "note": "dismiss the no-internet dialog", "observe": "none", "steps": []any{
		map[string]any{"tap": "text~=ask again", "optional": true, "timeoutMs": 1000.0},
		map[string]any{"tap": "role=button[name=NO]"},
	}})
	res, _ := d.do(t)
	t.Logf("dismissed the no-internet dialog: %+v", res)
	return res.OK
}

func (c *client) activity(ctx context.Context, id string, done func([]map[string]any) bool) ([]map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/devices/"+id+"/activity", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("activity: %s", resp.Status)
	}
	var events []map[string]any
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &e); err != nil {
			return events, fmt.Errorf("activity event: %w: %.200s", err, data)
		}
		events = append(events, e)
		if done(events) {
			return events, nil
		}
	}
	return events, fmt.Errorf("activity stream ended after %d events: %w", len(events), sc.Err())
}

func toolNames(t *testing.T, cs *sdk.ClientSession) []string {
	t.Helper()
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	return names
}

const untrustedMark = `<untrusted source="screen">`

func TestMCP(t *testing.T) {
	c := newClient(t)
	ctx := t.Context()

	assistant := c.mcpSession(ctx, c.mcpToken(ctx, "assistant").Secret)
	viewer := c.mcpSession(ctx, c.mcpToken(ctx, "viewer").Secret)
	if got := toolNames(t, assistant); !slices.Equal(got, []string{"molo_do", "molo_help", "molo_look", "molo_studio"}) {
		t.Fatalf("assistant tools = %v", got)
	}
	if got := toolNames(t, viewer); !slices.Equal(got, []string{"molo_help", "molo_look", "molo_studio"}) {
		t.Fatalf("viewer tools = %v", got)
	}

	d := c.create(ctx, "on-demand")
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{"device": d.ID, "note": "molo e2e"}
		maps.Copy(out, extra)
		return out
	}

	r := mustTool(t, assistant, "molo_look", map[string]any{"action": "devices"})
	if r.isError || !strings.Contains(r.text, d.ID) || !strings.Contains(r.text, `"state":"stopped"`) {
		t.Fatalf("molo_look devices: %s", r.text)
	}

	res, observed, took := act(t, assistant, with(map[string]any{
		"task": "Search Settings",
		"steps": []any{
			map[string]any{"home": true},
			map[string]any{"launch": "com.android.settings"},
			map[string]any{"tap": "desc=Navigate up", "optional": true, "timeoutMs": 500.0},
			map[string]any{"wait_for": "Search settings", "timeoutMs": 20000.0},
			map[string]any{"tap": "Search settings"},
			map[string]any{"wait_for": "id=search_src_text"},
			map[string]any{"type": "wifi", "into": "id=search_src_text"},
			map[string]any{"wait_for": "text=Wi-Fi"},
		},
		"timeoutMs": 50000.0,
	}))
	if !res.OK || res.Completed != 8 {
		t.Fatalf("molo_do on a sleeping device: %+v\n%.2000s", res, observed)
	}
	if !strings.Contains(observed, untrustedMark) || !strings.Contains(observed, "Wi-Fi") {
		t.Fatalf("observe diff: %.2000s", observed)
	}
	t.Logf("molo_do woke the device and searched Settings in %s", took)
	if cur, _ := c.waitState(ctx, d.ID, "running"); cur.State != "running" {
		t.Fatalf("device after molo_do: %+v", cur)
	}

	start := time.Now()
	res, observed, _ = act(t, assistant, with(map[string]any{
		"steps": []any{map[string]any{"tap": "Clear query"}, map[string]any{"wait_for": "text=wifi", "gone": true}},
	}))
	if !res.OK || !strings.Contains(observed, untrustedMark) || strings.TrimSpace(strings.ReplaceAll(observed, untrustedMark, "")) == "</untrusted>" {
		t.Fatalf("clear query: %+v\n%.2000s", res, observed)
	}
	t.Logf("diff after Clear query (%s):\n%.600s", time.Since(start).Round(100*time.Millisecond), observed)

	const cyrillic = "Привет"
	res, _, _ = act(t, assistant, with(map[string]any{
		"steps": []any{map[string]any{"type": cyrillic, "into": "id=search_src_text"}}, "observe": "none",
	}))
	r = mustTool(t, assistant, "molo_look", with(map[string]any{"action": "ui", "find": "search_src_text"}))
	if !res.OK || !strings.Contains(r.text, `"`+cyrillic+`"`) {
		t.Fatalf("non-ASCII type: %+v, field: %s", res, r.text)
	}
	t.Logf("typed %q", cyrillic)

	r = mustTool(t, assistant, "molo_look", with(map[string]any{"action": "ui"}))
	if r.isError || !strings.Contains(r.text, untrustedMark) || !strings.Contains(r.text, "[e1]") || !strings.Contains(r.text, "com.android.settings") {
		t.Fatalf("molo_look ui: %.2000s", r.text)
	}

	res, _, _ = act(t, assistant, with(map[string]any{"steps": []any{map[string]any{"back": true}, map[string]any{"back": true}}, "observe": "none"}))
	if !res.OK {
		t.Fatalf("back: %+v", res)
	}

	r = mustTool(t, viewer, "molo_look", with(map[string]any{"action": "state"}))
	var st struct {
		Screen struct{ Width, Height int } `json:"screen"`
	}
	if err := json.Unmarshal([]byte(r.text), &st); r.isError || err != nil || st.Screen.Width == 0 || st.Screen.Height == 0 {
		t.Fatalf("molo_look state: %v %s", err, r.text)
	}
	r = mustTool(t, viewer, "molo_look", with(map[string]any{"action": "screen"}))
	if r.isError || len(r.content) == 0 {
		t.Fatalf("molo_look screen: %s", r.text)
	}
	img, ok := r.content[0].(*sdk.ImageContent)
	if !ok || img.MIMEType != "image/jpeg" {
		t.Fatalf("molo_look screen content: %T", r.content[0])
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil || format != "jpeg" {
		t.Fatalf("screenshot: %v %s", err, format)
	}
	if wantH := cfg.Width * st.Screen.Height / st.Screen.Width; max(cfg.Width, cfg.Height) != min(1024, max(st.Screen.Width, st.Screen.Height)) || cfg.Height < wantH-2 || cfg.Height > wantH+2 {
		t.Fatalf("screenshot %dx%d for a %dx%d screen", cfg.Width, cfg.Height, st.Screen.Width, st.Screen.Height)
	}
	t.Logf("screenshot %dx%d (%d bytes) of %dx%d", cfg.Width, cfg.Height, len(img.Data), st.Screen.Width, st.Screen.Height)

	if r, err := tool(ctx, viewer, "molo_do", with(map[string]any{"steps": []any{map[string]any{"home": true}}})); err == nil && !r.isError {
		t.Fatalf("viewer ran molo_do: %s", r.text)
	} else {
		t.Logf("viewer molo_do refused: %v %s", err, r.text)
	}

	events, err := c.activity(ctx, d.ID, func(ev []map[string]any) bool {
		return slices.ContainsFunc(ev, func(e map[string]any) bool {
			step, _ := e["step"].(map[string]any)
			return e["type"] == "step" && step["kind"] == "back" && e["status"] == "ok"
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(events)
	for _, want := range []string{`"tool":"molo_do"`, `"kind":"launch"`, `"selector":"com.android.settings"`, `"kind":"type"`, `"chars":4`, `"name":"e2e assistant · e2e"`, `"note":"molo e2e"`, `"task":"Search Settings"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("activity lacks %s: %.3000s", want, raw)
		}
	}
	if strings.Contains(string(raw), cyrillic) || strings.Contains(string(raw), `"wifi"`) {
		t.Errorf("typed text leaked into activity: %.3000s", raw)
	}
	t.Logf("activity: %d events", len(events))

	if len(c.docker) > 0 {
		testMCPWeb(t, c, assistant, viewer, d.ID)
	} else {
		t.Log("web skipped: set MOLO_E2E_DOCKER")
	}

	c.do(ctx, http.MethodPost, "/api/v1/devices/"+d.ID+"/agent-control", map[string]string{"action": "pause"}, nil)
	r = mustTool(t, assistant, "molo_do", with(map[string]any{"steps": []any{map[string]any{"home": true}}}))
	if res, _ := r.do(t); !r.isError || res.Status != "paused_by_owner" {
		t.Fatalf("paused molo_do: %s", r.text)
	}
	if r := mustTool(t, assistant, "molo_look", with(map[string]any{"action": "state"})); r.isError {
		t.Fatalf("molo_look while paused: %s", r.text)
	}
	c.do(ctx, http.MethodPost, "/api/v1/devices/"+d.ID+"/agent-control", map[string]string{"action": "resume"}, nil)
	if res, _, _ := act(t, assistant, with(map[string]any{"steps": []any{map[string]any{"home": true}}, "observe": "none"})); !res.OK {
		t.Fatalf("molo_do after resume: %+v", res)
	}
}

const webPage = `<title>Molo e2e</title><body onload="setInterval(()=>fetch('http://127.0.0.1:9/molo-e2e-tick').catch(()=>0),500)"><input id=q placeholder=Query>` +
	`<button id=go onclick="document.getElementById('out').textContent='Hello '+document.getElementById('q').value">Go</button><p id=out></p></body>`

func testMCPWeb(t *testing.T, c *client, assistant, viewer *sdk.ClientSession, device string) {
	ctx := t.Context()
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{"device": device, "note": "molo e2e web"}
		maps.Copy(out, extra)
		return out
	}
	c.android(ctx, device, "pm install-existing --user 0 org.chromium.webview_shell")
	c.android(ctx, device, "am start -a android.intent.action.VIEW -n org.chromium.webview_shell/.WebViewBrowserActivity -d 'data:text/html,"+url.PathEscape(webPage)+"'")

	var r toolResult
	for i := 0; ; i++ {
		r = mustTool(t, assistant, "molo_look", with(map[string]any{"action": "web", "op": "targets"}))
		if !r.isError && strings.Contains(r.text, "Molo e2e") {
			break
		}
		if i == 20 {
			t.Fatalf("molo_look web targets: %s", r.text)
		}
		time.Sleep(time.Second)
	}
	if !strings.Contains(r.text, `<untrusted source="web">`) || !strings.Contains(r.text, "org.chromium.webview_shell") {
		t.Fatalf("molo_look web targets: %s", r.text)
	}

	res, observed, took := act(t, assistant, with(map[string]any{
		"task": "WebView form",
		"steps": []any{
			map[string]any{"web": "fill", "sel": "css=#q", "value": "Molo"},
			map[string]any{"web": "click", "sel": "Go"},
			map[string]any{"web": "wait", "text": "Hello Molo"},
		},
	}))
	if !res.OK || res.Completed != 3 || !strings.Contains(observed, `<untrusted source="web">`) || !strings.Contains(observed, "Hello Molo") {
		t.Fatalf("molo_do web steps: %+v\n%.2000s", res, observed)
	}

	r = mustTool(t, assistant, "molo_look", with(map[string]any{"action": "web", "op": "dom"}))
	if r.isError || !strings.Contains(r.text, "[w") || !strings.Contains(r.text, "Hello Molo") {
		t.Fatalf("molo_look web dom: %.2000s", r.text)
	}
	for i := 0; ; i++ {
		r = mustTool(t, assistant, "molo_look", with(map[string]any{"action": "web", "op": "network", "find": "molo-e2e", "limit": 3.0}))
		if !r.isError && strings.Contains(r.text, "molo-e2e-tick") {
			break
		}
		if i == 20 {
			t.Fatalf("molo_look web network: %.2000s", r.text)
		}
		time.Sleep(time.Second)
	}
	network := r.text

	r = mustTool(t, assistant, "molo_do", with(map[string]any{"steps": []any{map[string]any{"web": "eval", "js": "document.title"}}, "observe": "none"}))
	if !r.isError || !strings.Contains(r.text, "web.eval") {
		t.Fatalf("eval without web.eval: %s", r.text)
	}
	if r, err := tool(ctx, viewer, "molo_look", with(map[string]any{"action": "web", "op": "targets"})); err == nil && !r.isError {
		t.Fatalf("viewer read web targets: %s", r.text)
	}
	t.Logf("web: fill, click and wait in %s; network: %.400s", took, network)

	if res, _, _ := act(t, assistant, with(map[string]any{"steps": []any{map[string]any{"back": true}, map[string]any{"home": true}}, "observe": "none"})); !res.OK {
		t.Fatalf("leave the WebView shell: %+v", res)
	}
}
