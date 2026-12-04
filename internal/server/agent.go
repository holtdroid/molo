package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/holtdroid/holtdroid/agentproxy"
	"github.com/holtdroid/holtdroid/contract"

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
	rel := agentproxy.Rel(r.URL.Path, prefix)
	if err := proxy.Allow(proxy.Panel, r.Method, rel); err != nil {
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
	if rel == proxy.ScreenStream {
		defer s.opts.Devices.Watch(id)()
		s.wakeScreen(r.Context(), id, raw)
	} else {
		defer s.opts.Devices.Hold(id)()
	}
	proxy.Agent(w, r, target, prefix, proxy.Panel, s.opts.Logger)
}

func (s *Server) wakeScreen(ctx context.Context, id, agentURL string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := contract.NewAgentClient(agentURL, s.opts.AgentHTTP).DeviceAction(ctx, contract.DeviceUnlock); err != nil {
		s.opts.Logger.Warn("screen did not turn on for the panel", "device", id, "err", err)
	}
}
