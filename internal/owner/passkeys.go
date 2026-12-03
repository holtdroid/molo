package owner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"

	"github.com/holtdroid/molo/internal/db"
)

const (
	ChallengeCookie = "molo_webauthn"
	challengeTTL    = 5 * time.Minute
	MaxPasskeyName  = 64
)

type waOwner struct {
	handle []byte
	creds  []webauthn.Credential
}

func (u *waOwner) WebAuthnID() []byte                         { return u.handle }
func (u *waOwner) WebAuthnName() string                       { return "owner" }
func (u *waOwner) WebAuthnDisplayName() string                { return "Molo owner" }
func (u *waOwner) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *Service) waOwner(ctx context.Context, q *db.Queries, handle []byte) (*waOwner, error) {
	rows, err := q.ListPasskeys(ctx)
	if err != nil {
		return nil, err
	}
	w := &waOwner{handle: handle}
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal(r.Credential, &c); err != nil {
			return nil, fmt.Errorf("passkey %x: %w", r.ID, err)
		}
		w.creds = append(w.creds, c)
	}
	return w, nil
}

type challenge struct {
	jwt.RegisteredClaims
	Purpose string               `json:"purpose"`
	Session webauthn.SessionData `json:"session"`
	Handle  []byte               `json:"handle,omitempty"`
}

func (s *Service) sealChallenge(purpose string, session *webauthn.SessionData, handle []byte) (http.Cookie, error) {
	now := s.now()
	c := challenge{
		Issuer: issuer, Subject: purpose, ExpiresAt: jwt.NewNumericDate(now.Add(challengeTTL)),
		Purpose: purpose, Session: *session, Handle: handle,
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.key)
	if err != nil {
		return http.Cookie{}, err
	}
	return http.Cookie{
		Name: ChallengeCookie, Value: signed, Path: "/api/v1/auth/passkey", MaxAge: int(challengeTTL.Seconds()),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode,
	}, nil
}

func (s *Service) openChallenge(value, purpose string) (challenge, error) {
	var c challenge
	_, err := jwt.ParseWithClaims(value, &c, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithSubject(purpose),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil || c.Purpose != purpose {
		return challenge{}, ErrUnauthenticated
	}
	return c, nil
}

func (s *Service) ClearChallenge() http.Cookie {
	return http.Cookie{Name: ChallengeCookie, Path: "/api/v1/auth/passkey", MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode}
}

func (s *Service) BeginLogin(ctx context.Context) (*protocol.CredentialAssertion, http.Cookie, error) {
	if _, err := s.db.GetOwner(ctx); err != nil {
		return nil, http.Cookie{}, ErrNoOwner
	}
	assertion, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return nil, http.Cookie{}, err
	}
	cookie, err := s.sealChallenge("login", session, nil)
	return assertion, cookie, err
}

func (s *Service) FinishLogin(ctx context.Context, challengeValue string, response []byte) (Session, error) {
	c, err := s.openChallenge(challengeValue, "login")
	if err != nil {
		return Session{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return Session{}, fmt.Errorf("%w: %w", ErrUnauthenticated, err)
	}
	o, err := s.db.GetOwner(ctx)
	if err != nil {
		return Session{}, ErrNoOwner
	}
	cred, err := s.wa.ValidateDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		if string(handle) != string(o.Handle) {
			return nil, errors.New("unknown passkey")
		}
		return s.waOwner(ctx, s.db.Queries, o.Handle)
	}, c.Session, parsed)
	if err != nil {
		return Session{}, fmt.Errorf("%w: this passkey is not registered here", ErrUnauthenticated)
	}
	data, err := json.Marshal(cred)
	if err != nil {
		return Session{}, err
	}
	now := s.now()
	if err := s.db.UsePasskey(ctx, db.UsePasskeyParams{Credential: data, LastUsedAt: &now, ID: cred.ID}); err != nil {
		return Session{}, err
	}
	return s.newSession(ctx)
}

