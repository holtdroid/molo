// Package tokens keeps the owner's MCP tokens: a secret shown once, stored
// as SHA-256, and OAuth grants a connector got through the authorization
// flow, with short-lived access tokens and rotating refresh tokens. Both
// carry one access model: capabilities (a preset, a subset of it, or the
// owner's own set), a device allowlist and an optional expiry.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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
	CapWeb         Capability = "web"
	CapWebEval     Capability = "web.eval"
	CapAI          Capability = "ai"
	CapAgent       Capability = "agent"
)

var all = []Capability{CapScreen, CapInput, CapStudioRead, CapStudioWrite, CapSkillsRun, CapWallet, CapNotify, CapTraffic, CapWeb, CapWebEval, CapAI, CapAgent}

// All lists every capability a token can hold.
func All() []Capability { return slices.Clone(all) }

type Preset string

const (
	PresetAssistant  Preset = "assistant"
	PresetViewer     Preset = "viewer"
	PresetAutomation Preset = "automation"
	PresetCustom     Preset = "custom"
)

var presets = map[Preset][]Capability{
	PresetAssistant:  {CapScreen, CapInput, CapStudioRead, CapStudioWrite, CapSkillsRun, CapWallet, CapNotify, CapTraffic, CapWeb, CapAI, CapAgent},
	PresetViewer:     {CapScreen, CapStudioRead},
	PresetAutomation: {CapScreen, CapStudioRead, CapSkillsRun, CapNotify},
}

var presetTTL = map[Preset]int{PresetAutomation: 90}

func (p Preset) Capabilities() []Capability { return slices.Clone(presets[p]) }

// DefaultExpiry is the preset's default lifetime in days; 0 never expires.
func (p Preset) DefaultExpiry() int { return presetTTL[p] }

// Valid says whether p is a named preset; custom is not one.
func (p Preset) Valid() bool { _, ok := presets[p]; return ok }

const (
	Prefix        = "mo_"
	AccessPrefix  = "moa_"
	RefreshPrefix = "mor_"
	MaxNameLen    = 64
	MaxDevices    = 64
	MaxExpiryDays = 3650
	AccessTTL     = time.Hour
	RefreshTTL    = 30 * 24 * time.Hour
	touchEvery    = time.Minute
	kindAccess    = "access"
	kindRefresh   = "refresh"
	KindStatic    = "static"
	KindOAuth     = "oauth"
	KindBuiltin   = "builtin"
	BuiltinMaxTTL = 2 * time.Hour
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
	Preset       Preset       `json:"preset" enum:"assistant,viewer,automation,custom" doc:"custom: capabilities the owner picked that match no preset; an OAuth grant keeps the preset it was granted under"`
	Capabilities []Capability `json:"capabilities" enum:"screen,input,studio.read,studio.write,skills.run,wallet,notify,traffic,web,web.eval,ai,agent"`
	Devices      []string     `json:"devices" doc:"ids of the devices the token may use; empty is every device"`
	Hint         string       `json:"hint" doc:"the secret's first and last characters; OAuth for a grant"`
	CreatedAt    time.Time    `json:"createdAt"`
	LastUsedAt   *time.Time   `json:"lastUsedAt,omitempty"`
	ExpiresAt    *time.Time   `json:"expiresAt,omitempty" doc:"the token stops working then; empty never expires (an OAuth grant lapses 30 days after its last refresh instead)"`
	Kind         string       `json:"kind" enum:"static,oauth,builtin" doc:"static: a secret mo_… sent as a header; oauth: a grant a connector got through OAuth, with access tokens that expire hourly; builtin: the built-in agent's token for one task, gone when the task ends"`
	Client       string       `json:"client,omitempty" doc:"the OAuth client id of a grant"`
	Task         string       `json:"task,omitempty" doc:"the built-in agent's task a builtin token belongs to"`
	LeaseRun     string       `json:"leaseRun,omitempty" doc:"the script run whose device lease a builtin token shares"`
}

func (t Token) Can(c Capability) bool { return slices.Contains(t.Capabilities, c) }

// AllowsDevice says whether the token may use the device.
func (t Token) AllowsDevice(id string) bool {
	return len(t.Devices) == 0 || slices.Contains(t.Devices, id)
}

// CreateInput makes a token from a preset, or from capabilities the owner
// picked when Capabilities is set.
type CreateInput struct {
	Name         string
	Preset       Preset
	Capabilities []Capability
	Devices      []string
	// ExpiresInDays: nil takes the preset's default, 0 never expires.
	ExpiresInDays *int
}

