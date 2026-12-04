package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/oauth"
	"github.com/holtdroid/molo/internal/tokens"
)

func oauthHarness(t *testing.T) (*harness, string) {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	base := "http://localhost:" + port
	h := newHarness(t, func(c *config.Config) { c.PublicURL = base })
	srv.Config.Handler = h.app.Handler()
	srv.Start()
	t.Cleanup(srv.Close)
	return h, base
}

func query(raw string) map[string]string {
	u, _ := url.Parse(raw)
	out := map[string]string{}
	for k, v := range u.Query() {
		out[k] = v[0]
	}
	return out
}

func TestOAuthConnector(t *testing.T) {
	h, base := oauthHarness(t)
	b := signedInBrowser(t, h)
	pixel := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Tablet", "mode": "on-demand"}), http.StatusCreated)

	var seen OAuthRequest
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs: []string{"http://127.0.0.1:43123/callback"}, ClientName: "Test agent",
		}},
		RedirectURL:         "http://127.0.0.1:43123/callback",
		RequestRefreshToken: true,
		AuthorizationCodeFetcher: func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			if !strings.HasPrefix(args.URL, base+oauth.AuthorizePath+"?") {
				t.Errorf("authorize URL %s", args.URL)
			}
			params := query(args.URL)
			rec := b.do(http.MethodGet, "/api/v1/oauth/authorize?"+args.URL[strings.Index(args.URL, "?")+1:], nil)
			b.expect(rec, http.StatusOK)
			seen = decode[OAuthRequest](t, rec)
			rec = b.do(http.MethodPost, "/api/v1/oauth/authorize", map[string]any{
				"request": params, "approve": true, "preset": "viewer", "capabilities": []string{"screen"}, "devices": []string{pixel.ID},
			})
			b.expect(rec, http.StatusOK)
			back := query(decode[OAuthRedirect](t, rec).Redirect)
			return &auth.AuthorizationResult{Code: back["code"], State: back["state"], Iss: back["iss"]}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "t", Version: "1"}, nil)
	sess, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: base + "/mcp", OAuthHandler: handler}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	if seen.Client != "Test agent" || !seen.Loopback || seen.RedirectHost != "127.0.0.1" || !slices.Contains(seen.Requested, tokens.CapInput) {
		t.Fatalf("consent screen saw %+v", seen)
	}
	list, err := sess.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "molo_look") || slices.Contains(names, "molo_do") {
		t.Fatalf("tools = %v", names)
	}
	res, err := sess.CallTool(t.Context(), &sdk.CallToolParams{Name: "molo_look", Arguments: map[string]any{"action": "devices"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if !strings.Contains(text, "Pixel") || strings.Contains(text, "Tablet") {
		t.Fatalf("devices = %s", text)
	}
	grants := decode[[]tokens.Token](t, b.do(http.MethodGet, "/api/v1/mcp/tokens", nil))
	if len(grants) != 1 || grants[0].Kind != "oauth" || grants[0].Name != "Test agent" || !slices.Equal(grants[0].Devices, []string{pixel.ID}) {
		t.Fatalf("tokens = %+v", grants)
	}
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

func (h *harness) form(path string, v url.Values) (int, tokenReply) {
	h.t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(rec, r)
	var out tokenReply
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestOAuthFlow(t *testing.T) {
	h, base := oauthHarness(t)
	b := signedInBrowser(t, h)
	resource := base + "/mcp"

	prm := decode[oauthex.ProtectedResourceMetadata](t, b.do(http.MethodGet, oauth.MetadataPath, nil))
	if prm.Resource != resource || !slices.Equal(prm.AuthorizationServers, []string{base}) {
		t.Fatalf("protected resource metadata = %+v", prm)
	}
	b.expect(b.do(http.MethodGet, oauth.MetadataPath+"/mcp", nil), http.StatusOK)
	rec := b.do(http.MethodGet, oauth.ServerMetaPath, nil)
	asm := decode[oauthex.AuthServerMeta](t, rec)
	if asm.Issuer != base || asm.TokenEndpoint != base+oauth.TokenPath || !slices.Equal(asm.CodeChallengeMethodsSupported, []string{"S256"}) ||
		!asm.AuthorizationResponseIssParameterSupported || strings.Contains(rec.Body.String(), "jwks_uri") {
		t.Fatalf("authorization server metadata = %s", rec.Body)
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initialize))
	w := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), `resource_metadata="`+base+oauth.MetadataPath+`"`) {
		t.Fatalf("mcp without a token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}

	b.expect(b.do(http.MethodPost, oauth.RegisterPath, map[string]any{"redirect_uris": []string{"http://example.dev/cb"}}), http.StatusBadRequest)
	rec = b.do(http.MethodPost, oauth.RegisterPath, map[string]any{"redirect_uris": []string{"https://claude.ai/api/mcp/auth_callback"}, "client_name": "Claude"})
	b.expect(rec, http.StatusCreated)
	clientID := decode[struct {
		ClientID string `json:"client_id"`
	}](t, rec).ClientID

	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	params := func(change map[string]string) map[string]string {
		p := map[string]string{
			"response_type": "code", "client_id": clientID, "redirect_uri": "https://claude.ai/api/mcp/auth_callback",
			"code_challenge": challengeOf(verifier), "code_challenge_method": "S256", "state": "st", "resource": resource, "scope": "screen input offline_access",
		}
		maps.Copy(p, change)
		return p
	}
	check := func(p map[string]string) *httptest.ResponseRecorder {
		v := url.Values{}
		for k, x := range p {
			v.Set(k, x)
		}
		return b.do(http.MethodGet, "/api/v1/oauth/authorize?"+v.Encode(), nil)
	}
	for name, change := range map[string]map[string]string{
		"unknown client":    {"client_id": "mc_nope"},
		"wrong redirect":    {"redirect_uri": "https://evil.example.dev/cb"},
		"resource mismatch": {"resource": "https://other.example.dev/mcp"},
		"no PKCE":           {"code_challenge": ""},
		"plain PKCE":        {"code_challenge_method": "plain"},
		"implicit":          {"response_type": "token"},
	} {
		if rec := check(params(change)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	req := decode[OAuthRequest](t, check(params(nil)))
	if req.Client != "Claude" || req.Loopback || !slices.Equal(req.Requested, []tokens.Capability{tokens.CapScreen, tokens.CapInput}) {
		t.Fatalf("request = %+v", req)
	}

	approve := func(p map[string]string, extra map[string]any) *httptest.ResponseRecorder {
		body := map[string]any{"request": p, "approve": true, "preset": "assistant", "capabilities": []string{"screen", "input"}}
		maps.Copy(body, extra)
		return b.do(http.MethodPost, "/api/v1/oauth/authorize", body)
	}
	b.expect(approve(params(nil), map[string]any{"preset": "viewer"}), http.StatusUnprocessableEntity)
	b.expect(approve(params(nil), map[string]any{"devices": []string{"nope"}}), http.StatusUnprocessableEntity)
	anon := h.browser()
	anon.expect(anon.do(http.MethodPost, "/api/v1/oauth/authorize", map[string]any{"request": params(nil), "approve": true, "preset": "viewer", "capabilities": []string{"screen"}}), http.StatusUnauthorized)

	denied := query(decode[OAuthRedirect](t, b.do(http.MethodPost, "/api/v1/oauth/authorize", map[string]any{"request": params(nil), "approve": false})).Redirect)
	if denied["error"] != "access_denied" || denied["state"] != "st" || denied["iss"] != base {
		t.Fatalf("denied = %v", denied)
	}

	code := func() string {
		rec := approve(params(nil), nil)
		b.expect(rec, http.StatusOK)
		to := decode[OAuthRedirect](t, rec).Redirect
		back := query(to)
		if !strings.HasPrefix(to, "https://claude.ai/api/mcp/auth_callback?") || back["state"] != "st" || back["iss"] != base || back["code"] == "" {
			t.Fatalf("redirect = %s", to)
		}
		return back["code"]
	}
	exchange := func(c string, change map[string]string) (int, tokenReply) {
		v := url.Values{
			"grant_type": {"authorization_code"}, "code": {c}, "client_id": {clientID}, "code_verifier": {verifier},
			"redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}, "resource": {resource},
		}
		for k, x := range change {
			v.Set(k, x)
		}
		return h.form(oauth.TokenPath, v)
	}

	first := code()
	for name, tc := range map[string]struct {
		change map[string]string
		err    string
	}{
		"wrong verifier":    {map[string]string{"code_verifier": strings.Repeat("a", 43)}, "invalid_grant"},
		"wrong redirect":    {map[string]string{"redirect_uri": "https://claude.ai/other"}, "invalid_grant"},
		"resource mismatch": {map[string]string{"resource": "https://other.example.dev/mcp"}, "invalid_target"},
		"unknown client":    {map[string]string{"client_id": "mc_nope"}, "invalid_client"},
		"unknown code":      {map[string]string{"code": "nope"}, "invalid_grant"},
	} {
		if status, out := exchange(first, tc.change); status == http.StatusOK || out.Error != tc.err {
			t.Errorf("%s: %d %+v", name, status, out)
		}
	}
	status, tok := exchange(first, nil)
	if status != http.StatusOK || !strings.HasPrefix(tok.AccessToken, tokens.AccessPrefix) || tok.ExpiresIn != 3600 || tok.Scope != "screen input" {
		t.Fatalf("exchange: %d %+v", status, tok)
	}
	if code := h.mcpStatus(tok.AccessToken); code != http.StatusOK {
		t.Fatalf("mcp with an access token: %d", code)
	}
	if status, out := exchange(first, nil); status != http.StatusBadRequest || out.Error != "invalid_grant" {
		t.Fatalf("reused code: %d %+v", status, out)
	}
	if code := h.mcpStatus(tok.AccessToken); code != http.StatusUnauthorized {
		t.Fatalf("a reused code left its grant alive: %d", code)
	}

	late := code()
	h.setClock(h.clock().Add(oauth.CodeTTL + time.Second))
	if status, out := exchange(late, nil); status != http.StatusBadRequest || out.Error != "invalid_grant" {
		t.Fatalf("expired code: %d %+v", status, out)
	}
	b.expect(approve(params(nil), nil), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)

	_, tok = exchange(code(), nil)
	h.setClock(h.clock().Add(tokens.AccessTTL))
	if code := h.mcpStatus(tok.AccessToken); code != http.StatusUnauthorized {
		t.Fatalf("expired access token: %d", code)
	}
	refresh := func(secret string) (int, tokenReply) {
		return h.form(oauth.TokenPath, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {secret}, "client_id": {clientID}, "resource": {resource}})
	}
	status, next := refresh(tok.RefreshToken)
	if status != http.StatusOK || next.RefreshToken == tok.RefreshToken || h.mcpStatus(next.AccessToken) != http.StatusOK {
		t.Fatalf("refresh: %d %+v", status, next)
	}
	status, newest := refresh(next.RefreshToken)
	if status != http.StatusOK {
		t.Fatalf("second refresh: %d %+v", status, newest)
	}
	if status, out := refresh(next.RefreshToken); status != http.StatusBadRequest || out.Error != "invalid_grant" {
		t.Fatalf("reused refresh token: %d %+v", status, out)
	}
	if code := h.mcpStatus(newest.AccessToken); code != http.StatusUnauthorized {
		t.Fatalf("refresh token reuse left the grant alive: %d", code)
	}

	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	_, tok = exchange(code(), nil)
	if status, _ := h.form(oauth.RevokePath, url.Values{"token": {tok.RefreshToken}, "client_id": {clientID}}); status != http.StatusOK {
		t.Fatalf("revoke: %d", status)
	}
	if code := h.mcpStatus(tok.AccessToken); code != http.StatusUnauthorized {
		t.Fatalf("revoked grant: %d", code)
	}

	_, tok = exchange(code(), nil)
	grants := decode[[]tokens.Token](t, b.do(http.MethodGet, "/api/v1/mcp/tokens", nil))
	if len(grants) != 1 || grants[0].Kind != "oauth" || grants[0].Client != clientID {
		t.Fatalf("tokens = %+v", grants)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/mcp/tokens/"+grants[0].ID, nil), http.StatusNoContent)
	if code := h.mcpStatus(tok.AccessToken); code != http.StatusUnauthorized {
		t.Fatalf("revoked in settings: %d", code)
	}
	if status, out := refresh(tok.RefreshToken); status != http.StatusBadRequest || out.Error != "invalid_grant" {
		t.Fatalf("refresh after revoke: %d %+v", status, out)
	}

	rec = approve(params(map[string]string{"redirect_uri": ""}), nil)
	b.expect(rec, http.StatusOK)
	bare := query(decode[OAuthRedirect](t, rec).Redirect)["code"]
	status, tok = exchange(bare, map[string]string{"redirect_uri": ""})
	if status != http.StatusOK {
		t.Fatalf("exchange without redirect_uri after a request without one: %d %+v", status, tok)
	}
	if status, _ := h.form(oauth.RevokePath, url.Values{"token": {tok.AccessToken}, "client_id": {clientID}}); status != http.StatusOK {
		t.Fatalf("revoke: %d", status)
	}

	h.setClock(h.clock().Add(oauth.ClientIdleTTL + time.Hour))
	if err := h.app.opts.OAuth.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.expect(check(params(nil)), http.StatusBadRequest)
}
