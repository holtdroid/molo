// Package oauth is Molo's OAuth 2.1 authorization server for the MCP
// endpoint: protected resource and authorization server metadata, dynamic
// client registration, the authorization code flow with PKCE and resource
// indicators, refresh and revocation. Grants are MCP tokens (internal/tokens).
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

const (
	MetadataPath     = "/.well-known/oauth-protected-resource"
	ServerMetaPath   = "/.well-known/oauth-authorization-server"
	AuthorizePath    = "/oauth/authorize"
	TokenPath        = "/oauth/token"
	RegisterPath     = "/oauth/register"
	RevokePath       = "/oauth/revoke"
	CodeTTL          = 5 * time.Minute
	MaxClients       = 100
	ClientIdleTTL    = 7 * 24 * time.Hour
	maxRedirectURIs  = 10
	maxURILen        = 2000
	maxClientNameLen = 64
	maxBody          = 64 << 10
	offlineAccess    = "offline_access"
)

var (
	ErrUnknownClient = errors.New("oauth: unknown client")
	ErrBadRedirect   = errors.New("oauth: redirect_uri is not registered for this client")
)

type Options struct {
	DB       *db.DB
	Tokens   *tokens.Store
	Origin   string
	MCPPath  string
	Now      func() time.Time
	Logger   *slog.Logger
	Resource string
}

type Server struct {
	opts Options
}

func New(opts Options) *Server {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Resource == "" {
		opts.Resource = opts.Origin + opts.MCPPath
	}
	return &Server{opts: opts}
}

func (s *Server) Issuer() string   { return s.opts.Origin }
func (s *Server) Resource() string { return s.opts.Resource }

func (s *Server) MetadataURL() string { return s.opts.Origin + MetadataPath }

func scopes() []string {
	var out []string
	for _, c := range tokens.PresetAssistant.Capabilities() {
		out = append(out, string(c))
	}
	return out
}

func (s *Server) ResourceMetadata() *oauthex.ProtectedResourceMetadata {
	return &oauthex.ProtectedResourceMetadata{
		Resource:               s.opts.Resource,
		AuthorizationServers:   []string{s.opts.Origin},
		ScopesSupported:        scopes(),
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Molo",
	}
}

