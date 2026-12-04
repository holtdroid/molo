package agentd

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const installTimeout = 15 * time.Minute

func (s *Server) install(w http.ResponseWriter, r *http.Request) {
	c := s.realCLI(w, r)
	if c == nil {
		return
	}
	name := c.name()
	s.mu.Lock()
	switch {
	case s.running[name] != "":
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, CodeBusy, name+" runs a task")
		return
	case s.installing[name]:
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, CodeBusy, name+" is already installing")
		return
	}
	s.installing[name] = true
	delete(s.installErr, name)
	s.wg.Add(1)
	s.mu.Unlock()
	go s.runInstall(c)
	writeJSON(w, http.StatusAccepted, s.backend(r.Context(), name, false))
}

func (s *Server) runInstall(c cli) {
	defer s.wg.Done()
	name := c.name()
	ctx, cancel := context.WithTimeout(s.ctx, installTimeout)
	defer cancel()
	start := time.Now()
	s.log.Info("install started", "backend", name)
	cmd, reap := s.command(ctx, "bash", "-c", c.installScript())
	out, err := cmd.CombinedOutput()
	reap()
	s.mu.Lock()
	s.installing[name] = false
	delete(s.cache, name)
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stripANSI(string(out))), "\n")
		s.installErr[name] = clip("install failed: "+err.Error()+"\n"+strings.Join(lines[max(0, len(lines)-5):], "\n"), 1024)
	}
	s.mu.Unlock()
	s.log.Info("install ended", "backend", name, "ok", err == nil, "duration_ms", time.Since(start).Milliseconds())
}
