package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/config"
)

func TestSecurityHeaders(t *testing.T) {
	tests := []struct {
		name, publicURL, path string
		hsts                  bool
	}{
		{"panel over https", origin, "/", true},
		{"api over https", origin, "/api/v1/server", true},
		{"agent over https", origin, "/d/dev_x/agent/v1/state", true},
		{"panel over http", "http://localhost:8080", "/", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(c *config.Config) { c.PublicURL = tt.publicURL })
			rec := h.browser().do(http.MethodGet, tt.path, nil)
			want := map[string]string{
				"Content-Security-Policy": "frame-ancestors 'none'; base-uri 'self'; object-src 'none'",
				"X-Frame-Options":         "DENY",
				"X-Content-Type-Options":  "nosniff",
				"Referrer-Policy":         "no-referrer",
			}
			for k, v := range want {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			if got := rec.Header().Get("Strict-Transport-Security") != ""; got != tt.hsts {
				t.Errorf("HSTS sent = %v, want %v", got, tt.hsts)
			}
		})
	}
}

func TestCrossOriginWrites(t *testing.T) {
	tests := []struct {
		name, method, path string
		header             map[string]string
		status             int
	}{
		{"same origin", http.MethodPost, "/api/v1/devices", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": origin}, http.StatusCreated},
		{"no browser headers", http.MethodPost, "/api/v1/devices", nil, http.StatusCreated},
		{"sibling subdomain", http.MethodPost, "/api/v1/devices", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://evil.example.dev"}, http.StatusForbidden},
		{"cross site", http.MethodPost, "/api/v1/devices", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"foreign origin, old browser", http.MethodPost, "/api/v1/devices", map[string]string{"Origin": "https://evil.example.dev"}, http.StatusForbidden},
		{"null origin", http.MethodPost, "/api/v1/devices", map[string]string{"Origin": "null"}, http.StatusForbidden},
		{"cross site logout", http.MethodPost, "/api/v1/auth/logout", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"cross site agent input", http.MethodPost, "/d/dev_x/agent/v1/device/input", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"reads stay open", http.MethodGet, "/api/v1/devices", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusOK},
		{"mcp uses bearer tokens", http.MethodPost, "/mcp", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://inspector.example"}, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			b := signedInBrowser(t, h)
			r := httptest.NewRequest(tt.method, "https://molo.example.dev"+tt.path, jsonBody(map[string]any{"name": "Pixel"}))
			r.Header.Set("Content-Type", "application/json")
			for k, v := range tt.header {
				r.Header.Set(k, v)
			}
			for _, c := range b.cookies {
				r.AddCookie(c)
			}
			rec := httptest.NewRecorder()
			h.app.Handler().ServeHTTP(rec, r)
			if rec.Code != tt.status {
				t.Fatalf("got %d, want %d: %s", rec.Code, tt.status, rec.Body)
			}
		})
	}
}

func jsonBody(v any) io.Reader {
	data, _ := json.Marshal(v)
	return bytes.NewReader(data)
}

func TestCredentialChangesSignOutOtherSessions(t *testing.T) {
	tests := []struct {
		name   string
		change func(b *browser) *httptest.ResponseRecorder
	}{
		{"password change", func(b *browser) *httptest.ResponseRecorder {
			return b.do(http.MethodPut, "/api/v1/auth/password", map[string]any{"password": "a brand new password"})
		}},
		{"passkey removal", func(b *browser) *httptest.ResponseRecorder {
			b.expect(b.register(map[string]any{}), http.StatusNoContent)
			keys := decode[Me](b.h.t, b.do(http.MethodGet, "/api/v1/me", nil)).Passkeys
			return b.do(http.MethodDelete, "/api/v1/auth/passkeys/"+keys[0].ID, nil)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			owner := signedInBrowser(t, h)
			thief := h.browser()
			thief.ip = "203.0.113.9"
			thief.expect(thief.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
			owner.expect(tt.change(owner), http.StatusNoContent)
			thief.expect(thief.do(http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized)
			owner.expect(owner.do(http.MethodGet, "/api/v1/me", nil), http.StatusOK)
		})
	}
}

func TestCreatingMcpTokenNeedsRecentSignIn(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	h.now = h.now.Add(6 * time.Minute)
	b.expect(b.do(http.MethodPost, "/api/v1/mcp/tokens", map[string]any{"name": "laptop"}), http.StatusForbidden)
	b.expect(b.do(http.MethodGet, "/api/v1/mcp/tokens", nil), http.StatusOK)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodPost, "/api/v1/mcp/tokens", map[string]any{"name": "laptop"}), http.StatusCreated)
}

func TestLoginRateLimitCoversIPv6Prefix(t *testing.T) {
	tests := []struct {
		name, first, second string
		status              int
	}{
		{"same /64", "2001:db8:1:2::1", "2001:db8:1:2:ffff::9", http.StatusTooManyRequests},
		{"other /64", "2001:db8:1:2::1", "2001:db8:1:3::1", http.StatusUnauthorized},
		{"ipv4 per address", "192.0.2.10", "192.0.2.11", http.StatusUnauthorized},
		{"mapped ipv4 is ipv4", "::ffff:192.0.2.10", "192.0.2.10", http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			signedInBrowser(t, h)
			a, b := h.browser(), h.browser()
			a.ip, b.ip = "["+tt.first+"]", "["+tt.second+"]"
			for range 5 {
				a.expect(a.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), http.StatusUnauthorized)
			}
			b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), tt.status)
		})
	}
}

