package oauth

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

func TestReuseWhileTheGrantIsCreated(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	now := time.Now().UTC()
	if err := d.CreateOAuthClient(ctx, db.CreateOAuthClientParams{ID: "mc_1", Name: "Claude", RedirectUris: `["https://claude.ai/cb"]`, CreatedAt: now, UsedAt: now}); err != nil {
		t.Fatal(err)
	}
	h := hash("the-code")
	if err := d.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
		Hash: h, ClientID: "mc_1", Preset: "assistant", Capabilities: "screen input", ExpiresAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	toks := tokens.New(d, nil, nil)
	s := New(Options{DB: d, Tokens: toks, Logger: slog.New(slog.DiscardHandler)})

	grant := tokens.NewID()
	if n, err := d.ClaimOAuthCode(ctx, db.ClaimOAuthCodeParams{GrantID: &grant, Hash: h}); err != nil || n != 1 {
		t.Fatalf("claim: %d, %v", n, err)
	}
	code, err := d.GetOAuthCode(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	s.reused(ctx, httptest.NewRecorder(), h)
	if _, _, err := s.grant(ctx, code, grant); !errors.Is(err, errReused) {
		t.Fatalf("grant after a concurrent reuse: %v", err)
	}
	list, err := toks.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("the grant survived the reuse: %+v, %v", list, err)
	}
}