// Access is what the owner can change on an existing token.
type Access struct {
	Capabilities []Capability
	Devices      []string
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

// Create returns a token with the preset's capabilities and its secret.
func (s *Store) Create(ctx context.Context, name string, preset Preset) (Token, string, error) {
	return s.CreateWith(ctx, CreateInput{Name: name, Preset: preset})
}

// CreateWith returns the token and its secret; only the hash is kept.
func (s *Store) CreateWith(ctx context.Context, in CreateInput) (Token, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLen {
		return Token{}, "", fmt.Errorf("%w: a name has 1 to %d characters", ErrInvalid, MaxNameLen)
	}
	preset := in.Preset
	if preset == "" {
		preset = PresetAssistant
		if in.Capabilities != nil {
			preset = PresetCustom
		}
	}
	if !preset.Valid() && preset != PresetCustom {
		return Token{}, "", fmt.Errorf("%w: preset %q", ErrInvalid, preset)
	}
	caps := in.Capabilities
	if caps == nil {
		if preset == PresetCustom {
			return Token{}, "", fmt.Errorf("%w: a custom token needs capabilities", ErrInvalid)
		}
		caps = presets[preset]
	}
	preset, stored, err := encodeCaps(caps)
	if err != nil {
		return Token{}, "", err
	}
	devs, err := encodeDevices(in.Devices)
	if err != nil {
		return Token{}, "", err
	}
	days := preset.DefaultExpiry()
	if in.Preset != "" {
		days = in.Preset.DefaultExpiry()
	}
	if in.ExpiresInDays != nil {
		days = *in.ExpiresInDays
	}
	if days < 0 || days > MaxExpiryDays {
		return Token{}, "", fmt.Errorf("%w: expiresInDays is 0 (never) to %d", ErrInvalid, MaxExpiryDays)
	}
	now := s.now().UTC()
	var expires *time.Time
	if days > 0 {
		at := now.AddDate(0, 0, days)
		expires = &at
	}
	secret := newSecret(Prefix)
	row := db.McpToken{
		ID: NewID(), Name: name, Preset: string(preset), Hash: hash(secret),
		Hint: secret[:len(Prefix)+4] + "…" + secret[len(secret)-4:], CreatedAt: now,
		Capabilities: stored, Devices: devs, ExpiresAt: expires,
	}
	if err := s.db.CreateMCPToken(ctx, db.CreateMCPTokenParams{
		ID: row.ID, Name: row.Name, Preset: row.Preset, Hash: row.Hash, Hint: row.Hint, CreatedAt: row.CreatedAt,
		Capabilities: row.Capabilities, Devices: row.Devices, ExpiresAt: row.ExpiresAt,
	}); err != nil {
		return Token{}, "", err
	}
	return view(row), secret, nil
}

// BuiltinInput is the access of the built-in agent for one task.
type BuiltinInput struct {
	Name         string
	Task         string
	Run          string
	Capabilities []Capability
	Devices      []string
	TTL          time.Duration
}

// CreateBuiltin returns a short-lived token of the built-in agent for one
// task and its secret.
func (s *Store) CreateBuiltin(ctx context.Context, in BuiltinInput) (Token, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || in.Task == "" {
		return Token{}, "", fmt.Errorf("%w: a built-in token needs a name and a task", ErrInvalid)
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		name = string([]rune(name)[:MaxNameLen-1]) + "…"
	}
	if in.TTL <= 0 || in.TTL > BuiltinMaxTTL {
		return Token{}, "", fmt.Errorf("%w: a built-in token lives up to %s", ErrInvalid, BuiltinMaxTTL)
	}
	set := []Capability{}
	for _, c := range in.Capabilities {
		if !slices.Contains(all, c) {
			return Token{}, "", fmt.Errorf("%w: capability %q", ErrInvalid, c)
		}
		if !slices.Contains(set, c) {
			set = append(set, c)
		}
	}
	if len(set) == 0 {
		return Token{}, "", fmt.Errorf("%w: a token needs at least one capability", ErrInvalid)
	}
	set = sorted(set)
	caps, _ := json.Marshal(set)
	devs, err := encodeDevices(in.Devices)
	if err != nil {
		return Token{}, "", err
	}
	now := s.now().UTC()
	expires := now.Add(in.TTL)
	secret := newSecret(Prefix)
	task := in.Task
	var run *string
	if in.Run != "" {
		run = &in.Run
	}
	row := db.McpToken{
		ID: NewID(), Name: name, Preset: string(PresetCustom), Hash: hash(secret), Hint: "built-in agent", CreatedAt: now,
		Capabilities: string(caps), Devices: devs, ExpiresAt: &expires, AgentTask: &task, LeaseRun: run,
	}
	if err := s.db.CreateBuiltinToken(ctx, db.CreateBuiltinTokenParams{
		ID: row.ID, Name: row.Name, Preset: row.Preset, Hash: row.Hash, Hint: row.Hint, CreatedAt: row.CreatedAt,
		Capabilities: row.Capabilities, Devices: row.Devices, ExpiresAt: row.ExpiresAt, AgentTask: row.AgentTask, LeaseRun: row.LeaseRun,
	}); err != nil {
		return Token{}, "", err
	}
	return view(row), secret, nil
}

// PruneBuiltin revokes the built-in agent's tokens that expired.
func (s *Store) PruneBuiltin(ctx context.Context) error {
	ids, err := s.db.DeleteExpiredBuiltinTokens(ctx, new(s.now().UTC()))
	if err != nil {
		return err
	}
	s.revoked(ids...)
	return nil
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

// SetAccess replaces the token's capabilities and device allowlist; the
// next MCP call already sees them.
// An OAuth grant keeps its preset: its capabilities stay a part of it.
func (s *Store) SetAccess(ctx context.Context, id string, a Access) (Token, error) {
	cur, err := s.db.GetMCPToken(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	if err != nil {
		return Token{}, err
	}
	var preset Preset
	var stored string
	if cur.AgentTask != nil {
		return Token{}, fmt.Errorf("%w: a built-in agent token gets its access from its task", ErrInvalid)
	}
	if cur.ClientID != nil {
		preset = Preset(cur.Preset)
		stored, err = grantCaps(preset, a.Capabilities)
	} else {
		preset, stored, err = encodeCaps(a.Capabilities)
	}
	if err != nil {
		return Token{}, err
	}
	devs, err := encodeDevices(a.Devices)
	if err != nil {
		return Token{}, err
	}
	n, err := s.db.UpdateMCPTokenAccess(ctx, db.UpdateMCPTokenAccessParams{Preset: string(preset), Capabilities: stored, Devices: devs, ID: id})
	if err != nil {
		return Token{}, err
	}
	if n == 0 {
		return Token{}, ErrNotFound
	}
	row, err := s.db.GetMCPToken(ctx, id)
	if err != nil {
		return Token{}, err
	}
	return view(row), nil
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
	if row.ExpiresAt != nil && !now.Before(*row.ExpiresAt) {
		return Token{}, ErrUnauthorized
	}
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

// encodeCaps names the preset the capabilities match, kept without a list
// so that a preset's new capabilities reach its tokens, or keeps them as a
// custom list.
func encodeCaps(caps []Capability) (Preset, string, error) {
	if len(caps) == 0 {
		return "", "", fmt.Errorf("%w: a token needs at least one capability", ErrInvalid)
	}
	set := make([]Capability, 0, len(caps))
	for _, c := range caps {
		if !slices.Contains(all, c) {
			return "", "", fmt.Errorf("%w: capability %q", ErrInvalid, c)
		}
		if !slices.Contains(set, c) {
			set = append(set, c)
		}
	}
	slices.SortFunc(set, func(a, b Capability) int { return slices.Index(all, a) - slices.Index(all, b) })
	for _, p := range []Preset{PresetAssistant, PresetAutomation, PresetViewer} {
		if slices.Equal(sorted(presets[p]), set) {
			return p, "", nil
		}
	}
	data, _ := json.Marshal(set)
	return PresetCustom, string(data), nil
}

func sorted(caps []Capability) []Capability {
	out := slices.Clone(caps)
	slices.SortFunc(out, func(a, b Capability) int { return slices.Index(all, a) - slices.Index(all, b) })
	return out
}

// CheckDevices says whether ids fit a token's device allowlist.
func CheckDevices(ids []string) error {
	_, err := encodeDevices(ids)
	return err
}

func encodeDevices(ids []string) (string, error) {
	out := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 128 {
			return "", fmt.Errorf("%w: device id %q", ErrInvalid, id)
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) > MaxDevices {
		return "", fmt.Errorf("%w: at most %d devices", ErrInvalid, MaxDevices)
	}
	slices.Sort(out)
	data, _ := json.Marshal(out)
	return string(data), nil
}

func view(r db.McpToken) Token {
	p := Preset(r.Preset)
	t := Token{
		ID: r.ID, Name: r.Name, Preset: p, Capabilities: p.Capabilities(), Devices: []string{}, Hint: r.Hint,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt, Kind: KindStatic,
	}
	if r.Capabilities != "" {
		var caps []Capability
		_ = json.Unmarshal([]byte(r.Capabilities), &caps)
		t.Capabilities = []Capability{}
		for _, c := range caps {
			if slices.Contains(all, c) {
				t.Capabilities = append(t.Capabilities, c)
			}
		}
	}
	_ = json.Unmarshal([]byte(r.Devices), &t.Devices)
	if r.AgentTask != nil {
		t.Kind, t.Task = KindBuiltin, *r.AgentTask
		if r.LeaseRun != nil {
			t.LeaseRun = *r.LeaseRun
		}
	}
	if r.ClientID != nil {
		t.Kind, t.Client = KindOAuth, *r.ClientID
		t.Capabilities = slices.DeleteFunc(t.Capabilities, func(c Capability) bool { return !slices.Contains(presets[p], c) })
	}
	return t
}
