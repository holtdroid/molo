package oauth

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func TestCheckRedirectURI(t *testing.T) {
	tests := []struct {
		uri string
		ok  bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", true},
		{"https://chatgpt.com/connector_platform_oauth_redirect", true},
		{"http://127.0.0.1:3118/callback", true},
		{"http://localhost/callback", true},
		{"http://[::1]:9000/cb", true},
		{"http://example.dev/callback", false},
		{"cursor://anysphere.cursor-retrieval/oauth/callback", false},
		{"javascript:alert(1)", false},
		{"https://example.dev/cb#frag", false},
		{"https://user@example.dev/cb", false},
		{"/relative", false},
	}
	for _, tt := range tests {
		if err := checkRedirectURI(tt.uri); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v", tt.uri, err)
		}
	}
}

func TestRedirectMatches(t *testing.T) {
	tests := []struct {
		registered, got string
		ok              bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback", true},
		{"https://claude.ai/api/mcp/auth_callback", "https://claude.ai/api/mcp/auth_callback/", false},
		{"https://claude.ai/cb", "https://claude.ai:8443/cb", false},
		{"http://localhost/callback", "http://localhost:3118/callback", true},
		{"http://127.0.0.1/callback", "http://127.0.0.1:50000/callback", true},
		{"http://127.0.0.1/callback", "http://localhost:50000/callback", false},
		{"http://127.0.0.1/callback", "http://127.0.0.1:50000/other", false},
		{"http://127.0.0.1/callback", "https://127.0.0.1:50000/callback", false},
	}
	for _, tt := range tests {
		if got := redirectMatches(tt.registered, tt.got); got != tt.ok {
			t.Errorf("%s vs %s = %v", tt.registered, tt.got, got)
		}
	}
}

func TestVerifierMatches(t *testing.T) {
	const verifier, challenge = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	tests := []struct {
		name, verifier string
		ok             bool
	}{
		{"RFC 7636 appendix B", verifier, true},
		{"other verifier", "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXA", false},
		{"too short", "abc", false},
		{"bad characters", verifier[:42] + "+", false},
	}
	for _, tt := range tests {
		if got := verifierMatches(tt.verifier, challenge); got != tt.ok {
			t.Errorf("%s = %v", tt.name, got)
		}
	}
}

func TestCheckRegistration(t *testing.T) {
	tests := []struct {
		name string
		meta oauthex.ClientRegistrationMetadata
		code string
	}{
		{"claude", oauthex.ClientRegistrationMetadata{RedirectURIs: []string{"https://claude.ai/api/mcp/auth_callback"}, ClientName: "Claude"}, ""},
		{"no redirect", oauthex.ClientRegistrationMetadata{}, "invalid_redirect_uri"},
		{"plain http", oauthex.ClientRegistrationMetadata{RedirectURIs: []string{"http://example.dev/cb"}}, "invalid_redirect_uri"},
		{"confidential", oauthex.ClientRegistrationMetadata{RedirectURIs: []string{"https://a.example.dev/cb"}, TokenEndpointAuthMethod: "client_secret_basic"}, "invalid_client_metadata"},
		{"client credentials", oauthex.ClientRegistrationMetadata{RedirectURIs: []string{"https://a.example.dev/cb"}, GrantTypes: []string{"client_credentials"}}, "invalid_client_metadata"},
		{"implicit", oauthex.ClientRegistrationMetadata{RedirectURIs: []string{"https://a.example.dev/cb"}, ResponseTypes: []string{"token"}}, "invalid_client_metadata"},
	}
	for _, tt := range tests {
		err := checkRegistration(&tt.meta)
		switch {
		case tt.code == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.code != "" && (err == nil || err.Code != tt.code):
			t.Errorf("%s: err = %v, want %s", tt.name, err, tt.code)
		}
	}
}
