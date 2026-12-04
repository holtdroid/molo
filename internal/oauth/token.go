package oauth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func (s *Server) form(w http.ResponseWriter, r *http.Request, method string) (clientID string, ok bool) {
	if cors(w, r, method) {
		return "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, protoError{"invalid_request", "the body must be application/x-www-form-urlencoded"})
		return "", false
	}
	clientID = r.PostForm.Get("client_id")
	if user, _, basic := r.BasicAuth(); basic && user != "" {
		clientID = user
	}
	if clientID == "" {
		writeJSON(w, http.StatusUnauthorized, protoError{"invalid_client", "client_id is required"})
		return "", false
	}
	if _, err := s.client(r.Context(), clientID); err != nil {
		if errors.Is(err, ErrUnknownClient) {
			writeJSON(w, http.StatusUnauthorized, protoError{"invalid_client", "unknown client_id; register again"})
		} else {
			s.serverError(w, "oauth client", err)
		}
		return "", false
	}
	return clientID, true
}

func (s *Server) serverError(w http.ResponseWriter, what string, err error) {
	s.opts.Logger.Error(what, "err", err)
	writeJSON(w, http.StatusInternalServerError, protoError{"server_error", ""})
}

func invalidGrant(w http.ResponseWriter, why string) {
	writeJSON(w, http.StatusBadRequest, protoError{"invalid_grant", why})
}

// Token is the token endpoint: authorization_code with PKCE and
// refresh_token with rotation.
func (s *Server) Token(w http.ResponseWriter, r *http.Request) {
	clientID, ok := s.form(w, r, http.MethodPost)
	if !ok {
		return
	}
	f := r.PostForm
	if res := f.Get("resource"); res != "" {
		if _, err := s.resource(res); err != nil {
			writeJSON(w, http.StatusBadRequest, protoError{"invalid_target", "resource must be " + s.opts.Resource})
			return
		}
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		s.exchange(w, r, clientID)
	case "refresh_token":
		tok, pair, err := s.opts.Tokens.Refresh(r.Context(), f.Get("refresh_token"), clientID)
		if errors.Is(err, tokens.ErrInvalidGrant) {
			invalidGrant(w, "the refresh token is unknown, used, expired or revoked; authorize again")
			return
		}
		if err != nil {
			s.serverError(w, "oauth refresh", err)
			return
		}
		writeTokens(w, tok, pair)
	default:
		writeJSON(w, http.StatusBadRequest, protoError{"unsupported_grant_type", "authorization_code or refresh_token"})
	}
}

func (s *Server) exchange(w http.ResponseWriter, r *http.Request, clientID string) {
	ctx := r.Context()
	f := r.PostForm
	code, err := s.opts.DB.GetOAuthCode(ctx, hash(f.Get("code")))
	if errors.Is(err, sql.ErrNoRows) {
		invalidGrant(w, "unknown or expired code")
		return
	}
	if err != nil {
		s.serverError(w, "oauth code", err)
		return
	}
	if code.GrantID != nil {
		s.reused(ctx, w, code.Hash)
		return
	}
	switch {
	case !s.opts.Now().UTC().Before(code.ExpiresAt):
		invalidGrant(w, "unknown or expired code")
		return
	case code.ClientID != clientID:
		invalidGrant(w, "the code belongs to another client")
		return
	case code.RedirectUri != "" && f.Get("redirect_uri") != code.RedirectUri:
		invalidGrant(w, "redirect_uri differs from the authorization request")
		return
	case !verifierMatches(f.Get("code_verifier"), code.Challenge):
		invalidGrant(w, "code_verifier does not match the code_challenge")
		return
	}
	grant := tokens.NewID()
	n, err := s.opts.DB.ClaimOAuthCode(ctx, db.ClaimOAuthCodeParams{GrantID: &grant, Hash: code.Hash})
	if err != nil {
		s.serverError(w, "oauth code", err)
		return
	}
	if n == 0 {
		s.reused(ctx, w, code.Hash)
		return
	}
	tok, pair, err := s.grant(ctx, code, grant)
	if errors.Is(err, errReused) {
		invalidGrant(w, "the code was already used")
		return
	}
	if err != nil {
		s.serverError(w, "oauth grant", err)
		return
	}
	s.opts.Logger.Info("oauth grant", "client", clientID, "token", tok.ID, "preset", tok.Preset)
	writeTokens(w, tok, pair)
}

