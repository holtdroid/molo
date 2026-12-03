package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"golang.org/x/crypto/acme/autocert"

	"github.com/holtdroid/molo/internal/config"
)

func autocertConfig(t *testing.T) config.Config {
	return config.Config{
		Listen: ":8080", PublicURL: "https://molo.example.com",
		TLS: config.TLS{Listen: ":8443", Autocert: config.Autocert{
			Domains: []string{"molo.example.com"}, CacheDir: t.TempDir(), Email: "owner@example.com",
		}},
	}
}

func TestHTTPServersPlain(t *testing.T) {
	h := http.NotFoundHandler()
	srvs := HTTPServers(config.Config{Listen: ":9000", PublicURL: "https://molo.example.com"}, h)
	if len(srvs) != 1 || srvs[0].Addr != ":9000" || srvs[0].TLSConfig != nil {
		t.Fatalf("%+v", srvs)
	}
}

func TestHTTPServersAutocertRedirect(t *testing.T) {
	app := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	srvs := HTTPServers(autocertConfig(t), app)
	if len(srvs) != 2 || srvs[0].Addr != ":8080" || srvs[1].Addr != ":8443" || srvs[0].TLSConfig != nil || srvs[1].TLSConfig == nil {
		t.Fatalf("%+v", srvs)
	}
	tests := []struct {
		name, method, host, path string
		status                   int
		location                 string
	}{
		{"page", http.MethodGet, "molo.example.com", "/devices?x=1", http.StatusPermanentRedirect, "https://molo.example.com/devices?x=1"},
		{"post keeps method", http.MethodPost, "molo.example.com", "/api/v1/auth/login", http.StatusPermanentRedirect, "https://molo.example.com/api/v1/auth/login"},
		{"foreign host goes to publicUrl", http.MethodGet, "evil.example.com", "/x", http.StatusPermanentRedirect, "https://molo.example.com/x"},
		{"challenge for our domain", http.MethodGet, "molo.example.com", "/.well-known/acme-challenge/token", http.StatusNotFound, ""},
		{"challenge for another host", http.MethodGet, "evil.example.com", "/.well-known/acme-challenge/token", http.StatusForbidden, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "http://"+tt.host+tt.path, nil)
			rec := httptest.NewRecorder()
			srvs[0].Handler.ServeHTTP(rec, r)
			if rec.Code != tt.status || rec.Header().Get("Location") != tt.location {
				t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
			}
		})
	}
	rec := httptest.NewRecorder()
	srvs[1].Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("https serves %d", rec.Code)
	}
}

func TestHTTPServersAutocertTLS(t *testing.T) {
	tc := HTTPServers(autocertConfig(t), http.NotFoundHandler())[1].TLSConfig
	if tc.MinVersion != tls.VersionTLS12 || !slices.Contains(tc.NextProtos, "acme-tls/1") || !slices.Contains(tc.NextProtos, "h2") {
		t.Fatalf("%+v", tc)
	}
	for _, name := range []string{"", "evil.example.com"} {
		if _, err := tc.GetCertificate(&tls.ClientHelloInfo{ServerName: name}); err == nil {
			t.Fatalf("certificate for %q", name)
		}
	}
}

func TestAutocertManager(t *testing.T) {
	a := autocertConfig(t).TLS.Autocert
	m := AutocertManager(a)
	if m.Email != "owner@example.com" || m.Client != nil || m.Cache != autocert.DirCache(a.CacheDir) {
		t.Fatalf("%+v", m)
	}
	if err := m.HostPolicy(t.Context(), "molo.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := m.HostPolicy(t.Context(), "other.example.com"); err == nil {
		t.Fatal("other host allowed")
	}
	a.DirectoryURL = "https://acme-staging.example.com/directory"
	if m := AutocertManager(a); m.Client == nil || m.Client.DirectoryURL != a.DirectoryURL {
		t.Fatalf("%+v", m.Client)
	}
}
