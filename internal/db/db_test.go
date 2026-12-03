package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestOpen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "molo.db")
	tests := []struct {
		name       string
		open       func() (*DB, error)
		persistent bool
	}{
		{"memory", func() (*DB, error) { return OpenMemory(ctx) }, false},
		{"file", func() (*DB, error) { return OpenFile(ctx, path) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := tt.open()
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			if d.Persistent() != tt.persistent {
				t.Fatal("persistent mismatch")
			}
			if _, err := d.GetOwner(ctx); !IsNotFound(err) {
				t.Fatalf("GetOwner = %v", err)
			}
			now := time.Now().UTC().Truncate(time.Second)
			err = d.Tx(ctx, func(q *Queries) error {
				return q.CreateOwner(ctx, CreateOwnerParams{Handle: []byte{1}, CreatedAt: now})
			})
			if err != nil {
				t.Fatal(err)
			}
			o, err := d.GetOwner(ctx)
			if err != nil || o.Epoch != 1 || !o.CreatedAt.Equal(now) || o.PasswordHash != nil {
				t.Fatalf("owner = %+v, %v", o, err)
			}
			if err := d.PutSetting(ctx, PutSettingParams{Key: "k", Value: "a"}); err != nil {
				t.Fatal(err)
			}
			if err := d.PutSetting(ctx, PutSettingParams{Key: "k", Value: "b"}); err != nil {
				t.Fatal(err)
			}
			if v, err := d.GetSetting(ctx, "k"); err != nil || v != "b" {
				t.Fatalf("setting = %q, %v", v, err)
			}
		})
	}
	again, err := OpenFile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if _, err := again.GetOwner(ctx); err != nil {
		t.Fatalf("file database lost its owner: %v", err)
	}
}
