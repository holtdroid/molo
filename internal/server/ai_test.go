package server

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/vars"
)

const aiKey = "sk-ant-server-test-0042"

func TestAISettings(t *testing.T) {
	var gotKey string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		gotKey = r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":12,"output_tokens":3}}`)
	}))
	t.Cleanup(provider.Close)
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/ai", nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodGet, "/api/v1/ai/usage", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)

	rec := b.do(http.MethodGet, "/api/v1/ai", nil)
	b.expect(rec, http.StatusOK)
	if st := decode[AIState](t, rec); len(st.Settings.Providers) != 0 || st.Settings.Script.Tokens != 200_000 || st.Settings.Server.Tokens != 2_000_000 {
		t.Fatalf("defaults %+v", st)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/ai/providers/claude/test", nil), http.StatusUnprocessableEntity)

	settings := map[string]any{
		"providers": []any{map[string]any{"name": "claude", "kind": "anthropic", "baseUrl": provider.URL, "model": "claude-opus-5-5", "inputPrice": 4, "outputPrice": 20}},
		"server":    map[string]any{"tokens": 1000000, "usd": 5},
		"script":    map[string]any{"tokens": 100000, "usd": 1},
		"scripts":   []any{map[string]any{"script": "digest", "tokens": 50000, "usd": 0}},
	}
	keys := []any{map[string]any{"provider": "claude", "value": aiKey}}
	b.expect(b.do(http.MethodPut, "/api/v1/ai", map[string]any{"settings": map[string]any{"providers": []any{map[string]any{"name": "Bad", "kind": "anthropic", "model": "m"}}}}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPut, "/api/v1/ai", map[string]any{"settings": settings, "keys": []any{map[string]any{"provider": "other", "value": aiKey}}}), http.StatusUnprocessableEntity)

	h.setClock(h.clock().Add(6 * time.Minute))
	b.expect(b.do(http.MethodPut, "/api/v1/ai", map[string]any{"settings": settings, "keys": keys}), http.StatusForbidden)
	rec = b.do(http.MethodPut, "/api/v1/ai", map[string]any{"settings": settings})
	b.expect(rec, http.StatusOK)
	if st := decode[AIState](t, rec); len(st.MissingKeys) != 0 || st.Settings.Default != "claude" {
		t.Fatalf("saved without a key %+v", st)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	rec = b.do(http.MethodPut, "/api/v1/ai", map[string]any{"settings": settings, "keys": keys})
	b.expect(rec, http.StatusOK)
	st := decode[AIState](t, rec)
	if st.Settings.Providers[0].KeySecret != "AI_CLAUDE_KEY" || len(st.MissingKeys) != 0 || strings.Contains(rec.Body.String(), aiKey) {
		t.Fatalf("saved %s", rec.Body)
	}
	rec = b.do(http.MethodGet, "/api/v1/variables", nil)
	list := decode[[]vars.Variable](t, rec)
	if len(list) != 1 || list[0].Name != "AI_CLAUDE_KEY" || list[0].Kind != vars.KindSecret || strings.Contains(rec.Body.String(), aiKey) {
		t.Fatalf("variables %s", rec.Body)
	}

	rec = b.do(http.MethodPost, "/api/v1/ai/providers/claude/test", nil)
	b.expect(rec, http.StatusOK)
	if res := decode[ai.Result](t, rec); res.Text != "OK" || res.InputTokens != 12 || gotKey != aiKey {
		t.Fatalf("test %s, key sent %v", rec.Body, gotKey == aiKey)
	}
	rec = b.do(http.MethodGet, "/api/v1/ai/usage", nil)
	b.expect(rec, http.StatusOK)
	u := decode[ai.Usage](t, rec)
	if u.Month != "2026-12" || u.Server.Calls != 1 || u.Server.Tokens != 15 || u.Limit.USD != 5 || len(u.Calls) != 1 || u.Calls[0].Op != "test" {
		t.Fatalf("usage %s", rec.Body)
	}
	b.expect(b.do(http.MethodGet, "/api/v1/ai/usage?month=12-2026", nil), http.StatusUnprocessableEntity)
	if strings.Contains(h.logs.String(), aiKey) {
		t.Fatal("the key reached the log")
	}
	h.setClock(h.clock().Add(6 * time.Minute))
	stolen := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a key went to %s without a recent sign-in", r.URL)
	}))
	t.Cleanup(stolen.Close)
	withProvider := func(change map[string]any) map[string]any {
		p := map[string]any{"name": "claude", "kind": "anthropic", "baseUrl": provider.URL, "model": "claude-opus-5-5", "keySecret": "AI_CLAUDE_KEY"}
		maps.Copy(p, change)
		return map[string]any{"settings": map[string]any{"providers": []any{p}, "server": settings["server"], "script": settings["script"], "scripts": []any{}}}
	}
	for name, change := range map[string]map[string]any{
		"base URL":   {"baseUrl": stolen.URL},
		"kind":       {"kind": "openai"},
		"key secret": {"keySecret": "BANK_PIN"},
		"new name":   {"name": "evil", "baseUrl": stolen.URL},
	} {
		if rec := b.do(http.MethodPut, "/api/v1/ai", withProvider(change)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s changed without a recent sign-in: %d %s", name, rec.Code, rec.Body)
		}
	}
	b.expect(b.do(http.MethodPut, "/api/v1/ai", withProvider(map[string]any{"model": "claude-sonnet-5", "outputPrice": 10})), http.StatusOK)
	b.expect(b.do(http.MethodPut, "/api/v1/ai", withProvider(map[string]any{"name": "renamed"})), http.StatusOK)
	e := h.app.opts.Activity.Publish(activityNote("key " + aiKey))
	if strings.Contains(e.Note, aiKey) {
		t.Fatal("the key is not masked like other secrets")
	}
}

func activityNote(note string) activity.Event {
	return activity.Event{Device: "dev_x", Type: activity.TypeCall, Note: note, Status: activity.StatusOK}
}
