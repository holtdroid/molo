package tokens_test

import (
	"context"
	"errors"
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
		{"assistant", "Claude", tokens.PresetAssistant, []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapStudioWrite, tokens.CapSkillsRun, tokens.CapWallet, tokens.CapNotify}, true},
		{"viewer", "CI", tokens.PresetViewer, []tokens.Capability{tokens.CapScreen, tokens.CapStudioRead}, true},
		{"default preset", " Laptop ", "", []tokens.Capability{tokens.CapScreen, tokens.CapInput, tokens.CapStudioRead, tokens.CapStudioWrite, tokens.CapSkillsRun, tokens.CapWallet, tokens.CapNotify}, true},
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
