package server

import (
	"net/http"
	"slices"
	"testing"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/tokens"
)

func TestTokenAccess(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))

	opts := decode[TokenOptions](t, b.do(http.MethodGet, "/api/v1/mcp/token-options", nil))
	if len(opts.Capabilities) != len(tokens.All()) || len(opts.Presets) != 3 || opts.Presets[1].Name != tokens.PresetAutomation || opts.Presets[1].ExpiresInDays != 90 {
		t.Fatalf("options = %+v", opts)
	}
	tests := []struct {
		name   string
		body   map[string]any
		status int
		preset tokens.Preset
	}{
		{"automation", map[string]any{"name": "cron", "preset": "automation"}, http.StatusCreated, tokens.PresetAutomation},
		{"custom on one device", map[string]any{"name": "eyes", "capabilities": []string{"screen"}, "devices": []string{d.ID}, "expiresInDays": 7}, http.StatusCreated, tokens.PresetCustom},
		{"unknown device", map[string]any{"name": "x", "devices": []string{"nope"}}, http.StatusUnprocessableEntity, ""},
		{"unknown capability", map[string]any{"name": "x", "capabilities": []string{"adb"}}, http.StatusUnprocessableEntity, ""},
	}
	var made []tokens.Token
	for _, tt := range tests {
		rec := b.do(http.MethodPost, "/api/v1/mcp/tokens", tt.body)
		b.expect(rec, tt.status)
		if tt.status == http.StatusCreated {
			c := decode[CreatedToken](t, rec)
			if c.Token.Preset != tt.preset || c.Token.ExpiresAt == nil {
				t.Fatalf("%s: %+v", tt.name, c.Token)
			}
			made = append(made, c.Token)
		}
	}
	path := "/api/v1/mcp/tokens/" + made[0].ID + "/access"
	rec := b.do(http.MethodPut, path, map[string]any{"capabilities": []string{"screen", "input"}, "devices": []string{d.ID}})
	b.expect(rec, http.StatusOK)
	if got := decode[tokens.Token](t, rec); got.Preset != tokens.PresetCustom || !slices.Equal(got.Devices, []string{d.ID}) || !got.Can(tokens.CapInput) {
		t.Fatalf("access = %+v", got)
	}
	b.expect(b.do(http.MethodPut, path, map[string]any{"capabilities": []string{}, "devices": []string{}}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPut, path, map[string]any{"capabilities": []string{"screen"}, "devices": []string{"nope"}}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPut, "/api/v1/mcp/tokens/nope/access", map[string]any{"capabilities": []string{"screen"}, "devices": []string{}}), http.StatusNotFound)
	h.browser().expect(h.browser().do(http.MethodPut, path, map[string]any{"capabilities": []string{"screen"}, "devices": []string{}}), http.StatusUnauthorized)
}

func TestApprovalsAndAppBlocks(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))

	if list := decode[[]approvals.Approval](t, b.do(http.MethodGet, "/api/v1/approvals", nil)); len(list) != 0 {
		t.Fatalf("approvals = %+v", list)
	}
	a := h.app.opts.Approvals.Ask(approvals.Ask{Device: d.ID, Agent: "Claude", AgentKind: "agent", Text: "Pay 4.99 €"})
	list := decode[[]approvals.Approval](t, b.do(http.MethodGet, "/api/v1/approvals", nil))
	if len(list) != 1 || list[0].ID != a.ID || list[0].Text != "Pay 4.99 €" {
		t.Fatalf("approvals = %+v", list)
	}
	h.browser().expect(h.browser().do(http.MethodPost, "/api/v1/approvals/"+a.ID, map[string]any{"approve": true}), http.StatusUnauthorized)
	rec := b.do(http.MethodPost, "/api/v1/approvals/"+a.ID, map[string]any{"approve": false})
	b.expect(rec, http.StatusOK)
	if got := decode[approvals.Approval](t, rec); got.Status != approvals.Denied {
		t.Fatalf("decided = %+v", got)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/approvals/"+a.ID, map[string]any{"approve": true}), http.StatusConflict)
	b.expect(b.do(http.MethodPost, "/api/v1/approvals/ap_nope", map[string]any{"approve": true}), http.StatusNotFound)
	events := h.app.opts.Activity.Since(d.ID, 0)
	if last := events[len(events)-1]; last.Type != "approval" || last.Action != approvals.Denied {
		t.Fatalf("last event = %+v", last)
	}

	path := "/api/v1/devices/" + d.ID + "/app-blocks"
	if got := decode[appblock.Blocklist](t, b.do(http.MethodGet, path, nil)); !slices.Equal(got.Categories, appblock.Categories) {
		t.Fatalf("default = %+v", got)
	}
	rec = b.do(http.MethodPut, path, map[string]any{"categories": []string{"passwords"}, "blocked": []string{"com.example.shop"}, "allowed": []string{}})
	b.expect(rec, http.StatusOK)
	if got := decode[appblock.Blocklist](t, b.do(http.MethodGet, path, nil)); !slices.Equal(got.Blocked, []string{"com.example.shop"}) || len(got.Categories) != 1 {
		t.Fatalf("saved = %+v", got)
	}
	b.expect(b.do(http.MethodPut, path, map[string]any{"categories": []string{"games"}, "blocked": []string{}, "allowed": []string{}}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodGet, "/api/v1/devices/nope/app-blocks", nil), http.StatusNotFound)
	h.browser().expect(h.browser().do(http.MethodGet, path, nil), http.StatusUnauthorized)
}
