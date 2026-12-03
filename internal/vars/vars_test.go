package vars

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

var (
	keyA = []byte(strings.Repeat("a", 32))
	keyB = []byte(strings.Repeat("b", 32))
)

func memDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.OpenMemory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func newStore(t *testing.T, d *db.DB, key []byte) *Store {
	t.Helper()
	s, err := New(t.Context(), d, key, func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPutValidation(t *testing.T) {
	s := newStore(t, memDB(t), keyA)
	tests := []struct {
		name string
		in   Input
		ok   bool
	}{
		{"var", Input{Name: "CITY", Kind: KindVar, Value: "Riga"}, true},
		{"empty var", Input{Name: "EMPTY", Kind: KindVar}, true},
		{"script scope", Input{Script: "gm-login", Name: "GM_PHONE", Kind: KindSecret, Value: "+37120000000"}, true},
		{"lowercase name", Input{Name: "city", Kind: KindVar}, false},
		{"leading digit", Input{Name: "1CITY", Kind: KindVar}, false},
		{"leading underscore", Input{Name: "_CITY", Kind: KindVar}, false},
		{"too long", Input{Name: "A" + strings.Repeat("B", 64), Kind: KindVar}, false},
		{"longest", Input{Name: "A" + strings.Repeat("B", 63), Kind: KindVar}, true},
		{"bad slug", Input{Script: "GM Login", Name: "X", Kind: KindVar}, false},
		{"bad kind", Input{Name: "X", Kind: "env"}, false},
		{"short secret", Input{Name: "PIN", Kind: KindSecret, Value: "123"}, false},
		{"huge value", Input{Name: "BIG", Kind: KindVar, Value: strings.Repeat("x", MaxValue+1)}, false},
	}
	for _, tt := range tests {
		_, err := s.Put(t.Context(), tt.in)
		if tt.ok != (err == nil) || (err != nil && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func TestRoundTripAndResolve(t *testing.T) {
	d := memDB(t)
	s := newStore(t, d, keyA)
	ctx := t.Context()
	put := func(in Input) {
		t.Helper()
		if _, err := s.Put(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	put(Input{Name: "CITY", Kind: KindVar, Value: "Riga"})
	put(Input{Name: "TOKEN", Kind: KindSecret, Value: "server-token"})
	put(Input{Script: "gm-login", Name: "TOKEN", Kind: KindSecret, Value: "script-token"})

	rows, err := d.ListVariables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if bytes.Contains(r.Ciphertext, []byte("token")) || bytes.Contains(r.Ciphertext, []byte("Riga")) {
			t.Fatalf("plain text at rest: %s", r.Name)
		}
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	for _, v := range list {
		if v.Kind == KindSecret && v.Value != "" {
			t.Fatalf("secret value listed: %+v", v)
		}
		if v.Name == "CITY" && v.Value != "Riga" {
			t.Fatalf("var = %+v", v)
		}
	}

	tests := []struct {
		script, name, want, from string
	}{
		{"", "TOKEN", "server-token", ""},
		{"gm-login", "TOKEN", "script-token", "gm-login"},
		{"other", "TOKEN", "server-token", ""},
		{"gm-login", "CITY", "Riga", ""},
	}
	for _, tt := range tests {
		v, err := s.Get(ctx, tt.script, tt.name)
		if err != nil || v.Value != tt.want || v.Script != tt.from {
			t.Errorf("Get(%q, %q) = %+v, %v", tt.script, tt.name, v, err)
		}
	}
	if _, err := s.Get(ctx, "", "NOPE"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.Delete(ctx, "gm-login", "TOKEN"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "gm-login", "TOKEN"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if v, _ := s.Get(ctx, "gm-login", "TOKEN"); v.Value != "server-token" {
		t.Fatalf("after delete = %+v", v)
	}
	if got := s.Mask("x script-token server-token"); got != "x script-token ***" {
		t.Fatalf("mask after delete = %q", got)
	}
}

func TestWrongKey(t *testing.T) {
	d := memDB(t)
	ctx := t.Context()
	a := newStore(t, d, keyA)
	if _, err := a.Put(ctx, Input{Name: "TOKEN", Kind: KindSecret, Value: "hunter22"}); err != nil {
		t.Fatal(err)
	}
	b := newStore(t, d, keyB)
	if _, err := b.Get(ctx, "", "TOKEN"); !errors.Is(err, ErrSealed) {
		t.Fatalf("wrong key: %v", err)
	}
	list, err := b.List(ctx)
	if err != nil || len(list) != 1 || !list[0].Unreadable {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if b.Mask("hunter22") != "hunter22" {
		t.Fatal("masked with a value it can't read")
	}

	n, err := Rekey(ctx, d, keyA, keyB)
	if err != nil || n != 1 {
		t.Fatalf("rekey = %d, %v", n, err)
	}
	if n, err := Rekey(ctx, d, keyA, keyB); err != nil || n != 0 {
		t.Fatalf("second rekey = %d, %v", n, err)
	}
	b = newStore(t, d, keyB)
	if v, err := b.Get(ctx, "", "TOKEN"); err != nil || v.Value != "hunter22" {
		t.Fatalf("after rekey = %+v, %v", v, err)
	}
	if b.Mask("hunter22") != Masked {
		t.Fatal("not masked after rekey")
	}
	if _, err := Rekey(ctx, d, keyA, []byte(strings.Repeat("c", 32))); !errors.Is(err, ErrSealed) {
		t.Fatalf("rekey from the wrong key: %v", err)
	}
}

func TestTamperedKindFailsToOpen(t *testing.T) {
	d := memDB(t)
	ctx := context.Background()
	s := newStore(t, d, keyA)
	if _, err := s.Put(ctx, Input{Name: "TOKEN", Kind: KindSecret, Value: "hunter22"}); err != nil {
		t.Fatal(err)
	}
	row, err := d.GetVariable(ctx, db.GetVariableParams{Scope: ScopeServer, Name: "TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	row.Kind = string(KindVar)
	if err := d.PutVariable(ctx, db.PutVariableParams(row)); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || list[0].Value != "" || !list[0].Unreadable {
		t.Fatalf("flipped kind revealed the value: %+v", list)
	}
}
