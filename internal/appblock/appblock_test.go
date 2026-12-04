package appblock_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/db"
)

func TestMatch(t *testing.T) {
	custom := appblock.Blocklist{Categories: []appblock.Category{appblock.Banking}, Blocked: []string{"com.example.shop"}, Allowed: []string{"com.example.databank"}}
	tests := []struct {
		name string
		list appblock.Blocklist
		pkg  string
		want string
	}{
		{"known bank app", appblock.Default(), "com.revolut.revolut", "banking"},
		{"bank in a segment", appblock.Default(), "ru.sberbankmobile", "banking"},
		{"bank segment upper case", appblock.Default(), "com.MyBank.app", "banking"},
		{"password manager", appblock.Default(), "com.x8bit.bitwarden", "passwords"},
		{"authenticator", appblock.Default(), "com.google.android.apps.authenticator2", "passwords"},
		{"molo bridge", appblock.Default(), "dev.molo.bridge", "molo"},
		{"ordinary app", appblock.Default(), "com.android.settings", ""},
		{"no foreground app", appblock.Default(), "", ""},
		{"owner blocked", custom, "com.example.shop", "owner"},
		{"owner allowed despite a category", custom, "com.example.databank", ""},
		{"category off", custom, "com.x8bit.bitwarden", ""},
		{"nothing on", appblock.Blocklist{}, "com.revolut.revolut", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.list.Match(tt.pkg); got != tt.want {
				t.Fatalf("Match(%q) = %q, want %q", tt.pkg, got, tt.want)
			}
		})
	}
	if !(appblock.Blocklist{}).Empty() || appblock.Default().Empty() {
		t.Fatal("Empty")
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s := appblock.New(d, func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) })
	got, err := s.Get(ctx, "dev1")
	if err != nil || !slices.Equal(got.Categories, appblock.Categories) || len(got.Blocked) != 0 {
		t.Fatalf("default = %+v, %v", got, err)
	}
	tests := []struct {
		name string
		in   appblock.Blocklist
		want appblock.Blocklist
		err  bool
	}{
		{
			"normalized",
			appblock.Blocklist{Categories: []appblock.Category{"passwords", "banking", "banking"}, Blocked: []string{" com.b.app", "com.a.app", "com.a.app"}},
			appblock.Blocklist{Categories: []appblock.Category{"banking", "passwords"}, Blocked: []string{"com.a.app", "com.b.app"}, Allowed: []string{}},
			false,
		},
		{"unknown category", appblock.Blocklist{Categories: []appblock.Category{"games"}}, appblock.Blocklist{}, true},
		{"bad package", appblock.Blocklist{Blocked: []string{"not a package"}}, appblock.Blocklist{}, true},
		{"both lists", appblock.Blocklist{Blocked: []string{"com.a.app"}, Allowed: []string{"com.a.app"}}, appblock.Blocklist{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Put(ctx, "dev1", tt.in)
			if tt.err {
				if !errors.Is(err, appblock.ErrInvalid) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || !slices.Equal(got.Categories, tt.want.Categories) || !slices.Equal(got.Blocked, tt.want.Blocked) || !slices.Equal(got.Allowed, tt.want.Allowed) {
				t.Fatalf("put = %+v, %v", got, err)
			}
			fresh, err := appblock.New(d, nil).Get(ctx, "dev1")
			if err != nil || !slices.Equal(fresh.Blocked, tt.want.Blocked) {
				t.Fatalf("stored = %+v, %v", fresh, err)
			}
		})
	}
	if why, err := s.Blocked(ctx, "dev1", "com.a.app"); why != "owner" || err != nil {
		t.Fatalf("Blocked = %q, %v", why, err)
	}
	if why, _ := s.Blocked(ctx, "dev2", "com.revolut.revolut"); why != "banking" {
		t.Fatalf("other device keeps the default: %q", why)
	}
	if err := s.Forget(ctx, "dev1"); err != nil {
		t.Fatal(err)
	}
	if why, _ := appblock.New(d, nil).Blocked(ctx, "dev1", "com.a.app"); why != "" {
		t.Fatalf("forgotten list still blocks: %q", why)
	}
}