var errReused = errors.New("oauth: the code was used twice")

// grant creates the grant of a claimed code, and revokes it again when a
// second exchange of the code came in meanwhile and found nothing to revoke.
func (s *Server) grant(ctx context.Context, code db.OauthCode, id string) (tokens.Token, tokens.Pair, error) {
	cl, err := s.client(ctx, code.ClientID)
	if err != nil {
		return tokens.Token{}, tokens.Pair{}, err
	}
	var caps []tokens.Capability
	for c := range strings.FieldsSeq(code.Capabilities) {
		caps = append(caps, tokens.Capability(c))
	}
	tok, pair, err := s.opts.Tokens.CreateGrant(ctx, tokens.GrantInput{
		ID: id, Name: cl.Name, Client: code.ClientID, Preset: tokens.Preset(code.Preset), Capabilities: caps, Devices: strings.Fields(code.Devices),
	})
	if err != nil {
		return tokens.Token{}, tokens.Pair{}, err
	}
	again, err := s.opts.DB.GetOAuthCode(ctx, code.Hash)
	if err == nil && !again.Reused {
		return tok, pair, nil
	}
	if rerr := s.opts.Tokens.Revoke(ctx, id); rerr != nil && !errors.Is(rerr, tokens.ErrNotFound) {
		return tokens.Token{}, tokens.Pair{}, rerr
	}
	if err != nil {
		return tokens.Token{}, tokens.Pair{}, err
	}
	s.opts.Logger.Warn("oauth code reused: grant revoked", "client", code.ClientID, "token", id)
	return tokens.Token{}, tokens.Pair{}, errReused
}

// reused answers a second exchange of a code: it marks the code, so an
// exchange still creating the grant revokes it, and revokes a grant that
// exists already.
func (s *Server) reused(ctx context.Context, w http.ResponseWriter, h []byte) {
	if err := s.opts.DB.MarkOAuthCodeReused(ctx, h); err != nil {
		s.serverError(w, "oauth code", err)
		return
	}
	code, err := s.opts.DB.GetOAuthCode(ctx, h)
	if err == nil && code.GrantID != nil {
		s.opts.Logger.Warn("oauth code reused: grant revoked", "client", code.ClientID, "token", *code.GrantID)
		if err := s.opts.Tokens.Revoke(ctx, *code.GrantID); err != nil && !errors.Is(err, tokens.ErrNotFound) {
			s.serverError(w, "oauth revoke", err)
			return
		}
	}
	invalidGrant(w, "the code was already used")
}

func writeTokens(w http.ResponseWriter, tok tokens.Token, p tokens.Pair) {
	caps := make([]string, len(tok.Capabilities))
	for i, c := range tok.Capabilities {
		caps[i] = string(c)
	}
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, tokenResponse{
		AccessToken: p.Access, TokenType: "Bearer", ExpiresIn: int64(p.ExpiresIn / time.Second),
		RefreshToken: p.Refresh, Scope: strings.Join(caps, " "),
	})
}

// Revoke is RFC 7009 revocation: either token of a grant ends the grant.
func (s *Server) Revoke(w http.ResponseWriter, r *http.Request) {
	clientID, ok := s.form(w, r, http.MethodPost)
	if !ok {
		return
	}
	secret := r.PostForm.Get("token")
	if secret == "" {
		writeJSON(w, http.StatusBadRequest, protoError{"invalid_request", "token is required"})
		return
	}
	if err := s.opts.Tokens.RevokeSecret(r.Context(), secret, clientID); err != nil {
		s.serverError(w, "oauth revoke", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}
