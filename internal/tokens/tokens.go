// Package tokens keeps the owner's MCP tokens: a secret shown once, stored
// as SHA-256, with a capability preset.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
)

type Capability string

const (
	CapScreen      Capability = "screen"
	CapInput       Capability = "input"
	CapStudioRead  Capability = "studio.read"
	CapStudioWrite Capability = "studio.write"
	CapSkillsRun   Capability = "skills.run"
	CapWallet      Capability = "wallet"
	CapNotify      Capability = "notify"
	CapTraffic     Capability = "traffic"
)

type Preset string

const (
	PresetAssistant Preset = "assistant"
	PresetViewer    Preset = "viewer"
)

var presets = map[Preset][]Capability{
	PresetAssistant: {CapScreen, CapInput, CapStudioRead, CapStudioWrite, CapSkillsRun, CapWallet, CapNotify, CapTraffic},
	PresetViewer:    {CapScreen, CapStudioRead},
}

func (p Preset) Capabilities() []Capability { return slices.Clone(presets[p]) }

const (
	Prefix     = "mo_"
	MaxNameLen = 64
	touchEvery = time.Minute
)

var (
	ErrInvalid      = errors.New("tokens: invalid token")
	ErrNotFound     = errors.New("tokens: no such token")
	ErrUnauthorized = errors.New("tokens: unknown or revoked token")
)

type Token struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Preset       Preset       `json:"preset" enum:"assistant,viewer"`
	Capabilities []Capability `json:"capabilities"`
	Hint         string       `json:"hint" doc:"the secret's first and last characters"`
	CreatedAt    time.Time    `json:"createdAt"`
	LastUsedAt   *time.Time   `json:"lastUsedAt,omitempty"`
}

func (t Token) Can(c Capability) bool { return slices.Contains(t.Capabilities, c) }

type Store struct {
	db       *db.DB
	now      func() time.Time
	logger   *slog.Logger
	touch    func(context.Context, db.UseMCPTokenParams) error
	mu       sync.Mutex
	onRevoke []func(id string)
}

func New(d *db.DB, now func() time.Time, logger *slog.Logger) *Store {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Store{db: d, now: now, logger: logger, touch: d.UseMCPToken}
}

// OnRevoke calls fn with the id of every token revoked from now on.
func (s *Store) OnRevoke(fn func(id string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRevoke = append(s.onRevoke, fn)
}

func (s *Store) revoked(ids ...string) {
	s.mu.Lock()
	fns := slices.Clone(s.onRevoke)
	s.mu.Unlock()
	for _, id := range ids {
		for _, fn := range fns {
			fn(id)
		}
	}
}

// Create returns the token and its secret; only the hash is kept.
func (s *Store) Create(ctx context.Context, name string, preset Preset) (Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLen {
		return Token{}, "", fmt.Errorf("%w: a name has 1 to %d characters", ErrInvalid, MaxNameLen)
	}
	if preset == "" {
		preset = PresetAssistant
	}
	if _, ok := presets[preset]; !ok {
		return Token{}, "", fmt.Errorf("%w: preset %q", ErrInvalid, preset)
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	secret := Prefix + base64.RawURLEncoding.EncodeToString(raw)
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	row := db.McpToken{
		ID: hex.EncodeToString(idb), Name: name, Preset: string(preset), Hash: hash(secret),
		Hint: secret[:len(Prefix)+4] + "…" + secret[len(secret)-4:], CreatedAt: s.now().UTC(),
	}
	if err := s.db.CreateMCPToken(ctx, db.CreateMCPTokenParams{
		ID: row.ID, Name: row.Name, Preset: row.Preset, Hash: row.Hash, Hint: row.Hint, CreatedAt: row.CreatedAt,
	}); err != nil {
		return Token{}, "", err
	}
	return view(row), secret, nil
}

func (s *Store) List(ctx context.Context) ([]Token, error) {
	rows, err := s.db.ListMCPTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Token, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r))
	}
	return out, nil
}

func (s *Store) Revoke(ctx context.Context, id string) error {
	n, err := s.db.DeleteMCPToken(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.revoked(id)
	return nil
}

// RevokeAll revokes every token and returns how many there were.
func (s *Store) RevokeAll(ctx context.Context) (int, error) {
	ids, err := s.db.DeleteMCPTokens(ctx)
	if err != nil {
		return 0, err
	}
	s.revoked(ids...)
	return len(ids), nil
}

// Authenticate resolves the secret of an Authorization: Bearer header.
func (s *Store) Authenticate(ctx context.Context, secret string) (Token, error) {
	if !strings.HasPrefix(secret, Prefix) {
		return Token{}, ErrUnauthorized
	}
	row, err := s.db.GetMCPTokenByHash(ctx, hash(secret))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrUnauthorized
	}
	if err != nil {
		return Token{}, err
	}
	now := s.now().UTC()
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) >= touchEvery {
		if err := s.touch(ctx, db.UseMCPTokenParams{LastUsedAt: &now, ID: row.ID}); err != nil {
			s.logger.Warn("mcp token last use not saved", "token", row.ID, "err", err)
		} else {
			row.LastUsedAt = &now
		}
	}
	return view(row), nil
}

func hash(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

func view(r db.McpToken) Token {
	p := Preset(r.Preset)
	return Token{
		ID: r.ID, Name: r.Name, Preset: p, Capabilities: p.Capabilities(), Hint: r.Hint,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt,
	}
}
