package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/tokens"
)

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func (h *harness) mcpStatus(secret string) int {
	h.t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initialize))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, r)
	return rec.Code
}

func TestMCPTokens(t *testing.T) {
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/mcp/tokens", nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodPost, "/api/v1/mcp/tokens", map[string]any{"name": "x"}), http.StatusUnauthorized)
	b := signedInBrowser(t, h)

	tests := []struct {
		name   string
		body   map[string]any
		status int
		preset tokens.Preset
	}{
		{"assistant by default", map[string]any{"name": "Claude"}, http.StatusCreated, tokens.PresetAssistant},
		{"viewer", map[string]any{"name": "CI", "preset": "viewer"}, http.StatusCreated, tokens.PresetViewer},
		{"blank name", map[string]any{"name": "  "}, http.StatusUnprocessableEntity, ""},
		{"unknown preset", map[string]any{"name": "x", "preset": "root"}, http.StatusUnprocessableEntity, ""},
	}
	var secrets []string
	var created []CreatedToken
	for _, tt := range tests {
		rec := b.do(http.MethodPost, "/api/v1/mcp/tokens", tt.body)
		b.expect(rec, tt.status)
		if tt.status != http.StatusCreated {
			continue
		}
		c := decode[CreatedToken](t, rec)
		if c.Token.Preset != tt.preset || !strings.HasPrefix(c.Secret, tokens.Prefix) {
			t.Fatalf("%s: %+v", tt.name, c)
		}
		secrets = append(secrets, c.Secret)
		created = append(created, c)
	}
	rec := b.do(http.MethodGet, "/api/v1/mcp/tokens", nil)
	b.expect(rec, http.StatusOK)
	if list := decode[[]tokens.Token](t, rec); len(list) != 2 || strings.Contains(rec.Body.String(), secrets[0]) {
		t.Fatalf("list = %s", rec.Body)
	}
	if strings.Contains(h.logs.String(), secrets[0]) {
		t.Fatal("a token secret reached the log")
	}

	if code := h.mcpStatus(""); code != http.StatusUnauthorized {
		t.Fatalf("mcp without a token: %d", code)
	}
	if code := h.mcpStatus(secrets[0]); code != http.StatusOK {
		t.Fatalf("mcp with a token: %d", code)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/mcp/tokens/"+created[0].Token.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/mcp/tokens/"+created[0].Token.ID, nil), http.StatusNotFound)
	if code := h.mcpStatus(secrets[0]); code != http.StatusUnauthorized {
		t.Fatalf("mcp with a revoked token: %d", code)
	}
}

func TestAgentControl(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))
	base := "/api/v1/devices/" + d.ID + "/agent-control"

	tests := []struct {
		path   string
		action string
		status int
		state  string
		holder string
	}{
		{base, "pause", http.StatusOK, "paused", ""},
		{base, "resume", http.StatusOK, "running", ""},
		{base, "takeover", http.StatusOK, "running", "owner"},
		{base, "release", http.StatusOK, "running", ""},
		{base, "stop", http.StatusOK, "stopped", ""},
		{base, "evict", http.StatusUnprocessableEntity, "", ""},
		{"/api/v1/devices/nope/agent-control", "pause", http.StatusNotFound, "", ""},
	}
	for _, tt := range tests {
		rec := b.do(http.MethodPost, tt.path, map[string]any{"action": tt.action})
		b.expect(rec, tt.status)
		if tt.state != "" {
			got := decode[AgentControl](t, rec)
			holder := ""
			if got.Lease.Holder != nil {
				holder = string(got.Lease.Holder.Kind)
			}
			if got.State != tt.state || holder != tt.holder || got.Lease.Queue == nil {
				t.Fatalf("%s: %+v", tt.action, got)
			}
		}
	}
	if got := decode[AgentControl](t, b.do(http.MethodGet, base, nil)); got.State != "stopped" {
		t.Fatalf("state = %s", got.State)
	}
	h.browser().expect(h.browser().do(http.MethodPost, base, map[string]any{"action": "resume"}), http.StatusUnauthorized)

	srv := httptest.NewServer(h.app.Handler())
	t.Cleanup(srv.Close)
	get := func(path string, signedIn bool) *http.Response {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, http.NoBody)
		if signedIn {
			for _, c := range b.cookies {
				req.AddCookie(c)
			}
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}
	if res := get("/api/v1/devices/"+d.ID+"/activity", false); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", res.StatusCode)
	}
	if res := get("/api/v1/devices/nope/activity", true); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown device: %d", res.StatusCode)
	}
	first := h.app.opts.Activity.Since(d.ID, 0)[0].ID
	res := get("/api/v1/devices/"+d.ID+"/activity?since="+strconv.FormatInt(first, 10), true)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(res.Body)
	var data []string
	for sc.Scan() && len(data) < 4 {
		if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			data = append(data, line)
		}
	}
	want := []string{"resumed", "takeover", "released_by_owner", "stopped"}
	if len(data) != len(want) {
		t.Fatalf("events after the first: %v", data)
	}
	for i, action := range want {
		if !strings.Contains(data[i], `"type":"lease"`) || !strings.Contains(data[i], `"action":"`+action+`"`) || !strings.Contains(data[i], `"kind":"owner"`) {
			t.Fatalf("event %d: %s, want %s", i, data[i], action)
		}
	}
}
