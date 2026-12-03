package server

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/holtdroid/holtdroid/agentproxy"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/proxy"
)

func (s *Server) registerAgent(mux *http.ServeMux) {
	mux.HandleFunc("/d/{id}/agent/", s.serveAgent)
}

func (s *Server) serveAgent(w http.ResponseWriter, r *http.Request) {
	if _, err := s.opts.Owner.Authenticate(r.Context(), request(r.Context()).cookie); err != nil {
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	if o := r.Header.Get("Origin"); o != "" && s.opts.Origin != "" && o != s.opts.Origin {
		http.Error(w, "cross-origin agent calls are not allowed", http.StatusForbidden)
		return
	}
	id := r.PathValue("id")
	prefix := devices.AgentPath(id)
	if err := proxy.Allow(proxy.Panel, r.Method, agentproxy.Rel(r.URL.Path, prefix)); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	raw, err := s.opts.Devices.AgentURL(r.Context(), id)
	switch {
	case errors.Is(err, devices.ErrNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, devices.ErrNotRunning):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		s.opts.Logger.Warn("agent url", "device", id, "err", err)
		http.Error(w, "the provider is unavailable", http.StatusBadGateway)
		return
	}
	target, err := url.Parse(raw)
	if err != nil {
		http.Error(w, "the provider reported a bad agent url", http.StatusBadGateway)
		return
	}
	defer s.opts.Devices.Hold(id)()
	proxy.Agent(w, r, target, prefix, proxy.Panel, s.opts.Logger)
}
