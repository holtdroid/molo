package mcp

import (
	"context"
	"testing"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

func TestRevokeDropsLimiters(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	toks := tokens.New(d, nil, nil)
	s := New(Options{Tokens: toks})
	a, _, _ := toks.Create(ctx, "a", tokens.PresetViewer)
	b, _, _ := toks.Create(ctx, "b", tokens.PresetViewer)
	c, _, _ := toks.Create(ctx, "c", tokens.PresetViewer)
	tests := []struct {
		name   string
		revoke func() error
		left   int
	}{
		{"one", func() error { return toks.Revoke(ctx, a.ID) }, 2},
		{"all", func() error { _, err := toks.RevokeAll(ctx); return err }, 0},
	}
	for _, id := range []string{a.ID, b.ID, c.ID} {
		s.limiter(caller{token: tokens.Token{ID: id}})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.revoke(); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			n := len(s.limits)
			s.mu.Unlock()
			if n != tt.left {
				t.Fatalf("limiters = %d, want %d", n, tt.left)
			}
		})
	}
}
