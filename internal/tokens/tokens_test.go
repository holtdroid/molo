package tokens_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

func store(t *testing.T, now *time.Time) *tokens.Store {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return tokens.New(d, func() time.Time { return *now }, nil)
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		preset tokens.Preset
		caps   []tokens.Capability
		ok     bool
	}{
		{"assistant", "Claude", tokens.PresetAssistant, []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapStudioWrite, tokens.CapSkillsRun, tokens.CapWallet, tokens.CapNotify, tokens.CapTraffic, tokens.CapWeb, tokens.CapAI, tokens.CapAgent}, true},
		{"viewer", "CI", tokens.PresetViewer, []tokens.Capability{tokens.CapScreen, tokens.CapStudioRead}, true},
		{"default preset", " Laptop ", "", []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapStudioWrite, tokens.CapSkillsRun, tokens.CapWallet, tokens.CapNotify, tokens.CapTraffic, tokens.CapWeb, tokens.CapAI, tokens.CapAgent}, true},
		{"empty name", "  ", tokens.PresetViewer, nil, false},
		{"long name", strings.Repeat("x", tokens.MaxNameLen+1), tokens.PresetViewer, nil, false},
		{"unknown preset", "x", "developer", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
			s := store(t, &now)
			tok, secret, err := s.Create(context.Background(), tt.in, tt.preset)
			if !tt.ok {
				if !errors.Is(err, tokens.ErrInvalid) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(secret, tokens.Prefix) || len(secret) < 40 || strings.Contains(tok.Hint, secret[8:len(secret)-4]) {
				t.Fatalf("secret %q hint %q", secret, tok.Hint)
			}
			if tok.Name != strings.TrimSpace(tt.in) || len(tok.Capabilities) != len(tt.caps) || tok.Kind != "static" || tok.Client != "" || len(tok.Devices) != 0 {
				t.Fatalf("token = %+v", tok)
			}
			for _, c := range tt.caps {
				if !tok.Can(c) {
					t.Fatalf("token %+v lacks %s", tok, c)
				}
			}
		})
	}
}

func TestAuthenticateAndRevoke(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s := store(t, &now)
	tok, secret, err := s.Create(ctx, "Claude", tokens.PresetViewer)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.Create(ctx, "Other", tokens.PresetAssistant)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		secret string
		ok     bool
	}{
		{"valid", secret, true},
		{"empty", "", false},
		{"no prefix", strings.TrimPrefix(secret, tokens.Prefix), false},
		{"changed", secret[:len(secret)-1] + "x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Authenticate(ctx, tt.secret)
			if tt.ok != (err == nil) {
				t.Fatalf("err = %v", err)
			}
			if !tt.ok && !errors.Is(err, tokens.ErrUnauthorized) {
				t.Fatalf("err = %v", err)
			}
			if tt.ok && (got.ID != tok.ID || got.LastUsedAt == nil || !got.LastUsedAt.Equal(now)) {
				t.Fatalf("token = %+v", got)
			}
		})
	}

	now = now.Add(30 * time.Second)
	got, _ := s.Authenticate(ctx, secret)
	if got.LastUsedAt.Equal(now) {
		t.Fatal("last use is written at most once a minute")
	}

	if err := s.Revoke(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, tok.ID); !errors.Is(err, tokens.ErrNotFound) {
		t.Fatalf("second revoke: %v", err)
	}
	if _, err := s.Authenticate(ctx, secret); !errors.Is(err, tokens.ErrUnauthorized) {
		t.Fatalf("revoked token: %v", err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != other.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestRevokeAllAndHooks(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		tokens  int
		revoke  func(*tokens.Store, []tokens.Token) error
		hooked  int
		remains int
	}{
		{"one", 2, func(s *tokens.Store, l []tokens.Token) error { return s.Revoke(ctx, l[0].ID) }, 1, 1},
		{"all", 3, func(s *tokens.Store, _ []tokens.Token) error {
			n, err := s.RevokeAll(ctx)
			if err == nil && n != 3 {
				t.Errorf("revoked %d", n)
			}
			return err
		}, 3, 0},
		{"all of none", 0, func(s *tokens.Store, _ []tokens.Token) error { _, err := s.RevokeAll(ctx); return err }, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := store(t, &now)
			var made []tokens.Token
			for i := range tt.tokens {
				tok, _, err := s.Create(ctx, "t"+strings.Repeat("x", i), tokens.PresetViewer)
				if err != nil {
					t.Fatal(err)
				}
				made = append(made, tok)
			}
			var hooked []string
			s.OnRevoke(func(id string) { hooked = append(hooked, id) })
			if err := tt.revoke(s, made); err != nil {
				t.Fatal(err)
			}
			list, err := s.List(ctx)
			if err != nil || len(list) != tt.remains || len(hooked) != tt.hooked {
				t.Fatalf("list = %d, hooked = %v, %v", len(list), hooked, err)
			}
		})
	}
}

