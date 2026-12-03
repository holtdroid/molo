// Package vars keeps the owner's variables and secrets, encrypted at
// rest with a key derived from sessionKey, resolves them for scripts and
// masks secret values in text that leaves the server.
package vars

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/owner"
)

type Kind string

const (
	KindVar    Kind = "var"
	KindSecret Kind = "secret"
)

const (
	ScopeServer  = "server"
	scriptPrefix = "script:"
	keyLabel     = "molo-vars-at-rest"
	MaxValue     = 32 << 10
)

var (
	ErrInvalid  = errors.New("variables: invalid")
	ErrNotFound = errors.New("variables: not found")
	ErrSealed   = errors.New("variables: sealed with another session key; set it again or run molo vars rekey")

	namePattern   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	scriptPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

type Variable struct {
	Name       string     `json:"name"`
	Kind       Kind       `json:"kind" enum:"var,secret,login"`
	Script     string     `json:"script,omitempty" doc:"script slug for a script-scoped value, which overrides the server one; empty for the server scope"`
	Value      string     `json:"value,omitempty" doc:"plain variables only; a secret's value is never returned"`
	Login      *LoginMeta `json:"login,omitempty" doc:"a login's title, username, apps and sites; its password, TOTP seed and notes are never listed"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	Unreadable bool       `json:"unreadable,omitempty" doc:"sealed with another session key: set it again or run molo vars rekey"`
}

type Input struct {
	Script string
	Name   string
	Kind   Kind
	Value  string
}

// Value is a resolved variable; for a secret, Value is the plain text and
// must only go to the script runtime.
type Value struct {
	Kind   Kind
	Value  string
	Script string
}

type Store struct {
	db     *db.DB
	key    []byte
	keyID  string
	now    func() time.Time
	logger *slog.Logger

	write  sync.Mutex
	mu     sync.RWMutex
	masker *Masker
}

func DeriveKey(sessionKey []byte) ([]byte, error) {
	return owner.DeriveKey(sessionKey, keyLabel)
}

func keyID(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:8])
}

func New(ctx context.Context, d *db.DB, sessionKey []byte, now func() time.Time, logger *slog.Logger) (*Store, error) {
	key, err := DeriveKey(sessionKey)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &Store{db: d, key: key, keyID: keyID(key), now: now, logger: logger, masker: &Masker{}}
	return s, s.reload(ctx)
}

func ValidName(name string) bool { return namePattern.MatchString(name) }

func scope(script string) string {
	if script == "" {
		return ScopeServer
	}
	return scriptPrefix + script
}

func scriptOf(scope string) string { return strings.TrimPrefix(scope, scriptPrefix) }

func validate(in Input) error {
	switch {
	case !namePattern.MatchString(in.Name):
		return fmt.Errorf("%w: a name is A–Z, 0–9 and _, starts with a letter, at most 64 characters", ErrInvalid)
	case in.Script != "" && !scriptPattern.MatchString(in.Script):
		return fmt.Errorf("%w: a script slug is a–z, 0–9 and -, at most 64 characters", ErrInvalid)
	case in.Kind != KindVar && in.Kind != KindSecret:
		return fmt.Errorf("%w: kind is var or secret", ErrInvalid)
	case len(in.Value) > MaxValue:
		return fmt.Errorf("%w: a value is at most 32 KB", ErrInvalid)
	case in.Kind == KindSecret && len(in.Value) < MinSecretLen:
		return fmt.Errorf("%w: a secret needs at least %d characters to be masked; keep a shorter value as a variable", ErrInvalid, MinSecretLen)
	}
	return nil
}

func aad(scope, name string, kind Kind) []byte {
	return []byte("molo-vars\x00" + scope + "\x00" + name + "\x00" + string(kind))
}

func seal(key []byte, plain string, ad []byte) ([]byte, error) {
	a, err := gcm(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, []byte(plain), ad), nil
}

func open(key, enc, ad []byte) (string, error) {
	a, err := gcm(key)
	if err != nil {
		return "", err
	}
	if len(enc) < a.NonceSize() {
		return "", ErrSealed
	}
	plain, err := a.Open(nil, enc[:a.NonceSize()], enc[a.NonceSize():], ad)
	if err != nil {
		return "", ErrSealed
	}
	return string(plain), nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Store) decrypt(row db.Variable) (string, error) {
	return open(s.key, row.Ciphertext, aad(row.Scope, row.Name, Kind(row.Kind)))
}

func (s *Store) reload(ctx context.Context) error {
	rows, err := s.db.ListVariables(ctx)
	if err != nil {
		return err
	}
	var values []string
	unreadable := 0
	for _, r := range rows {
		if Kind(r.Kind) != KindSecret && Kind(r.Kind) != KindLogin {
			continue
		}
		v, err := s.decrypt(r)
		if err != nil {
			unreadable++
			continue
		}
		if Kind(r.Kind) == KindLogin {
			l, err := decodeLogin(v)
			if err != nil {
				unreadable++
				continue
			}
			values = append(values, l.Password, l.TOTP)
			if t, err := ParseTOTP(l.TOTP); err == nil && l.TOTP != "" {
				values = append(values, strings.ToUpper(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(t.Key)))
			}
			continue
		}
		values = append(values, v)
	}
	if unreadable > 0 {
		s.logger.Warn("secrets sealed with another session key can't be masked or used; set them again or run molo vars rekey", "count", unreadable)
	}
	m := NewMasker(values)
	s.mu.Lock()
	s.masker = m
	s.mu.Unlock()
	return nil
}

func (s *Store) public(r db.Variable) Variable {
	v := Variable{Name: r.Name, Kind: Kind(r.Kind), Script: scriptOf(r.Scope), UpdatedAt: r.UpdatedAt}
	if r.Scope == ScopeServer {
		v.Script = ""
	}
	plain, err := s.decrypt(r)
	switch {
	case err != nil:
		v.Unreadable = true
	case v.Kind == KindVar:
		v.Value = plain
	case v.Kind == KindLogin:
		if l, err := decodeLogin(plain); err == nil {
			m := l.Meta()
			v.Login = &m
		} else {
			v.Unreadable = true
		}
	}
	return v
}

// List returns every variable; values of plain variables only.
func (s *Store) List(ctx context.Context) ([]Variable, error) {
	rows, err := s.db.ListVariables(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Variable, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.public(r))
	}
	return out, nil
}

// Kind reports the stored kind of a variable, or ErrNotFound.
func (s *Store) Kind(ctx context.Context, script, name string) (Kind, error) {
	row, err := s.db.GetVariable(ctx, db.GetVariableParams{Scope: scope(script), Name: name})
	if db.IsNotFound(err) {
		return "", ErrNotFound
	}
	return Kind(row.Kind), err
}

func (s *Store) Put(ctx context.Context, in Input) (Variable, error) {
	if err := validate(in); err != nil {
		return Variable{}, err
	}
	sc := scope(in.Script)
	enc, err := seal(s.key, in.Value, aad(sc, in.Name, in.Kind))
	if err != nil {
		return Variable{}, err
	}
	row := db.Variable{Scope: sc, Name: in.Name, Kind: string(in.Kind), Ciphertext: enc, KeyID: s.keyID, UpdatedAt: s.now().UTC()}
	s.write.Lock()
	defer s.write.Unlock()
	if err := s.db.PutVariable(ctx, db.PutVariableParams(row)); err != nil {
		return Variable{}, err
	}
	if err := s.db.FulfillVariableRequest(ctx, db.FulfillVariableRequestParams{Scope: sc, Name: in.Name}); err != nil {
		return Variable{}, err
	}
	if err := s.reload(ctx); err != nil {
		return Variable{}, err
	}
	return s.public(row), nil
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) Delete(ctx context.Context, script, name string) error {
	s.write.Lock()
	defer s.write.Unlock()
	n, err := s.db.DeleteVariable(ctx, db.DeleteVariableParams{Scope: scope(script), Name: name})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.reload(ctx)
}

// Get resolves name for a script: its own scope first, then the server's.
// An empty script reads the server scope only.
func (s *Store) Get(ctx context.Context, script, name string) (Value, error) {
	scopes := []string{ScopeServer}
	if script != "" {
		scopes = []string{scope(script), ScopeServer}
	}
	for _, sc := range scopes {
		row, err := s.db.GetVariable(ctx, db.GetVariableParams{Scope: sc, Name: name})
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return Value{}, err
		}
		plain, err := s.decrypt(row)
		if err != nil {
			return Value{}, err
		}
		v := Value{Kind: Kind(row.Kind), Value: plain}
		if sc != ScopeServer {
			v.Script = script
		}
		return v, nil
	}
	return Value{}, ErrNotFound
}

func (s *Store) Mask(text string) string {
	s.mu.RLock()
	m := s.masker
	s.mu.RUnlock()
	return m.Mask(text)
}

// Rekey re-encrypts every variable sealed with oldSessionKey under
// newSessionKey; rows already under the new key are left alone.
func Rekey(ctx context.Context, d *db.DB, oldSessionKey, newSessionKey []byte) (int, error) {
	oldKey, err := DeriveKey(oldSessionKey)
	if err != nil {
		return 0, err
	}
	newKey, err := DeriveKey(newSessionKey)
	if err != nil {
		return 0, err
	}
	newID := keyID(newKey)
	n := 0
	err = d.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.ListVariables(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.KeyID == newID {
				continue
			}
			ad := aad(r.Scope, r.Name, Kind(r.Kind))
			plain, err := open(oldKey, r.Ciphertext, ad)
			if err != nil {
				return fmt.Errorf("%s %s: %w", r.Scope, r.Name, err)
			}
			enc, err := seal(newKey, plain, ad)
			if err != nil {
				return err
			}
			r.Ciphertext, r.KeyID = enc, newID
			if err := q.PutVariable(ctx, db.PutVariableParams(r)); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
