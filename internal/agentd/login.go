package agentd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	loginReadyWait = 20 * time.Second
	loginCodeWait  = 30 * time.Second
	loginMaxAge    = 16 * time.Minute
)

type loginProc struct {
	info     SignIn
	stdin    io.WriteCloser
	cancel   context.CancelFunc
	canceled bool
	ready    chan struct{}
	done     chan struct{}
}

func (s *Server) realCLI(w http.ResponseWriter, r *http.Request) cli {
	name := r.PathValue("name")
	c, ok := s.clis[name]
	switch {
	case !ok && s.isBackend(name):
		writeErr(w, http.StatusBadRequest, CodeInvalid, "the fake backend has no install or sign-in")
		return nil
	case !ok:
		writeErr(w, http.StatusNotFound, CodeNotFound, "unknown backend")
		return nil
	}
	return c
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	c := s.realCLI(w, r)
	if c == nil {
		return
	}
	name := c.name()
	if !s.installed(name) {
		writeErr(w, http.StatusBadRequest, CodeInvalid, name+" is not installed")
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, loginMaxAge)
	now := s.cfg.Now().UTC()
	lp := &loginProc{
		info:   SignIn{StartedAt: now, ExpiresAt: now.Add(10 * time.Minute)},
		cancel: cancel,
		ready:  make(chan struct{}),
		done:   make(chan struct{}),
	}
	argv := c.loginCmd(s.bin(name))
	cmd, reap := s.command(ctx, argv[0], argv[1:]...)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	stdin, err := cmd.StdinPipe()
	if err == nil {
		lp.stdin = stdin
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		writeErr(w, http.StatusInternalServerError, CodeFailed, "start sign-in: "+err.Error())
		return
	}
	s.mu.Lock()
	if old := s.logins[name]; old != nil {
		old.canceled = true
		old.cancel()
	}
	s.logins[name] = lp
	s.mu.Unlock()
	s.log.Info("login started", "backend", name)

	var once sync.Once
	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			s.mu.Lock()
			ok := c.loginLine(sc.Text(), &lp.info)
			s.mu.Unlock()
			if ok {
				once.Do(func() { close(lp.ready) })
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()
	go func() {
		defer s.wg.Done()
		defer cancel()
		err := cmd.Wait()
		reap()
		_ = pw.Close()
		s.mu.Lock()
		lp.info.Done = true
		if err != nil && !lp.canceled {
			lp.info.Error = "sign-in ended: " + err.Error()
		}
		if err == nil && name == BackendAgy {
			s.known[name] = true
		}
		delete(s.cache, name)
		s.mu.Unlock()
		s.log.Info("login ended", "backend", name, "ok", err == nil)
		close(lp.done)
	}()

	timer := time.NewTimer(loginReadyWait)
	defer timer.Stop()
	select {
	case <-lp.ready:
	case <-lp.done:
	case <-timer.C:
		s.mu.Lock()
		lp.canceled = true
		lp.info.Error = "the CLI printed no sign-in URL in 20 s"
		s.mu.Unlock()
		cancel()
	case <-r.Context().Done():
		return
	}
	writeJSON(w, http.StatusOK, s.backend(r.Context(), name, isDone(lp.done)))
}

func isDone(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (s *Server) loginCode(w http.ResponseWriter, r *http.Request) {
	c := s.realCLI(w, r)
	if c == nil {
		return
	}
	name := c.name()
	var in CodeInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, CodeInvalid, "bad JSON")
		return
	}
	code := strings.TrimSpace(in.Code)
	if code == "" || len(code) > 4096 || strings.ContainsAny(code, "\r\n") {
		writeErr(w, http.StatusBadRequest, CodeInvalid, "the code must be one non-empty line")
		return
	}
	s.mu.Lock()
	lp := s.logins[name]
	pending := lp != nil && !lp.info.Done && lp.info.NeedsCode
	s.mu.Unlock()
	if !pending {
		writeErr(w, http.StatusBadRequest, CodeInvalid, "no sign-in is waiting for a code")
		return
	}
	if _, err := io.WriteString(lp.stdin, code+"\n"); err != nil {
		writeErr(w, http.StatusConflict, CodeFailed, "the sign-in process is gone")
		return
	}
	s.log.Info("login code sent", "backend", name)
	timer := time.NewTimer(loginCodeWait)
	defer timer.Stop()
	select {
	case <-lp.done:
	case <-timer.C:
		b := s.backend(r.Context(), name, false)
		b.Error = "the CLI did not finish the sign-in in 30 s"
		writeJSON(w, http.StatusOK, b)
		return
	case <-r.Context().Done():
		return
	}
	writeJSON(w, http.StatusOK, s.backend(r.Context(), name, true))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c := s.realCLI(w, r)
	if c == nil {
		return
	}
	name := c.name()
	s.mu.Lock()
	lp := s.logins[name]
	delete(s.logins, name)
	if lp != nil {
		lp.canceled = true
		lp.cancel()
	}
	s.mu.Unlock()
	if lp != nil {
		select {
		case <-lp.done:
		case <-time.After(s.cfg.KillAfter + time.Second):
		}
	}
	args := c.logoutArgs()
	if args == nil {
		writeErr(w, http.StatusBadRequest, CodeInvalid,
			name+" has no logout command: delete the molo-agent-home volume or run /logout in the "+name+" TUI")
		return
	}
	if !s.installed(name) {
		writeErr(w, http.StatusBadRequest, CodeInvalid, name+" is not installed")
		return
	}
	out, code, err := s.runner(name)(r.Context(), args...)
	if err == nil && code != 0 {
		err = errors.New(firstLine(stripANSI(out)))
	}
	s.forget(name)
	b := s.backend(r.Context(), name, true)
	if err != nil {
		b.Error = "logout failed: " + err.Error()
	}
	s.log.Info("logout", "backend", name, "ok", err == nil)
	writeJSON(w, http.StatusOK, b)
}
