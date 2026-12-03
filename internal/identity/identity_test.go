package identity

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/moloid"
)

const (
	phraseA = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
	idA     = "molo1d3hhc30g5xfqk2xfkj8ynjqzm4hynjqk7qs6lw7knd43mesf3e2qfhyrrp"
	phraseB = "legal winner thank year wave sausage worth useful legal winner thank yellow"
	idB     = "molo14xvcj0sm4g84tt58jxrum5t2axs2clmezu0qua908jggmr4l7q5sv9f3dm"
)

type recordingHub struct{ merges [][2]string }

func (h *recordingHub) Merge(_ context.Context, from, into *moloid.Identity) error {
	h.merges = append(h.merges, [2]string{from.ID(), into.ID()})
	return nil
}

var key = bytes.Repeat([]byte{7}, 32)

func open(t *testing.T, persistent bool) *db.DB {
	t.Helper()
	var d *db.DB
	var err error
	if persistent {
		d, err = db.OpenFile(context.Background(), filepath.Join(t.TempDir(), "molo.db"))
	} else {
		d, err = db.OpenMemory(context.Background())
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestModes(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "phrase")
	if err := os.WriteFile(file, []byte(phraseB+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		persistent bool
		env        string
		off        bool
		mode       Mode
		id         string
		err        bool
	}{
		{"memory without env", false, "", false, ModeNone, "", false},
		{"sqlite generates", true, "", false, ModeStored, "", false},
		{"env literal", false, phraseA, false, ModeEnv, idA, false},
		{"env file", true, "file:" + file, false, ModeEnv, idB, false},
		{"env invalid", false, "abandon abandon", false, "", "", true},
		{"env missing file", false, "file:/nonexistent/phrase", false, "", "", true},
		{"integrations off ignores env", true, phraseA, true, ModeOff, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			s, err := New(ctx, Options{
				DB: open(t, tt.persistent), AtRestKey: key, Env: tt.env, IntegrationsOff: tt.off,
				Logger: slog.New(slog.NewTextHandler(&logs, nil)),
			})
			if (err != nil) != tt.err {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				if strings.Contains(err.Error(), "abandon") {
					t.Fatal("error leaks the phrase")
				}
				return
			}
			st := s.Status()
			if st.Mode != tt.mode || (tt.id != "" && st.ID != tt.id) || st.Locked != (tt.mode == ModeEnv) {
				t.Fatalf("status = %+v", st)
			}
			if tt.mode == ModeStored && !strings.HasPrefix(st.ID, "molo1") {
				t.Fatalf("generated id = %q", st.ID)
			}
			if tt.off && !strings.Contains(logs.String(), "molo identity ignored: integrations are off") {
				t.Fatalf("logs = %s", logs.String())
			}
			if strings.Contains(logs.String(), "abandon") || strings.Contains(logs.String(), "legal winner") {
				t.Fatal("logs leak the phrase")
			}
		})
	}
}

func TestStoredSurvivesRestartEncrypted(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "molo.db")
	d, err := db.OpenFile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(ctx, Options{DB: d, AtRestKey: key, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	phrase, err := s.Reveal()
	if err != nil {
		t.Fatal(err)
	}
	row, _ := d.GetIdentity(ctx)
	if bytes.Contains(row.PhraseEnc, []byte(strings.Fields(phrase)[0])) {
		t.Fatal("phrase stored in plain text")
	}
	_ = d.Close()

	d, _ = db.OpenFile(ctx, path)
	defer d.Close()
	again, err := New(ctx, Options{DB: d, AtRestKey: key})
	if err != nil || again.Status().ID != s.Status().ID {
		t.Fatalf("restart: %v %v", again.Status(), err)
	}
	if _, err := New(ctx, Options{DB: d, AtRestKey: bytes.Repeat([]byte{8}, 32)}); err == nil {
		t.Fatal("opened with another key")
	}
}

func TestReveal(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		opts Options
		err  error
	}{
		{"env", Options{DB: open(t, false), Env: phraseA}, ErrLocked},
		{"none", Options{DB: open(t, false)}, ErrNoIdentity},
		{"off", Options{DB: open(t, false), IntegrationsOff: true}, ErrOff},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.AtRestKey = key
			s, err := New(ctx, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Reveal(); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestUse(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		env     string
		stored  string
		persist bool
		off     bool
		phrase  string
		merge   bool
		err     error
		id      string
		merged  string
		merges  [][2]string
	}{
		{"switch", "", phraseA, true, false, phraseB, false, nil, idB, "", nil},
		{"merge current into new", "", phraseA, true, false, phraseB, true, nil, idB, idA, [][2]string{{idA, idB}}},
		{"same id", "", phraseA, true, false, phraseA, false, ErrSameID, "", "", nil},
		{"env refuses switch", phraseA, "", false, false, phraseB, false, ErrLocked, "", "", nil},
		{"env merges other into current", phraseA, "", false, false, phraseB, true, nil, idA, idB, [][2]string{{idB, idA}}},
		{"memory", "", "", false, false, phraseB, false, ErrNotStored, "", "", nil},
		{"off", "", "", true, true, phraseB, true, ErrOff, "", "", nil},
		{"bad phrase", "", phraseA, true, false, "abandon", false, moloid.ErrWordCount, "", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := open(t, tt.persist)
			hub := &recordingHub{}
			s, err := New(ctx, Options{DB: d, AtRestKey: key, Env: tt.env, IntegrationsOff: tt.off, Hub: hub})
			if err != nil {
				t.Fatal(err)
			}
			if tt.stored != "" {
				if _, err := s.Use(ctx, tt.stored, false); err != nil {
					t.Fatal(err)
				}
			}
			res, err := s.Use(ctx, tt.phrase, tt.merge)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if res.ID != tt.id || res.Merged != tt.merged || s.Status().ID != tt.id {
				t.Fatalf("res = %+v", res)
			}
			if len(hub.merges) != len(tt.merges) || (len(tt.merges) > 0 && hub.merges[0] != tt.merges[0]) {
				t.Fatalf("merges = %v", hub.merges)
			}
			if tt.persist && !tt.off {
				again, err := New(ctx, Options{DB: d, AtRestKey: key, Env: tt.env})
				if err != nil || again.Status().ID != tt.id {
					t.Fatalf("after restart: %+v %v", again.Status(), err)
				}
			}
		})
	}
}
