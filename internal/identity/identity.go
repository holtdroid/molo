// Package identity keeps the server's Molo ID: generated and encrypted in
// sqlite, or locked to MOLO_IDENTITY, or absent.
package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/secrets"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/moloid"
)

type Mode string

const (
	ModeStored Mode = "stored"
	ModeEnv    Mode = "env"
	ModeNone   Mode = "none"
	ModeOff    Mode = "off"
)

var (
	ErrLocked     = errors.New("identity: set by environment; only merging another ID into it is possible")
	ErrNoIdentity = errors.New("identity: this server has no Molo ID")
	ErrNotStored  = errors.New("identity: Molo ID needs a persistent database or MOLO_IDENTITY")
	ErrOff        = errors.New("identity: integrations are off")
	ErrSameID     = errors.New("identity: that phrase is this server's own Molo ID")
)

// Hub is what identity changes need from Molo Hub.
type Hub interface {
	Merge(ctx context.Context, from, into *moloid.Identity) error
}

type Options struct {
	DB              *db.DB
	AtRestKey       []byte
	Env             string
	Secrets         *secrets.Registry
	IntegrationsOff bool
	Hub             Hub
	Logger          *slog.Logger
	Now             func() time.Time
}

type Service struct {
	mu   sync.RWMutex
	opts Options
	mode Mode
	id   *moloid.Identity
}

func New(ctx context.Context, opts Options) (*Service, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Hub == nil {
		opts.Hub = StubHub{Logger: opts.Logger}
	}
	s := &Service{opts: opts}
	switch {
	case opts.IntegrationsOff:
		if opts.Env != "" {
			opts.Logger.Info("molo identity ignored: integrations are off")
		}
		s.mode = ModeOff
	case opts.Env != "":
		phrase, err := config.Resolve(ctx, opts.Secrets, opts.Env)
		if err != nil {
			return nil, fmt.Errorf("MOLO_IDENTITY: %w", err)
		}
		id, err := moloid.FromMnemonic(phrase)
		if err != nil {
			return nil, fmt.Errorf("MOLO_IDENTITY: %w", err)
		}
		s.mode, s.id = ModeEnv, id
	case opts.DB.Persistent():
		id, err := s.loadOrGenerate(ctx)
		if err != nil {
			return nil, err
		}
		s.mode, s.id = ModeStored, id
	default:
		s.mode = ModeNone
	}
	return s, nil
}

func (s *Service) loadOrGenerate(ctx context.Context) (*moloid.Identity, error) {
	row, err := s.opts.DB.GetIdentity(ctx)
	if err == nil {
		phrase, err := s.open(row.PhraseEnc)
		if err != nil {
			return nil, fmt.Errorf("identity: can't decrypt the stored Molo ID; was the session key changed? %w", err)
		}
		return moloid.FromMnemonic(phrase)
	}
	if !db.IsNotFound(err) {
		return nil, err
	}
	id, err := moloid.Generate(nil)
	if err != nil {
		return nil, err
	}
	if err := s.store(ctx, id); err != nil {
		return nil, err
	}
	s.opts.Logger.Info("generated a Molo ID", "id", id.ID())
	return id, nil
}

func (s *Service) store(ctx context.Context, id *moloid.Identity) error {
	enc, err := s.seal(id.Mnemonic())
	if err != nil {
		return err
	}
	return s.opts.DB.PutIdentity(ctx, db.PutIdentityParams{PublicID: id.ID(), PhraseEnc: enc, CreatedAt: s.opts.Now()})
}

func (s *Service) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.opts.AtRestKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) seal(plain string) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, []byte(plain), []byte("molo_identity")), nil
}

func (s *Service) open(enc []byte) (string, error) {
	a, err := s.aead()
	if err != nil {
		return "", err
	}
	if len(enc) < a.NonceSize() {
		return "", errors.New("identity: ciphertext too short")
	}
	plain, err := a.Open(nil, enc[:a.NonceSize()], enc[a.NonceSize():], []byte("molo_identity"))
	return string(plain), err
}

type Status struct {
	Mode   Mode   `json:"mode" enum:"stored,env,none,off" doc:"stored: generated and kept in the database; env: MOLO_IDENTITY; none: no persistent database and no MOLO_IDENTITY; off: integrations are off"`
	ID     string `json:"id,omitempty" doc:"public Molo ID, molo1…"`
	Short  string `json:"short,omitempty" doc:"shortened ID for display"`
	Locked bool   `json:"locked" doc:"set by environment: the phrase can't be shown or replaced"`
}

func (s *Service) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := Status{Mode: s.mode, Locked: s.mode == ModeEnv}
	if s.id != nil {
		st.ID, st.Short = s.id.ID(), moloid.Short(s.id.ID())
	}
	return st
}

// Current is the identity hub requests are signed with, or nil.
func (s *Service) Current() *moloid.Identity {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.id
}

// Reveal returns the stored phrase; the caller checks for a recent sign-in.
func (s *Service) Reveal() (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch s.mode {
	case ModeStored:
		return s.id.Mnemonic(), nil
	case ModeEnv:
		return "", ErrLocked
	case ModeOff:
		return "", ErrOff
	}
	return "", ErrNoIdentity
}

type UseResult struct {
	Status
	Merged string `json:"merged,omitempty" doc:"the ID whose progress moved, when merging"`
}

// Use takes a phrase from another server. Without merge the server switches
// to it. With merge: when the ID is env-locked the phrase's ID is merged into
// the current one; otherwise the current ID is merged into the phrase's and
// the server switches.
func (s *Service) Use(ctx context.Context, phrase string, merge bool) (UseResult, error) {
	other, err := moloid.FromMnemonic(phrase)
	if err != nil {
		return UseResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.mode {
	case ModeOff:
		return UseResult{}, ErrOff
	case ModeNone:
		return UseResult{}, ErrNotStored
	}
	if other.ID() == s.id.ID() {
		return UseResult{}, ErrSameID
	}
	res := UseResult{}
	if s.mode == ModeEnv {
		if !merge {
			return UseResult{}, ErrLocked
		}
		if err := s.opts.Hub.Merge(ctx, other, s.id); err != nil {
			return UseResult{}, err
		}
		res.Merged = other.ID()
	} else {
		if merge {
			if err := s.opts.Hub.Merge(ctx, s.id, other); err != nil {
				return UseResult{}, err
			}
			res.Merged = s.id.ID()
		}
		if err := s.store(ctx, other); err != nil {
			return UseResult{}, err
		}
		s.id = other
	}
	res.Status = Status{Mode: s.mode, ID: s.id.ID(), Short: moloid.Short(s.id.ID()), Locked: s.mode == ModeEnv}
	return res, nil
}

// StubHub only logs merges until the hub client
// exists.
type StubHub struct{ Logger *slog.Logger }

func (h StubHub) Merge(_ context.Context, from, into *moloid.Identity) error {
	h.Logger.Warn("molo hub is not wired yet; merge recorded locally only", "from", from.ID(), "into", into.ID())
	return nil
}
