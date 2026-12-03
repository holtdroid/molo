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

func TestLogins(t *testing.T) {
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodPut, "/api/v1/logins/GM", map[string]any{"title": "GM", "password": "pa55word-gm"}), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodPost, "/api/v1/logins/GM/reveal", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)

	const password = "pa55word-gm"
	b.expect(b.do(http.MethodPut, "/api/v1/logins/GM", map[string]any{
		"title": "GastroMarket", "username": "me@example.dev", "password": password, "totp": "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
		"apps": []string{"com.example.gm"}, "sites": []string{"https://gm.example.dev/login"},
	}), http.StatusOK)
	b.expect(b.do(http.MethodPut, "/api/v1/logins/BAD", map[string]any{"title": "x", "password": "abc"}), http.StatusUnprocessableEntity)

	rec := b.do(http.MethodGet, "/api/v1/variables", nil)
	b.expect(rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), password) || !strings.Contains(rec.Body.String(), `"hasTotp":true`) || !strings.Contains(rec.Body.String(), "https://gm.example.dev") {
		t.Fatalf("list = %s", rec.Body)
	}
	rec = b.do(http.MethodPost, "/api/v1/logins/GM/reveal", nil)
	b.expect(rec, http.StatusOK)
	if l := decode[vars.Login](t, rec); l.Password != password {
		t.Fatalf("reveal = %+v", l)
	}
	rec = b.do(http.MethodGet, "/api/v1/logins/GM/totp", nil)
	b.expect(rec, http.StatusOK)
	if c := decode[TOTPCode](t, rec); len(c.Code) != 6 || !c.ValidUntil.After(h.clock()) {
		t.Fatalf("totp = %+v", c)
	}
	csv := "name,url,username,password,note\nShop,https://shop.example.dev,me,shop-pass-1,\n"
	rec = b.do(http.MethodPost, "/api/v1/logins/import", map[string]any{"csv": csv})
	b.expect(rec, http.StatusOK)
	if r := decode[vars.ImportResult](t, rec); r.Format != "chrome" || len(r.Imported) != 1 || r.Imported[0] != "SHOP" {
		t.Fatalf("import = %+v", r)
	}
	if strings.Contains(h.logs.String(), password) || strings.Contains(h.logs.String(), "shop-pass-1") {
		t.Fatal("a password reached the log")
	}

	h.setClock(h.clock().Add(6 * time.Minute))
	b.expect(b.do(http.MethodPost, "/api/v1/logins/GM/reveal", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodGet, "/api/v1/logins/GM/totp", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodPut, "/api/v1/logins/GM", map[string]any{"title": "GM"}), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/logins/import", map[string]any{"csv": csv}), http.StatusForbidden)
	b.expect(b.do(http.MethodPut, "/api/v1/variables/GM", map[string]any{"kind": "var", "value": "x"}), http.StatusForbidden)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/GM", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodGet, "/api/v1/variables", nil), http.StatusOK)

	if _, err := h.app.opts.Variables.Ask(t.Context(), vars.RequestInput{Name: "CITY", Kind: vars.KindVar, Why: "store city", By: "Claude"}); err != nil {
		t.Fatal(err)
	}
	rec = b.do(http.MethodGet, "/api/v1/variables/requests", nil)
	b.expect(rec, http.StatusOK)
	reqs := decode[[]vars.ValueRequest](t, rec)
	if len(reqs) != 1 || reqs[0].RequestedBy != "Claude" {
		t.Fatalf("requests = %s", rec.Body)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/requests/"+reqs[0].ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/variables/requests/"+reqs[0].ID, nil), http.StatusNotFound)
}
