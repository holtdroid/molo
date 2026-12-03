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
	return tokens.New(d, func() time.Time { return *now })
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		preset tokens.Preset
		caps   []tokens.Capability
		ok     bool
	}{
		{"assistant", "Claude", tokens.PresetAssistant, []tokens.Capability{tokens.CapScreen, tokens.CapInput}, true},
		{"viewer", "CI", tokens.PresetViewer, []tokens.Capability{tokens.CapScreen}, true},
		{"default preset", " Laptop ", "", []tokens.Capability{tokens.CapScreen, tokens.CapInput}, true},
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
			if tok.Name != strings.TrimSpace(tt.in) || len(tok.Capabilities) != len(tt.caps) {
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