func TestLoginRateLimitBehindTrustedProxy(t *testing.T) {
	tests := []struct {
		name               string
		remote, xffA, xffB string
		status             int
	}{
		{"clients behind proxy apart", "10.0.0.2", "192.0.2.10", "192.0.2.11", http.StatusUnauthorized},
		{"same client behind proxy", "10.0.0.2", "192.0.2.10", "192.0.2.10", http.StatusTooManyRequests},
		{"forged leftmost entry", "10.0.0.2", "198.51.100.1, 192.0.2.10", "198.51.100.2, 192.0.2.10", http.StatusTooManyRequests},
		{"proxy chain", "10.0.0.2", "192.0.2.10, 10.0.0.9", "192.0.2.11, 10.0.0.9", http.StatusUnauthorized},
		{"untrusted remote ignores header", "203.0.113.5", "192.0.2.10", "192.0.2.11", http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.0/8"} })
			signedInBrowser(t, h)
			a, b := h.browser(), h.browser()
			a.ip, b.ip = tt.remote, tt.remote
			a.xff, b.xff = tt.xffA, tt.xffB
			for range 5 {
				a.expect(a.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), http.StatusUnauthorized)
			}
			b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), tt.status)
		})
	}
}

func TestClientAddr(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	tests := []struct {
		name, remote string
		xff          []string
		want         string
	}{
		{"untrusted remote", "192.0.2.1:4000", []string{"198.51.100.1"}, "192.0.2.1"},
		{"trusted proxy", "10.0.0.2:4000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"trusted proxy without header", "10.0.0.2:4000", nil, "10.0.0.2"},
		{"rightmost untrusted", "10.0.0.2:4000", []string{"203.0.113.9, 198.51.100.1"}, "198.51.100.1"},
		{"skips trusted hops", "10.0.0.2:4000", []string{"198.51.100.1, 10.1.1.1"}, "198.51.100.1"},
		{"repeated headers", "10.0.0.2:4000", []string{"203.0.113.9", "198.51.100.1"}, "198.51.100.1"},
		{"all trusted", "10.0.0.2:4000", []string{"10.0.0.3"}, "10.0.0.3"},
		{"garbage", "10.0.0.2:4000", []string{"not-an-ip"}, "10.0.0.2"},
		{"ipv6 proxy", "[fd00::1]:4000", []string{"2001:db8::7"}, "2001:db8::7"},
		{"mapped client", "10.0.0.2:4000", []string{"::ffff:198.51.100.1"}, "198.51.100.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := clientAddr(r, proxies); got != tt.want {
				t.Fatalf("clientAddr = %q, want %q", got, tt.want)
			}
		})
	}
}
