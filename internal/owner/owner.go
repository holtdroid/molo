// Package owner signs in the server's single owner: a first-run setup link,
// a password (argon2id) and passkeys, and a signed session cookie.
package owner

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"

	"github.com/holtdroid/molo/internal/db"
)

const (
	CookieName   = "molo_session"
	issuer       = "molo"
	RecentAuth   = 5 * time.Minute
	SetupTTL     = 24 * time.Hour
	RecoveryTTL  = time.Hour
	KindSetup    = "setup"
	KindRecovery = "recovery"
)

var (
	ErrUnauthenticated = errors.New("owner: not signed in")
	ErrBadCredentials  = errors.New("owner: wrong password")
	ErrInvalidToken    = errors.New("owner: this link has expired or was already used")
	ErrNoOwner         = errors.New("owner: the server isn't set up yet")
	ErrReauth          = errors.New("owner: sign in again to do this")
	ErrLastCredential  = errors.New("owner: this is the only way to sign in; add a password or another passkey first")
	ErrNotFound        = errors.New("owner: no such passkey")
)

type Options struct {
	PublicURL  string
	SessionKey []byte
	SessionTTL time.Duration
	Now        func() time.Time
}

type Service struct {
	db        *db.DB
	wa        *webauthn.WebAuthn
	key       []byte
	ttl       time.Duration
	secure    bool
	publicURL string
	now       func() time.Time
}

func New(d *db.DB, opts Options) (*Service, error) {
	u, err := url.Parse(opts.PublicURL)
	if err != nil {
		return nil, err
	}
	origin := u.Scheme + "://" + u.Host
	wa, err := webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Molo", RPOrigins: []string{origin}})
	if err != nil {
		return nil, fmt.Errorf("owner: passkeys: %w", err)
	}
	key, err := DeriveKey(opts.SessionKey, "molo-session-cookie")
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Service{db: d, wa: wa, key: key, ttl: opts.SessionTTL, secure: u.Scheme == "https", publicURL: origin, now: now}, nil
}

// DeriveKey derives a purpose-bound 32-byte key from the session key.
func DeriveKey(secret []byte, label string) ([]byte, error) {
	if len(secret) < 32 {
		return nil, errors.New("owner: the session key needs at least 32 bytes")
	}
	return hkdf.Key(sha256.New, secret, nil, label, 32)
}

type Status struct {
	Exists      bool
	PasswordSet bool
	Passkeys    int
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	o, err := s.db.GetOwner(ctx)
	if db.IsNotFound(err) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	keys, err := s.db.ListPasskeys(ctx)
	if err != nil {
		return Status{}, err
	}
	return Status{Exists: true, PasswordSet: o.PasswordHash != nil, Passkeys: len(keys)}, nil
}

func randomToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, hashToken(tok)
}

func hashToken(tok string) []byte {
	sum := sha256.Sum256([]byte(tok))
	return sum[:]
}

func (s *Service) issueToken(ctx context.Context, kind string, ttl time.Duration) (string, error) {
	tok, hash := randomToken()
	now := s.now()
	err := s.db.Tx(ctx, func(q *db.Queries) error {
		if err := q.DeleteOwnerTokens(ctx, db.DeleteOwnerTokensParams{Kind: kind, ExpiresAt: now}); err != nil {
			return err
		}
		return q.CreateOwnerToken(ctx, db.CreateOwnerTokenParams{Hash: hash, Kind: kind, ExpiresAt: now.Add(ttl)})
	})
	if err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Service) link(path, tok string) string { return s.publicURL + path + "#token=" + tok }

// SetupLink returns a fresh first-run link while no owner exists; older
// setup links stop working.
func (s *Service) SetupLink(ctx context.Context) (string, bool, error) {
	st, err := s.Status(ctx)
	if err != nil || st.Exists {
		return "", false, err
	}
	tok, err := s.issueToken(ctx, KindSetup, SetupTTL)
	if err != nil {
		return "", false, err
	}
	return s.link("/setup", tok), true, nil
}

// RecoveryLink lets whoever opens it set a new password or passkey; it
// signs out every existing session when used.
func (s *Service) RecoveryLink(ctx context.Context) (string, error) {
	st, err := s.Status(ctx)
	if err != nil {
		return "", err
	}
	if !st.Exists {
		return "", ErrNoOwner
	}
	tok, err := s.issueToken(ctx, KindRecovery, RecoveryTTL)
	if err != nil {
		return "", err
	}
	return s.link("/recover", tok), nil
}

func (s *Service) checkToken(ctx context.Context, q *db.Queries, tok string) (string, error) {
	if tok == "" {
		return "", ErrInvalidToken
	}
	t, err := q.GetOwnerToken(ctx, hashToken(tok))
	if err != nil || !s.now().Before(t.ExpiresAt) {
		return "", ErrInvalidToken
	}
	_, err = q.GetOwner(ctx)
	switch {
	case t.Kind == KindSetup && err == nil:
		return "", ErrInvalidToken
	case t.Kind == KindRecovery && db.IsNotFound(err):
		return "", ErrInvalidToken
	case err != nil && !db.IsNotFound(err):
		return "", err
	}
	return t.Kind, nil
}

