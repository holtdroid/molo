package db

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestOldAssistantTokensKeepTheirCapabilities(t *testing.T) {
	ctx := context.Background()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	sub, _ := fs.Sub(migrations, "migrations")
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{"t_old", "assistant", "", nil},
		{"t_viewer", "viewer", "", nil},
		{"t_grant", "assistant", "", "mc_1"},
	} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, capabilities, client_id) VALUES (?, 'x', ?, ?, 'h', CURRENT_TIMESTAMP, ?, ?)`,
			row[0], row[1], []byte(row[0].(string)), row[2], row[3]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"t_old":    {"custom", `["screen","input","studio.read","studio.write","skills.run","wallet","notify"]`},
		"t_viewer": {"viewer", ""},
		"t_grant":  {"assistant", ""},
	}
	for id, w := range want {
		var preset, caps string
		if err := sqlDB.QueryRowContext(ctx, `SELECT preset, capabilities FROM mcp_tokens WHERE id = ?`, id).Scan(&preset, &caps); err != nil {
			t.Fatal(err)
		}
		if preset != w[0] || caps != w[1] {
			t.Fatalf("%s: preset %q, capabilities %q; want %v", id, preset, caps, w)
		}
	}
}

func TestAssistantTokensDoNotGainWeb(t *testing.T) {
	ctx := context.Background()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	sub, _ := fs.Sub(migrations, "migrations")
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{"t_assistant", "assistant", "", nil},
		{"t_custom", "custom", `["screen"]`, nil},
		{"t_grant", "assistant", `["screen","input"]`, "mc_1"},
	} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, capabilities, client_id) VALUES (?, 'x', ?, ?, 'h', CURRENT_TIMESTAMP, ?, ?)`,
			row[0], row[1], []byte(row[0].(string)), row[2], row[3]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"t_assistant": {"custom", `["screen","input","studio.read","studio.write","skills.run","wallet","notify","traffic"]`},
		"t_custom":    {"custom", `["screen"]`},
		"t_grant":     {"assistant", `["screen","input"]`},
	}
	for id, w := range want {
		var preset, caps string
		if err := sqlDB.QueryRowContext(ctx, `SELECT preset, capabilities FROM mcp_tokens WHERE id = ?`, id).Scan(&preset, &caps); err != nil {
			t.Fatal(err)
		}
		if preset != w[0] || caps != w[1] {
			t.Fatalf("%s: preset %q, capabilities %q; want %v", id, preset, caps, w)
		}
	}
}

func TestAssistantTokensDoNotGainAI(t *testing.T) {
	ctx := context.Background()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	sub, _ := fs.Sub(migrations, "migrations")
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{"t_assistant", "assistant", "", nil},
		{"t_custom", "custom", `["screen"]`, nil},
		{"t_grant", "assistant", `["screen","input"]`, "mc_1"},
	} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, capabilities, client_id) VALUES (?, 'x', ?, ?, 'h', CURRENT_TIMESTAMP, ?, ?)`,
			row[0], row[1], []byte(row[0].(string)), row[2], row[3]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"t_assistant": {"custom", `["screen","input","studio.read","studio.write","skills.run","wallet","notify","traffic","web"]`},
		"t_custom":    {"custom", `["screen"]`},
		"t_grant":     {"assistant", `["screen","input"]`},
	}
	for id, w := range want {
		var preset, caps string
		if err := sqlDB.QueryRowContext(ctx, `SELECT preset, capabilities FROM mcp_tokens WHERE id = ?`, id).Scan(&preset, &caps); err != nil {
			t.Fatal(err)
		}
		if preset != w[0] || caps != w[1] {
			t.Fatalf("%s: preset %q, capabilities %q; want %v", id, preset, caps, w)
		}
	}
}