// BeginRegister starts adding a passkey: through a setup or recovery link,
// or from a recent signed-in session.
func (s *Service) BeginRegister(ctx context.Context, tok string, sess *Session) (*protocol.CredentialCreation, http.Cookie, error) {
	handle, err := s.registrationHandle(ctx, tok, sess)
	if err != nil {
		return nil, http.Cookie{}, err
	}
	w, err := s.waOwner(ctx, s.db.Queries, handle)
	if err != nil {
		return nil, http.Cookie{}, err
	}
	exclude := make([]protocol.CredentialDescriptor, 0, len(w.creds))
	for _, c := range w.creds {
		exclude = append(exclude, c.Descriptor())
	}
	creation, session, err := s.wa.BeginRegistration(w,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, http.Cookie{}, err
	}
	cookie, err := s.sealChallenge("register", session, handle)
	return creation, cookie, err
}

func (s *Service) registrationHandle(ctx context.Context, tok string, sess *Session) ([]byte, error) {
	if tok != "" {
		kind, err := s.checkToken(ctx, s.db.Queries, tok)
		if err != nil {
			return nil, err
		}
		if kind == KindSetup {
			return newHandle(), nil
		}
	} else {
		if sess == nil {
			return nil, ErrUnauthenticated
		}
		if !sess.Recent(s.now()) {
			return nil, ErrReauth
		}
	}
	o, err := s.db.GetOwner(ctx)
	if err != nil {
		return nil, ErrNoOwner
	}
	return o.Handle, nil
}

func (s *Service) FinishRegister(ctx context.Context, challengeValue, tok, name string, sess *Session, response []byte) (Session, error) {
	c, err := s.openChallenge(challengeValue, "register")
	if err != nil {
		return Session{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Passkey"
	}
	if len(name) > MaxPasskeyName {
		return Session{}, fmt.Errorf("owner: a passkey name has at most %d characters", MaxPasskeyName)
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return Session{}, fmt.Errorf("%w: %w", ErrUnauthenticated, err)
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if tok != "" {
			if err := s.useToken(ctx, q, tok, c.Handle); err != nil {
				return err
			}
		} else if sess == nil || !sess.Recent(s.now()) {
			return ErrReauth
		}
		o, err := q.GetOwner(ctx)
		if err != nil {
			return ErrNoOwner
		}
		if string(o.Handle) != string(c.Handle) {
			return ErrUnauthenticated
		}
		w, err := s.waOwner(ctx, q, o.Handle)
		if err != nil {
			return err
		}
		cred, err := s.wa.CreateCredential(w, c.Session, parsed)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrUnauthenticated, err)
		}
		data, err := json.Marshal(cred)
		if err != nil {
			return err
		}
		return q.CreatePasskey(ctx, db.CreatePasskeyParams{ID: cred.ID, Name: name, Credential: data, CreatedAt: s.now()})
	})
	if err != nil {
		return Session{}, err
	}
	if tok == "" && sess != nil {
		return *sess, nil
	}
	return s.newSession(ctx)
}

type Passkey struct {
	ID         string     `json:"id" doc:"base64url credential id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	Synced     bool       `json:"synced" doc:"backed up by a password manager or platform account"`
}

func (s *Service) Passkeys(ctx context.Context) ([]Passkey, error) {
	rows, err := s.db.ListPasskeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Passkey, 0, len(rows))
	for _, r := range rows {
		var c webauthn.Credential
		_ = json.Unmarshal(r.Credential, &c)
		out = append(out, Passkey{
			ID: base64.RawURLEncoding.EncodeToString(r.ID), Name: r.Name, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Synced: c.Flags.BackupState,
		})
	}
	return out, nil
}

// DeletePasskey needs a recent sign-in; every other session signs out.
func (s *Service) DeletePasskey(ctx context.Context, sess Session, id string) (Session, error) {
	if !sess.Recent(s.now()) {
		return Session{}, ErrReauth
	}
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return Session{}, ErrNotFound
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		o, err := q.GetOwner(ctx)
		if err != nil {
			return err
		}
		keys, err := q.ListPasskeys(ctx)
		if err != nil {
			return err
		}
		if o.PasswordHash == nil && len(keys) <= 1 {
			return ErrLastCredential
		}
		n, err := q.DeletePasskey(ctx, raw)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return q.BumpOwnerEpoch(ctx)
	})
	if err != nil {
		return Session{}, err
	}
	return s.newSession(ctx)
}
