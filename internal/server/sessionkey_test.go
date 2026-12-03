package server

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/config"
)

func TestSessionKey(t *testing.T) {
	dir := t.TempDir()
	short := filepath.Join(dir, "short")
	good := filepath.Join(dir, "good")
	if err := os.WriteFile(short, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, []byte(strings.Repeat("a", 64)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, db, key string
		ok            bool
	}{
		{"memory without key", config.DatabaseMemory, "", true},
		{"sqlite without key", config.DatabaseSQLite, "", false},
		{"missing file", config.DatabaseSQLite, "file:" + filepath.Join(dir, "missing"), false},
		{"short key", config.DatabaseSQLite, "file:" + short, false},
		{"file", config.DatabaseSQLite, "file:" + good, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Config{Database: config.Database{Type: tt.db}, SessionKey: tt.key}
			key, err := SessionKey(t.Context(), cfg, slog.New(slog.DiscardHandler))
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), "openssl rand -hex 32") {
				t.Fatalf("no hint in %q", err)
			}
			if err == nil && len(key) < 32 {
				t.Fatalf("key of %d bytes", len(key))
			}
		})
	}
}
