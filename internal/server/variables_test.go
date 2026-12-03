package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/vars"
)

const secretValue = "gm-phone-37120000000"

func TestVariables(t *testing.T) {
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/variables", nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodPut, "/api/v1/variables/CITY", map[string]any{"kind": "var", "value": "Riga"}), http.StatusUnauthorized)
	b := signedInBrowser(t, h)

	put := func(name string, body map[string]any, status int) {
		t.Helper()
		b.expect(b.do(http.MethodPut, "/api/v1/variables/"+name, body), status)
	}
	put("CITY", map[string]any{"kind": "var", "value": "Riga"}, http.StatusOK)
	put("GM_PHONE", map[string]any{"kind": "secret", "value": secretValue}, http.StatusOK)
	put("GM_PHONE", map[string]any{"kind": "secret", "value": secretValue, "script": "gm-login"}, http.StatusOK)
	put("city", map[string]any{"kind": "var", "value": "x"}, http.StatusUnprocessableEntity)
	put("PIN", map[string]any{"kind": "secret", "value": "123"}, http.StatusUnprocessableEntity)
	put("X", map[string]any{"kind": "env", "value": "x"}, http.StatusUnprocessableEntity)
	put("X", map[string]any{"kind": "var", "value": "x", "script": "Bad Slug"}, http.StatusUnprocessableEntity)

	rec := b.do(http.MethodGet, "/api/v1/variables", nil)
	b.expect(rec, http.StatusOK)
	list := decode[[]vars.Variable](t, rec)
	if len(list) != 3 || strings.Contains(rec.Body.String(), secretValue) {
		t.Fatalf("list = %s", rec.Body)
	}
	if strings.Contains(h.logs.String(), secretValue) {
		t.Fatal("a secret reached the log")
	}

	h.setClock(h.clock().Add(6 * time.Minute))
	put("CITY", map[string]any{"kind": "var", "value": "Tallinn"}, http.StatusOK)
	put("NEW_SECRET", map[string]any{"kind": "secret", "value": "abcdefgh"}, http.StatusForbidden)
	put("CITY", map[string]any{"kind": "secret", "value": "abcdefgh"}, http.StatusForbidden)
	put("GM_PHONE", map[string]any{"kind": "var", "value": "now plain"}, http.StatusForbidden)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/GM_PHONE", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/CITY", nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/CITY", nil), http.StatusNotFound)

	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/GM_PHONE?script=gm-login", nil), http.StatusNoContent)
	put("NEW_SECRET", map[string]any{"kind": "secret", "value": "abcdefgh"}, http.StatusOK)

	e := h.app.opts.Activity.Publish(activity.Event{Device: "dev_x", Type: activity.TypeCall, Note: "typing " + secretValue, Step: &activity.Step{Selector: `text="` + secretValue + `"`}, Status: activity.StatusOK})
	if e.Note != "typing ***" || e.Step.Selector != `text="***"` {
		t.Fatalf("activity = %q %q", e.Note, e.Step.Selector)
	}

	tok := decode[CreatedToken](t, b.do(http.MethodPost, "/api/v1/mcp/tokens", map[string]any{"name": "Claude"}))
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"molo_help","arguments":{"topic":"` + secretValue + `"}}}`
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(call))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+tok.Secret)
	out := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(out, r)
	if out.Code != http.StatusOK || strings.Contains(out.Body.String(), secretValue) || !strings.Contains(out.Body.String(), "***") {
		t.Fatalf("mcp output: %d %s", out.Code, out.Body)
	}
}
