// Package tokens keeps the owner's MCP tokens: a secret shown once, stored
// as SHA-256, with a capability preset, and OAuth grants with their
// short-lived access tokens and rotating refresh tokens.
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
)

type Preset string

const (
	PresetAssistant Preset = "assistant"
	PresetViewer    Preset = "viewer"
)

var presets = map[Preset][]Capability{
	PresetAssistant: {CapScreen, CapInput, CapStudioRead, CapStudioWrite, CapSkillsRun, CapWallet, CapNotify},
	PresetViewer:    {CapScreen, CapStudioRead},
}

func (p Preset) Capabilities() []Capability { return slices.Clone(presets[p]) }

func (p Preset) Valid() bool { _, ok := presets[p]; return ok }

const (
	Prefix        = "mo_"
	AccessPrefix  = "moa_"
	RefreshPrefix = "mor_"
	MaxNameLen    = 64
	AccessTTL     = time.Hour
	RefreshTTL    = 30 * 24 * time.Hour
	touchEvery    = time.Minute
	kindAccess    = "access"
	kindRefresh   = "refresh"
)

var (
	ErrInvalid      = errors.New("tokens: invalid token")
	ErrNotFound     = errors.New("tokens: no such token")
	ErrUnauthorized = errors.New("tokens: unknown or revoked token")
	ErrInvalidGrant = errors.New("tokens: unknown, used or expired refresh token")
)

type Token struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Preset       Preset       `json:"preset" enum:"assistant,viewer"`
	Capabilities []Capability `json:"capabilities"`
	Hint         string       `json:"hint" doc:"the secret's first and last characters; for an OAuth grant, the client"`
	CreatedAt    time.Time    `json:"createdAt"`
	LastUsedAt   *time.Time   `json:"lastUsedAt,omitempty"`
	Kind         string       `json:"kind" enum:"static,oauth" doc:"static: a secret mo_… sent as a header; oauth: a grant a connector got through OAuth, with access tokens that expire hourly"`
	Client       string       `json:"client,omitempty" doc:"the OAuth client id of a grant"`
	Devices      []string     `json:"devices,omitempty" doc:"device ids the token may use; empty: every device"`
}

func (t Token) Can(c Capability) bool { return slices.Contains(t.Capabilities, c) }

func (t Token) CanUseDevice(id string) bool {
	return len(t.Devices) == 0 || slices.Contains(t.Devices, id)
}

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
	if !preset.Valid() {
		return Token{}, "", fmt.Errorf("%w: preset %q", ErrInvalid, preset)
	}
	secret := newSecret(Prefix)
	row := db.McpToken{
		ID: NewID(), Name: name, Preset: string(preset), Hash: hash(secret),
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

// Authenticate resolves the secret of an Authorization: Bearer header: a
// static token or an OAuth access token.
func (s *Store) Authenticate(ctx context.Context, secret string) (Token, error) {
	var row db.McpToken
	var err error
	switch {
	case strings.HasPrefix(secret, Prefix):
		row, err = s.db.GetMCPTokenByHash(ctx, hash(secret))
	case strings.HasPrefix(secret, AccessPrefix):
		row, err = s.accessGrant(ctx, secret)
	default:
		return Token{}, ErrUnauthorized
	}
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

func (s *Store) accessGrant(ctx context.Context, secret string) (db.McpToken, error) {
	t, err := s.db.GetOAuthToken(ctx, hash(secret))
	if err != nil {
		return db.McpToken{}, err
	}
	if t.Kind != kindAccess || !s.now().UTC().Before(t.ExpiresAt) {
		return db.McpToken{}, sql.ErrNoRows
	}
	return s.db.GetMCPToken(ctx, t.GrantID)
}

// NewID is the id of a new token or grant.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newSecret(prefix string) string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return prefix + base64.RawURLEncoding.EncodeToString(raw)
}

func hash(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

func view(r db.McpToken) Token {
	p := Preset(r.Preset)
	t := Token{
		ID: r.ID, Name: r.Name, Preset: p, Capabilities: p.Capabilities(), Hint: r.Hint,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Kind: "static",
	}
	if r.ClientID != nil {
		t.Kind, t.Client = "oauth", *r.ClientID
	}
	if r.Capabilities != nil {
		t.Capabilities = nil
		for c := range strings.SplitSeq(*r.Capabilities, " ") {
			if c != "" && slices.Contains(presets[p], Capability(c)) {
				t.Capabilities = append(t.Capabilities, Capability(c))
			}
		}
	}
	if r.Devices != nil && *r.Devices != "" {
		t.Devices = strings.Split(*r.Devices, " ")
	}
	return t
}
