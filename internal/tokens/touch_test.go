package tokens

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

func TestAuthenticateSurvivesLastUseFailure(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s := New(d, func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) }, nil)
	tok, secret, err := s.Create(ctx, "Claude", PresetViewer)
	if err != nil {
		t.Fatal(err)
	}
	s.touch = func(context.Context, db.UseMCPTokenParams) error { return errors.New("database is locked") }
	got, err := s.Authenticate(ctx, secret)
	if err != nil || got.ID != tok.ID || got.LastUsedAt != nil {
		t.Fatalf("token = %+v, %v", got, err)
	}
}