func TestCreateWithAccess(t *testing.T) {
	never := 0
	ten := 10
	tests := []struct {
		name    string
		in      tokens.CreateInput
		preset  tokens.Preset
		caps    []tokens.Capability
		devices []string
		days    int
		ok      bool
	}{
		{"automation", tokens.CreateInput{Name: "cron", Preset: tokens.PresetAutomation}, tokens.PresetAutomation, []tokens.Capability{tokens.CapScreen, tokens.CapStudioRead, tokens.CapSkillsRun, tokens.CapNotify}, []string{}, 90, true},
		{"automation forever", tokens.CreateInput{Name: "cron", Preset: tokens.PresetAutomation, ExpiresInDays: &never}, tokens.PresetAutomation, nil, []string{}, 0, true},
		{"custom", tokens.CreateInput{Name: "c", Capabilities: []tokens.Capability{tokens.CapNotify, tokens.CapScreen, tokens.CapScreen}, Devices: []string{"b", "a", "a"}, ExpiresInDays: &ten}, tokens.PresetCustom, []tokens.Capability{tokens.CapScreen, tokens.CapNotify}, []string{"a", "b"}, 10, true},
		{"caps matching a preset", tokens.CreateInput{Name: "v", Capabilities: []tokens.Capability{tokens.CapStudioRead, tokens.CapScreen}}, tokens.PresetViewer, nil, []string{}, 0, true},
		{"unknown capability", tokens.CreateInput{Name: "x", Capabilities: []tokens.Capability{"adb"}}, "", nil, nil, 0, false},
		{"no capabilities", tokens.CreateInput{Name: "x", Capabilities: []tokens.Capability{}}, "", nil, nil, 0, false},
		{"custom without caps", tokens.CreateInput{Name: "x", Preset: tokens.PresetCustom}, "", nil, nil, 0, false},
		{"empty device", tokens.CreateInput{Name: "x", Devices: []string{" "}}, "", nil, nil, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
			s := store(t, &now)
			tok, _, err := s.CreateWith(context.Background(), tt.in)
			if !tt.ok {
				if !errors.Is(err, tokens.ErrInvalid) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tok.Preset != tt.preset || !slices.Equal(tok.Devices, tt.devices) {
				t.Fatalf("token = %+v", tok)
			}
			if tt.caps != nil && !slices.Equal(tok.Capabilities, tt.caps) {
				t.Fatalf("caps = %v", tok.Capabilities)
			}
			switch {
			case tt.days == 0 && tok.ExpiresAt != nil:
				t.Fatalf("expires %v", tok.ExpiresAt)
			case tt.days > 0 && (tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(now.AddDate(0, 0, tt.days))):
				t.Fatalf("expires %v, want %d days", tok.ExpiresAt, tt.days)
			}
			list, _ := s.List(context.Background())
			if len(list) != 1 || list[0].Preset != tok.Preset || !slices.Equal(list[0].Capabilities, tok.Capabilities) {
				t.Fatalf("stored = %+v", list)
			}
		})
	}
}

func TestSetAccessAndExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s := store(t, &now)
	tok, secret, err := s.CreateWith(ctx, tokens.CreateInput{Name: "cron", Preset: tokens.PresetAutomation})
	if err != nil {
		t.Fatal(err)
	}
	if !tok.AllowsDevice("any") {
		t.Fatal("an empty allowlist allows every device")
	}
	got, err := s.SetAccess(ctx, tok.ID, tokens.Access{Capabilities: []tokens.Capability{tokens.CapScreen}, Devices: []string{"d1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Preset != tokens.PresetCustom || got.Can(tokens.CapSkillsRun) || !got.AllowsDevice("d1") || got.AllowsDevice("d2") {
		t.Fatalf("token = %+v", got)
	}
	auth, err := s.Authenticate(ctx, secret)
	if err != nil || !slices.Equal(auth.Capabilities, []tokens.Capability{tokens.CapScreen}) || !slices.Equal(auth.Devices, []string{"d1"}) {
		t.Fatalf("auth = %+v, %v", auth, err)
	}
	if got, _ := s.SetAccess(ctx, tok.ID, tokens.Access{Capabilities: tokens.PresetAssistant.Capabilities()}); got.Preset != tokens.PresetAssistant || len(got.Devices) != 0 {
		t.Fatalf("back to a preset: %+v", got)
	}
	if _, err := s.SetAccess(ctx, "nope", tokens.Access{Capabilities: []tokens.Capability{tokens.CapScreen}}); !errors.Is(err, tokens.ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}
	if _, err := s.SetAccess(ctx, tok.ID, tokens.Access{}); !errors.Is(err, tokens.ErrInvalid) {
		t.Fatalf("no caps: %v", err)
	}
	now = now.AddDate(0, 0, 90)
	if _, err := s.Authenticate(ctx, secret); !errors.Is(err, tokens.ErrUnauthorized) {
		t.Fatalf("expired token: %v", err)
	}
}
