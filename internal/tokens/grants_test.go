package tokens_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/tokens"
)

func TestCheckGrant(t *testing.T) {
	tests := []struct {
		name   string
		preset tokens.Preset
		caps   []tokens.Capability
		ok     bool
	}{
		{"viewer", tokens.PresetViewer, []tokens.Capability{tokens.CapScreen}, true},
		{"assistant part", tokens.PresetAssistant, []tokens.Capability{tokens.CapScreen, tokens.CapInput}, true},
		{"none", tokens.PresetAssistant, nil, false},
		{"beyond the preset", tokens.PresetViewer, []tokens.Capability{tokens.CapInput}, false},
		{"unknown preset", "developer", []tokens.Capability{tokens.CapScreen}, false},
		{"custom is no grant preset", tokens.PresetCustom, []tokens.Capability{tokens.CapScreen}, false},
		{"assistant traffic", tokens.PresetAssistant, []tokens.Capability{tokens.CapTraffic}, true},
		{"automation without traffic", tokens.PresetAutomation, []tokens.Capability{tokens.CapTraffic}, false},
		{"assistant web", tokens.PresetAssistant, []tokens.Capability{tokens.CapWeb}, true},
		{"assistant without web.eval", tokens.PresetAssistant, []tokens.Capability{tokens.CapWebEval}, false},
	}
	for _, tt := range tests {
		if err := tokens.CheckGrant(tt.preset, tt.caps); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func TestGrantLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s := store(t, &now)
	var revoked []string
	s.OnRevoke(func(id string) { revoked = append(revoked, id) })

	tok, pair, err := s.CreateGrant(ctx, tokens.GrantInput{
		Name: "Claude", Client: "mc_1", Preset: tokens.PresetAssistant,
		Capabilities: []tokens.Capability{tokens.CapScreen, tokens.CapStudioRead}, Devices: []string{"d1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if tok.Kind != "oauth" || tok.Client != "mc_1" || !slices.Equal(tok.Devices, []string{"d1"}) || !tok.Can(tokens.CapScreen) || tok.Can(tokens.CapInput) {
		t.Fatalf("grant = %+v", tok)
	}
	if !tok.AllowsDevice("d1") || tok.AllowsDevice("d2") {
		t.Fatal("device restriction")
	}
	if !strings.HasPrefix(pair.Access, tokens.AccessPrefix) || !strings.HasPrefix(pair.Refresh, tokens.RefreshPrefix) || pair.ExpiresIn != tokens.AccessTTL {
		t.Fatalf("pair = %+v", pair)
	}
	if got, err := s.Authenticate(ctx, pair.Access); err != nil || got.ID != tok.ID {
		t.Fatalf("access: %v %+v", err, got)
	}
	if _, err := s.Authenticate(ctx, pair.Refresh); !errors.Is(err, tokens.ErrUnauthorized) {
		t.Fatalf("a refresh token authenticated MCP calls: %v", err)
	}
	if _, _, err := s.Refresh(ctx, pair.Refresh, "mc_other"); !errors.Is(err, tokens.ErrInvalidGrant) {
		t.Fatalf("refresh by another client: %v", err)
	}

	now = now.Add(tokens.AccessTTL)
	if _, err := s.Authenticate(ctx, pair.Access); !errors.Is(err, tokens.ErrUnauthorized) {
		t.Fatalf("expired access token: %v", err)
	}
	_, next, err := s.Refresh(ctx, pair.Refresh, "mc_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, next.Access); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Refresh(ctx, pair.Refresh, "mc_1"); !errors.Is(err, tokens.ErrInvalidGrant) {
		t.Fatalf("reused refresh token: %v", err)
	}
	if _, err := s.Authenticate(ctx, next.Access); !errors.Is(err, tokens.ErrUnauthorized) || !slices.Contains(revoked, tok.ID) {
		t.Fatalf("reuse did not revoke the grant: %v %v", err, revoked)
	}

	other, op, err := s.CreateGrant(ctx, tokens.GrantInput{Name: "GPT", Client: "mc_2", Preset: tokens.PresetViewer, Capabilities: []tokens.Capability{tokens.CapScreen}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeSecret(ctx, op.Access, "mc_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, op.Access); err != nil {
		t.Fatalf("another client revoked the grant: %v", err)
	}
	now = now.Add(time.Minute)
	if n, err := s.PruneGrants(ctx); err != nil || n != 0 {
		t.Fatalf("prune live grant: %d %v", n, err)
	}
	now = now.Add(tokens.RefreshTTL)
	if n, err := s.PruneGrants(ctx); err != nil || n != 1 || !slices.Contains(revoked, other.ID) {
		t.Fatalf("prune lapsed grant: %d %v %v", n, err, revoked)
	}
	if list, _ := s.List(ctx); len(list) != 0 {
		t.Fatalf("left %+v", list)
	}
}

func TestGrantAccess(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s := store(t, &now)
	tok, _, err := s.CreateGrant(ctx, tokens.GrantInput{
		Name: "Claude", Client: "mc_1", Preset: tokens.PresetViewer, Capabilities: tokens.PresetViewer.Capabilities(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if tok.Preset != tokens.PresetViewer || tok.ExpiresAt != nil || len(tok.Devices) != 0 {
		t.Fatalf("grant = %+v", tok)
	}
	got, err := s.SetAccess(ctx, tok.ID, tokens.Access{Capabilities: []tokens.Capability{tokens.CapScreen}, Devices: []string{"d1"}})
	if err != nil || got.Preset != tokens.PresetViewer || got.Kind != tokens.KindOAuth || !slices.Equal(got.Capabilities, []tokens.Capability{tokens.CapScreen}) || !slices.Equal(got.Devices, []string{"d1"}) {
		t.Fatalf("narrowed = %+v, %v", got, err)
	}
	if _, err := s.SetAccess(ctx, tok.ID, tokens.Access{Capabilities: []tokens.Capability{tokens.CapScreen, tokens.CapInput}}); !errors.Is(err, tokens.ErrInvalid) {
		t.Fatalf("widened beyond the preset: %v", err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || !slices.Equal(list[0].Capabilities, []tokens.Capability{tokens.CapScreen}) {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := s.SetAccess(ctx, "nope", tokens.Access{Capabilities: []tokens.Capability{tokens.CapScreen}}); !errors.Is(err, tokens.ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}
}
