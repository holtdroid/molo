package agentd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTimeout = 300
	maxTimeout     = 1800
)

type task struct {
	state    TaskState
	cancel   context.CancelFunc
	canceled bool
	changed  chan struct{}
	ended    time.Time
}

var (
	idRe    = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,63}$`)
	toolRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	modelRe = regexp.MustCompile(`^[A-Za-z0-9._:/@\[\]-]{1,100}$`)
)

func (s *Server) validate(req *TaskRequest) error {
	if req.ID == "" {
		req.ID = rand.Text()
	} else if !idRe.MatchString(req.ID) {
		return errors.New("id: letters, digits, _ . - only, up to 64")
	}
	if !s.isBackend(req.Backend) {
		return fmt.Errorf("unknown backend %q", req.Backend)
	}
	if !s.installed(req.Backend) {
		return fmt.Errorf("%s is not installed", req.Backend)
	}
	if req.Mode == "" {
		req.Mode = ModeAnswer
	}
	switch req.Mode {
	case ModeAnswer:
		req.MCP, req.Tools = nil, nil
	case ModeAct:
		if req.MCP == nil || req.MCP.Token == "" {
			return errors.New("act mode needs mcp.url and mcp.token")
		}
		if u, err := url.Parse(req.MCP.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("mcp.url must be an http(s) URL")
		}
	default:
		return fmt.Errorf("unknown mode %q", req.Mode)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return errors.New("prompt is empty")
	}
	if len(req.Prompt)+len(req.System) > maxPrompt {
		return fmt.Errorf("prompt and system together exceed %d bytes", maxPrompt)
	}
	if len(req.Schema) > 0 {
		var obj map[string]any
		if json.Unmarshal(req.Schema, &obj) != nil {
			return errors.New("schema must be a JSON object")
		}
		req.Schema, _ = json.Marshal(obj)
	}
	for _, t := range req.Tools {
		if !toolRe.MatchString(t) {
			return fmt.Errorf("bad tool name %q", t)
		}
	}
	if req.Model != "" && !modelRe.MatchString(req.Model) {
		return errors.New("bad model name")
	}
	if req.MaxTurns < 0 || req.MaxBudgetUSD < 0 {
		return errors.New("maxTurns and maxBudgetUsd must not be negative")
	}
	switch {
	case req.TimeoutSec <= 0:
		req.TimeoutSec = defaultTimeout
	case req.TimeoutSec > maxTimeout:
		req.TimeoutSec = maxTimeout
	}
	return nil
}

func (s *Server) startTask(w http.ResponseWriter, r *http.Request) {
	var req TaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*maxPrompt)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, CodeInvalid, "bad JSON: "+err.Error())
		return
	}
	if err := s.validate(&req); err != nil {
		writeErr(w, http.StatusBadRequest, CodeInvalid, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, time.Duration(req.TimeoutSec)*time.Second)
	t := &task{
		state:   TaskState{ID: req.ID, Backend: req.Backend, Status: StatusRunning, StartedAt: s.cfg.Now().UTC(), Events: []Event{}},
		cancel:  cancel,
		changed: make(chan struct{}),
	}
	s.mu.Lock()
	s.gcLocked()
	switch {
	case s.tasks[req.ID] != nil:
		s.mu.Unlock()
		cancel()
		writeErr(w, http.StatusBadRequest, CodeInvalid, "a task with this id exists")
		return
	case s.running[req.Backend] != "" || s.installing[req.Backend]:
		s.mu.Unlock()
		cancel()
		writeErr(w, http.StatusConflict, CodeBusy, req.Backend+" is busy")
		return
	}
	s.tasks[req.ID] = t
	s.running[req.Backend] = req.ID
	st := s.snapshotLocked(t)
	s.wg.Add(1)
	s.mu.Unlock()
	s.log.Info("task started", "task", req.ID, "backend", req.Backend, "mode", req.Mode)
	go s.run(ctx, t, req)
	writeJSON(w, http.StatusAccepted, st)
}

func (s *Server) gcLocked() {
	now := s.cfg.Now()
	for id, t := range s.tasks {
		if !t.ended.IsZero() && now.Sub(t.ended) > s.cfg.ForgetAfter {
			delete(s.tasks, id)
		}
	}
}

func (s *Server) snapshotLocked(t *task) TaskState {
	st := t.state
	st.Events = append([]Event{}, t.state.Events...)
	return st
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) *task {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gcLocked()
	t := s.tasks[r.PathValue("id")]
	if t == nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, "no such task")
	}
	return t
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	if t := s.lookup(w, r); t != nil {
		s.mu.Lock()
		st := s.snapshotLocked(t)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, st)
	}
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	t := s.lookup(w, r)
	if t == nil {
		return
	}
	s.mu.Lock()
	if t.state.Status == StatusRunning && !t.canceled {
		t.canceled = true
		t.cancel()
		s.log.Info("task cancel", "task", t.state.ID, "backend", t.state.Backend)
	}
	st := s.snapshotLocked(t)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	t := s.lookup(w, r)
	if t == nil {
		return
	}
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	after = max(after, 0)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	tick := time.NewTicker(s.cfg.KeepAlive)
	defer tick.Stop()
	for {
		s.mu.Lock()
		var evs []Event
		if after < len(t.state.Events) {
			evs = append(evs, t.state.Events[after:]...)
		}
		changed := t.changed
		s.mu.Unlock()
		for _, e := range evs {
			b, _ := json.Marshal(e)
			if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b); err != nil {
				return
			}
			after = e.Seq
			if e.Type == EventResult {
				_ = rc.Flush()
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-changed:
		case <-tick.C:
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) emit(t *task, e Event) {
	e.Text = clip(e.Text, clipText)
	e.Args = scrubArgs(e.Args)
	s.mu.Lock()
	defer s.mu.Unlock()
	e.Seq = len(t.state.Events) + 1
	e.At = s.cfg.Now().UTC()
	t.state.Events = append(t.state.Events, e)
	close(t.changed)
	t.changed = make(chan struct{})
}

func (s *Server) run(ctx context.Context, t *task, req TaskRequest) {
	defer s.wg.Done()
	defer t.cancel()
	start := time.Now()
	emit := func(e Event) { s.emit(t, e) }
	var res *Result
	dir := filepath.Join(s.cfg.TmpDir, "molo-tasks", req.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		res = &Result{Status: StatusFailed, Code: CodeFailed, Error: "task dir: " + err.Error()}
	} else if req.Backend == BackendFake {
		res = runFake(ctx, req, emit)
	} else {
		res = s.runCLI(ctx, s.clis[req.Backend], req, dir, emit)
	}
	_ = os.RemoveAll(dir)
	s.mu.Lock()
	canceled := t.canceled
	s.mu.Unlock()
	switch {
	case canceled || errors.Is(ctx.Err(), context.Canceled):
		res.Status, res.Code, res.Error = StatusCanceled, "", "canceled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		res.Status, res.Code, res.Error = StatusTimeout, CodeTimeout, fmt.Sprintf("timed out after %d s", req.TimeoutSec)
	}
	if res.DurationMS == 0 {
		res.DurationMS = time.Since(start).Milliseconds()
	}
	if res.Status == StatusOK {
		res.Code, res.Error = "", ""
	}
	s.emit(t, Event{Type: EventResult, Result: res})
	s.mu.Lock()
	t.state.Status = res.Status
	t.state.Result = res
	t.ended = s.cfg.Now()
	delete(s.running, req.Backend)
	if req.APIKey == "" && req.Backend == BackendAgy {
		switch {
		case res.Code == CodeLogin:
			s.known[req.Backend] = false
		case res.Status == StatusOK:
			s.known[req.Backend] = true
		}
	}
	if res.Code == CodeLogin {
		delete(s.cache, req.Backend)
	}
	s.mu.Unlock()
	s.log.Info("task ended", "task", req.ID, "backend", req.Backend, "status", res.Status, "code", res.Code,
		"duration_ms", res.DurationMS, "turns", res.Turns)
}

func (s *Server) runCLI(ctx context.Context, c cli, req TaskRequest, dir string, emit func(Event)) *Result {
	failed := func(msg string) *Result { return &Result{Status: StatusFailed, Code: CodeFailed, Error: msg} }
	spec, err := c.taskCmd(req, dir)
	if err != nil {
		return failed("prepare: " + err.Error())
	}
	runCtx, stopRun := context.WithCancel(ctx)
	defer stopRun()
	cmd, reap := s.command(runCtx, s.bin(c.name()), spec.args...)
	cmd.Dir = dir
	cmd.Env = append(s.childEnv(req.MCP), spec.env...)
	if spec.stdin != "" {
		cmd.Stdin = strings.NewReader(spec.stdin)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return failed(err.Error())
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return failed(err.Error())
	}
	if err := cmd.Start(); err != nil {
		return failed("start: " + err.Error())
	}

	p := c.parser(req)
	var pmu sync.Mutex
	var tail []string
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			line := stripANSI(sc.Text())
			pmu.Lock()
			halt := p.stderr(line)
			tail = append(tail, clip(line, 300))
			if len(tail) > 8 {
				tail = tail[1:]
			}
			pmu.Unlock()
			if halt {
				stopRun()
			}
		}
		_, _ = io.Copy(io.Discard, stderr)
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	graceStarted := false
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		pmu.Lock()
		evs := p.feed(line)
		done := p.done()
		pmu.Unlock()
		for _, e := range evs {
			emit(e)
		}
		if done && !graceStarted {
			graceStarted = true
			time.AfterFunc(s.cfg.KillAfter, stopRun)
		}
	}
	_, _ = io.Copy(io.Discard, stdout)
	<-errDone
	werr := cmd.Wait()
	reap()

	pmu.Lock()
	defer pmu.Unlock()
	if res := p.finish(); res != nil {
		return res
	}
	msg := c.name() + " ended without a result"
	if werr != nil {
		msg += ": " + werr.Error()
	}
	if len(tail) > 0 {
		msg += "\n" + strings.Join(tail, "\n")
	}
	return failed(clip(msg, 2048))
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
