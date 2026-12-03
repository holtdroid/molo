package server

import (
	"crypto/tls"
	"net/http"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/holtdroid/molo/internal/config"
)

// HTTPServers are the servers for cfg: plain HTTP on listen, or with autocert
// ACME HTTP-01 and a redirect to publicUrl on listen plus HTTPS on
// tls.listen.
func HTTPServers(cfg config.Config, h http.Handler) []*http.Server {
	plain := &http.Server{Addr: cfg.Listen, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	if !cfg.Autocert() {
		return []*http.Server{plain}
	}
	m := AutocertManager(cfg.TLS.Autocert)
	plain.Handler = m.HTTPHandler(redirect(originOf(cfg.PublicURL)))
	tc := m.TLSConfig()
	tc.MinVersion = tls.VersionTLS12
	secure := &http.Server{Addr: cfg.TLS.Listen, Handler: h, TLSConfig: tc, ReadHeaderTimeout: 10 * time.Second}
	return []*http.Server{plain, secure}
}

func AutocertManager(a config.Autocert) *autocert.Manager {
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(a.CacheDir),
		HostPolicy: autocert.HostWhitelist(a.Domains...),
		Email:      a.Email,
	}
	if a.DirectoryURL != "" {
		m.Client = &acme.Client{DirectoryURL: a.DirectoryURL}
	}
	return m
}

func redirect(origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, origin+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}