func (s *Server) ServerMetadata(w http.ResponseWriter, r *http.Request) {
	if cors(w, r, http.MethodGet) {
		return
	}
	meta := oauthex.AuthServerMeta{
		Issuer:                                     s.opts.Origin,
		AuthorizationEndpoint:                      s.opts.Origin + AuthorizePath,
		TokenEndpoint:                              s.opts.Origin + TokenPath,
		RegistrationEndpoint:                       s.opts.Origin + RegisterPath,
		RevocationEndpoint:                         s.opts.Origin + RevokePath,
		ScopesSupported:                            append(scopes(), offlineAccess),
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        []string{"authorization_code", "refresh_token"},
		TokenEndpointAuthMethodsSupported:          []string{"none"},
		RevocationEndpointAuthMethodsSupported:     []string{"none"},
		CodeChallengeMethodsSupported:              []string{"S256"},
		AuthorizationResponseIssParameterSupported: true,
	}
	raw, _ := json.Marshal(meta)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	for k, v := range out {
		if v == "" {
			delete(out, k)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// cors answers a preflight and reports whether it did; the endpoints it
// guards carry no cookies, so any origin may call them.
func cors(w http.ResponseWriter, r *http.Request, method string) bool {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
	h.Set("Access-Control-Allow-Methods", method+", OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	if r.Method != method {
		h.Set("Allow", method+", OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, protoError{"invalid_request", "use " + method})
		return true
	}
	return false
}

type protoError struct {
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// Register is RFC 7591 dynamic client registration for public clients.
func (s *Server) Register(w http.ResponseWriter, r *http.Request) {
	if cors(w, r, http.MethodPost) {
		return
	}
	var meta oauthex.ClientRegistrationMetadata
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&meta); err != nil {
		writeJSON(w, http.StatusBadRequest, protoError{"invalid_client_metadata", "the body is not client metadata JSON"})
		return
	}
	if err := checkRegistration(&meta); err != nil {
		writeJSON(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()
	if err := s.makeRoom(ctx); err != nil {
		s.opts.Logger.Error("oauth client prune", "err", err)
		writeJSON(w, http.StatusInternalServerError, protoError{"server_error", ""})
		return
	}
	id := "mc_" + randomString()[:24]
	uris, _ := json.Marshal(meta.RedirectURIs)
	now := s.opts.Now().UTC()
	if err := s.opts.DB.CreateOAuthClient(ctx, db.CreateOAuthClientParams{ID: id, Name: meta.ClientName, RedirectUris: string(uris), CreatedAt: now, UsedAt: now}); err != nil {
		s.opts.Logger.Error("oauth client register", "err", err)
		writeJSON(w, http.StatusInternalServerError, protoError{"server_error", ""})
		return
	}
	s.opts.Logger.Info("oauth client registered", "client", id, "name", meta.ClientName)
	writeJSON(w, http.StatusCreated, &oauthex.ClientRegistrationResponse{
		ClientRegistrationMetadata: meta, ClientID: id, ClientIDIssuedAt: now,
	})
}

func checkRegistration(m *oauthex.ClientRegistrationMetadata) *protoError {
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirectURIs {
		return &protoError{"invalid_redirect_uri", fmt.Sprintf("give 1 to %d redirect_uris", maxRedirectURIs)}
	}
	for _, u := range m.RedirectURIs {
		if err := checkRedirectURI(u); err != nil {
			return &protoError{"invalid_redirect_uri", err.Error()}
		}
	}
	if m.TokenEndpointAuthMethod == "" {
		m.TokenEndpointAuthMethod = "none"
	}
	if m.TokenEndpointAuthMethod != "none" {
		return &protoError{"invalid_client_metadata", "only public clients: token_endpoint_auth_method none"}
	}
	if len(m.GrantTypes) == 0 {
		m.GrantTypes = []string{"authorization_code", "refresh_token"}
	}
	for _, g := range m.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return &protoError{"invalid_client_metadata", "grant_types: authorization_code and refresh_token only"}
		}
	}
	if len(m.ResponseTypes) == 0 {
		m.ResponseTypes = []string{"code"}
	}
	if !slices.Equal(m.ResponseTypes, []string{"code"}) {
		return &protoError{"invalid_client_metadata", "response_types: code only"}
	}
	name := strings.Join(strings.Fields(m.ClientName), " ")
	if utf8.RuneCountInString(name) > maxClientNameLen {
		name = string([]rune(name)[:maxClientNameLen])
	}
	if name == "" {
		name = "MCP client"
	}
	m.ClientName = name
	m.JWKS, m.JWKSURI, m.SoftwareStatement = "", "", ""
	return nil
}

// checkRedirectURI allows https URLs and http on a loopback address.
func checkRedirectURI(raw string) error {
	if len(raw) > maxURILen {
		return errors.New("a redirect_uri is too long")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%q is not an absolute URL without a fragment", raw)
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && loopback(u.Hostname()):
		return nil
	}
	return fmt.Errorf("%q must be https, or http on 127.0.0.1, [::1] or localhost", raw)
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// redirectMatches compares exactly, except that a loopback redirect may use
// any port (RFC 8252 §7.3).
func redirectMatches(registered, got string) bool {
	if registered == got {
		return true
	}
	a, err1 := url.Parse(registered)
	b, err2 := url.Parse(got)
	if err1 != nil || err2 != nil || a.Scheme != "http" || b.Scheme != "http" || !loopback(a.Hostname()) {
		return false
	}
	return a.Hostname() == b.Hostname() && a.EscapedPath() == b.EscapedPath() && a.RawQuery == b.RawQuery && b.Fragment == "" && b.User == nil
}

func (s *Server) makeRoom(ctx context.Context) error {
	if _, err := s.opts.DB.DeleteIdleOAuthClients(ctx, s.opts.Now().UTC().Add(-ClientIdleTTL)); err != nil {
		return err
	}
	n, err := s.opts.DB.CountOAuthClients(ctx)
	if err != nil {
		return err
	}
	for ; n >= MaxClients; n-- {
		gone, err := s.opts.DB.DeleteOldestIdleOAuthClient(ctx)
		if err != nil || gone == 0 {
			return err
		}
	}
	return nil
}

// Prune drops expired codes and tokens, lapsed grants and clients unused
// for a week that hold no grant.
func (s *Server) Prune(ctx context.Context) error {
	now := s.opts.Now().UTC()
	if err := s.opts.DB.DeleteExpiredOAuthCodes(ctx, now); err != nil {
		return err
	}
	if _, err := s.opts.Tokens.PruneGrants(ctx); err != nil {
		return err
	}
	_, err := s.opts.DB.DeleteIdleOAuthClients(ctx, now.Add(-ClientIdleTTL))
	return err
}

type Client struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirectUris"`
}

func (s *Server) client(ctx context.Context, id string) (Client, error) {
	row, err := s.opts.DB.GetOAuthClient(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Client{}, ErrUnknownClient
	}
	if err != nil {
		return Client{}, err
	}
	c := Client{ID: row.ID, Name: row.Name}
	if err := json.Unmarshal([]byte(row.RedirectUris), &c.RedirectURIs); err != nil {
		return Client{}, err
	}
	return c, nil
}

func verifierMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, r := range verifier {
		ok := r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)
		if !ok {
			return false
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}