// useToken creates the owner for a setup link or signs everyone out for a
// recovery link, then burns the link.
func (s *Service) useToken(ctx context.Context, q *db.Queries, tok string, handle []byte) error {
	kind, err := s.checkToken(ctx, q, tok)
	if err != nil {
		return err
	}
	switch kind {
	case KindSetup:
		if err := q.CreateOwner(ctx, db.CreateOwnerParams{Handle: handle, CreatedAt: s.now()}); err != nil {
			return err
		}
	case KindRecovery:
		if err := q.BumpOwnerEpoch(ctx); err != nil {
			return err
		}
		if err := s.markReset(ctx, q); err != nil {
			return err
		}
	}
	return q.DeleteOwnerTokens(ctx, db.DeleteOwnerTokensParams{Kind: kind, ExpiresAt: s.now()})
}

func newHandle() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

// Setup sets the password through a setup or recovery link and signs in.
func (s *Service) Setup(ctx context.Context, tok, password string) (Session, error) {
	if err := checkPassword(password); err != nil {
		return Session{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return Session{}, err
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if err := s.useToken(ctx, q, tok, newHandle()); err != nil {
			return err
		}
		return q.SetOwnerPassword(ctx, &hash)
	})
	if err != nil {
		return Session{}, err
	}
	return s.newSession(ctx)
}

func (s *Service) Login(ctx context.Context, password string) (Session, error) {
	o, err := s.db.GetOwner(ctx)
	if db.IsNotFound(err) {
		return Session{}, ErrBadCredentials
	}
	if err != nil {
		return Session{}, err
	}
	if o.PasswordHash == nil {
		return Session{}, ErrBadCredentials
	}
	ok, err := verifyPassword(*o.PasswordHash, password)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrBadCredentials
	}
	return s.newSession(ctx)
}

// ChangePassword needs a recent sign-in; every other session signs out.
func (s *Service) ChangePassword(ctx context.Context, sess Session, password string) (Session, error) {
	if !sess.Recent(s.now()) {
		return Session{}, ErrReauth
	}
	if err := checkPassword(password); err != nil {
		return Session{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return Session{}, err
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if err := q.SetOwnerPassword(ctx, &hash); err != nil {
			return err
		}
		if err := s.markReset(ctx, q); err != nil {
			return err
		}
		return q.BumpOwnerEpoch(ctx)
	})
	if err != nil {
		return Session{}, err
	}
	return s.newSession(ctx)
}

const resetKey = "owner.credentials_reset_at"

func (s *Service) markReset(ctx context.Context, q *db.Queries) error {
	return q.PutSetting(ctx, db.PutSettingParams{Key: resetKey, Value: s.now().UTC().Format(time.RFC3339Nano)})
}

// CredentialsReset is when a recovery link or a password change last
// replaced the owner's credentials, until ClearCredentialsReset: whoever
// held the old ones may have made MCP tokens, which neither revokes.
func (s *Service) CredentialsReset(ctx context.Context) (time.Time, bool, error) {
	v, err := s.db.GetSetting(ctx, resetKey)
	if db.IsNotFound(err) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil, err
}

func (s *Service) ClearCredentialsReset(ctx context.Context) error {
	return s.db.DeleteSetting(ctx, resetKey)
}

type Session struct {
	Epoch    int64
	AuthTime time.Time
	Expires  time.Time
	token    string
}

func (s Session) Recent(now time.Time) bool { return now.Sub(s.AuthTime) <= RecentAuth }

type claims struct {
	jwt.RegisteredClaims
	Epoch    int64 `json:"epoch"`
	AuthTime int64 `json:"auth_time"`
}

func (s *Service) newSession(ctx context.Context) (Session, error) {
	o, err := s.db.GetOwner(ctx)
	if err != nil {
		return Session{}, err
	}
	now := s.now().Truncate(time.Second)
	sess := Session{Epoch: o.Epoch, AuthTime: now, Expires: now.Add(s.ttl)}
	c := claims{
		Issuer: issuer, Subject: "owner",
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(sess.Expires),
		Epoch: o.Epoch, AuthTime: now.Unix(),
	}
	sess.token, err = jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.key)
	return sess, err
}

// Authenticate checks a session cookie's value; sessions issued before the
// last recovery are rejected.
func (s *Service) Authenticate(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrUnauthenticated
	}
	var c claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithSubject("owner"),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil {
		return Session{}, ErrUnauthenticated
	}
	o, err := s.db.GetOwner(ctx)
	if db.IsNotFound(err) {
		return Session{}, ErrUnauthenticated
	}
	if err != nil {
		return Session{}, err
	}
	if o.Epoch != c.Epoch {
		return Session{}, ErrUnauthenticated
	}
	return Session{Epoch: c.Epoch, AuthTime: time.Unix(c.AuthTime, 0), Expires: c.ExpiresAt.Time, token: token}, nil
}

func (s *Service) Cookie(sess Session) http.Cookie {
	return http.Cookie{
		Name: CookieName, Value: sess.token, Path: "/", Expires: sess.Expires,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) ClearCookie() http.Cookie {
	return http.Cookie{Name: CookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode}
}
