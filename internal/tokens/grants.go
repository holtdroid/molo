package tokens

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
)

type GrantInput struct {
	ID           string
	Name         string
	Client       string
	Preset       Preset
	Capabilities []Capability
	Devices      []string
}

type Pair struct {
	Access    string
	Refresh   string
	ExpiresIn time.Duration
}

// CheckGrant validates what the owner consented to: the capabilities are a
// non-empty part of the preset's.
func CheckGrant(preset Preset, caps []Capability) error {
	if !preset.Valid() {
		return fmt.Errorf("%w: preset %q", ErrInvalid, preset)
	}
	if len(caps) == 0 {
		return fmt.Errorf("%w: choose at least one capability", ErrInvalid)
	}
	for _, c := range caps {
		if !slices.Contains(presets[preset], c) {
			return fmt.Errorf("%w: %s is not part of the %s preset", ErrInvalid, c, preset)
		}
	}
	return nil
}

// grantCaps keeps a grant's capabilities as a list even when they are the
// whole preset: the owner consented to these, so a preset that grows later
// does not widen the grant.
func grantCaps(preset Preset, caps []Capability) (string, error) {
	if err := CheckGrant(preset, caps); err != nil {
		return "", err
	}
	set := []Capability{}
	for _, c := range caps {
		if !slices.Contains(set, c) {
			set = append(set, c)
		}
	}
	data, _ := json.Marshal(sorted(set))
	return string(data), nil
}

// CreateGrant stores an OAuth grant and issues its first token pair.
func (s *Store) CreateGrant(ctx context.Context, in GrantInput) (Token, Pair, error) {
	if err := CheckGrant(in.Preset, in.Capabilities); err != nil {
		return Token{}, Pair{}, err
	}
	name := strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(name) > MaxNameLen {
		name = string([]rune(name)[:MaxNameLen])
	}
	if name == "" {
		name = "OAuth client"
	}
	if in.ID == "" {
		in.ID = NewID()
	}
	caps, err := grantCaps(in.Preset, in.Capabilities)
	if err != nil {
		return Token{}, Pair{}, err
	}
	devs, err := encodeDevices(in.Devices)
	if err != nil {
		return Token{}, Pair{}, err
	}
	client := in.Client
	if err := s.db.CreateOAuthGrant(ctx, db.CreateOAuthGrantParams{
		ID: in.ID, Name: name, Preset: string(in.Preset), Hash: hash(newSecret("grant_")), Hint: "OAuth",
		CreatedAt: s.now().UTC(), ClientID: &client, Capabilities: caps, Devices: devs,
	}); err != nil {
		return Token{}, Pair{}, err
	}
	pair, err := s.issue(ctx, in.ID)
	if err != nil {
		return Token{}, Pair{}, err
	}
	row, err := s.db.GetMCPToken(ctx, in.ID)
	if err != nil {
		return Token{}, Pair{}, err
	}
	return view(row), pair, nil
}

func (s *Store) issue(ctx context.Context, grant string) (Pair, error) {
	now := s.now().UTC()
	p := Pair{Access: newSecret(AccessPrefix), Refresh: newSecret(RefreshPrefix), ExpiresIn: AccessTTL}
	if err := s.db.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{Hash: hash(p.Access), GrantID: grant, Kind: kindAccess, ExpiresAt: now.Add(AccessTTL)}); err != nil {
		return Pair{}, err
	}
	if err := s.db.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{Hash: hash(p.Refresh), GrantID: grant, Kind: kindRefresh, ExpiresAt: now.Add(RefreshTTL)}); err != nil {
		return Pair{}, err
	}
	return p, nil
}

// Refresh trades a refresh token of client for a new pair; the old refresh
// token stops working. A refresh token used twice revokes its grant.
func (s *Store) Refresh(ctx context.Context, secret, client string) (Token, Pair, error) {
	if !strings.HasPrefix(secret, RefreshPrefix) {
		return Token{}, Pair{}, ErrInvalidGrant
	}
	t, err := s.db.GetOAuthToken(ctx, hash(secret))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && t.Kind != kindRefresh) {
		return Token{}, Pair{}, ErrInvalidGrant
	}
	if err != nil {
		return Token{}, Pair{}, err
	}
	row, err := s.db.GetMCPToken(ctx, t.GrantID)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, Pair{}, ErrInvalidGrant
	}
	if err != nil {
		return Token{}, Pair{}, err
	}
	if row.ClientID == nil || *row.ClientID != client {
		return Token{}, Pair{}, ErrInvalidGrant
	}
	now := s.now().UTC()
	if !now.Before(t.ExpiresAt) {
		return Token{}, Pair{}, ErrInvalidGrant
	}
	n, err := s.db.UseOAuthToken(ctx, db.UseOAuthTokenParams{UsedAt: &now, Hash: t.Hash})
	if err != nil {
		return Token{}, Pair{}, err
	}
	if n == 0 {
		s.logger.Warn("oauth refresh token reused: grant revoked", "token", row.ID)
		if err := s.Revoke(ctx, row.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return Token{}, Pair{}, err
		}
		return Token{}, Pair{}, ErrInvalidGrant
	}
	pair, err := s.issue(ctx, row.ID)
	if err != nil {
		return Token{}, Pair{}, err
	}
	return view(row), pair, nil
}

// RevokeSecret revokes the grant of an access or refresh token of client;
// an unknown token is not an error (RFC 7009).
func (s *Store) RevokeSecret(ctx context.Context, secret, client string) error {
	if !strings.HasPrefix(secret, AccessPrefix) && !strings.HasPrefix(secret, RefreshPrefix) {
		return nil
	}
	t, err := s.db.GetOAuthToken(ctx, hash(secret))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	row, err := s.db.GetMCPToken(ctx, t.GrantID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.ClientID == nil || *row.ClientID != client {
		return nil
	}
	if err := s.Revoke(ctx, row.ID); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

// PruneGrants drops expired OAuth tokens and the grants left without a live
// one, and returns how many grants went.
func (s *Store) PruneGrants(ctx context.Context) (int, error) {
	now := s.now().UTC()
	if err := s.db.DeleteExpiredOAuthTokens(ctx, now); err != nil {
		return 0, err
	}
	ids, err := s.db.DeleteLapsedOAuthGrants(ctx, now)
	if err != nil {
		return 0, err
	}
	s.revoked(ids...)
	return len(ids), nil
}
