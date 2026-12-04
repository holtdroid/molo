package agentd

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Config struct {
	Secret  string
	Proxy   string
	Fake    bool
	Version string
	// BinDir holds the CLIs; only binaries there count as installed.
	BinDir string
	TmpDir string
	Env    []string
	Logger *slog.Logger
	Now    func() time.Time

	ForgetAfter time.Duration
	CacheFor    time.Duration
	KillAfter   time.Duration
	KeepAlive   time.Duration
}

type Server struct {
	cfg      Config
	log      *slog.Logger
	clis     map[string]cli
	proxyPwd string
	handler  http.Handler

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu         sync.Mutex
	tasks      map[string]*task
	running    map[string]string
	installing map[string]bool
	installErr map[string]string
	logins     map[string]*loginProc
	known      map[string]bool
	cache      map[string]Backend
}

func New(cfg Config) (*Server, error) {
	if len(cfg.Secret) < 32 {
		return nil, errors.New("the daemon secret must be at least 32 characters")
	}
	if cfg.BinDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		cfg.BinDir = filepath.Join(home, ".local", "bin")
	}
	if cfg.TmpDir == "" {
		cfg.TmpDir = os.TempDir()
	}
	if cfg.Env == nil {
		cfg.Env = os.Environ()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	cfg.Version = orDefault(cfg.Version, "dev")
	cfg.ForgetAfter = orDefault(cfg.ForgetAfter, time.Hour)
	cfg.CacheFor = orDefault(cfg.CacheFor, 5*time.Minute)
	cfg.KillAfter = orDefault(cfg.KillAfter, 5*time.Second)
	cfg.KeepAlive = orDefault(cfg.KeepAlive, 20*time.Second)
	s := &Server{
		cfg:        cfg,
		log:        cfg.Logger,
		clis:       map[string]cli{BackendClaude: claudeCLI{}, BackendCodex: codexCLI{}, BackendAgy: agyCLI{}},
		proxyPwd:   ProxyPassword(cfg.Secret),
		tasks:      map[string]*task{},
		running:    map[string]string{},
		installing: map[string]bool{},
		installErr: map[string]string{},
		logins:     map[string]*loginProc{},
		known:      map[string]bool{},
		cache:      map[string]Backend{},
	}
	s.ctx, s.stop = context.WithCancel(context.Background())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	mux.HandleFunc("POST /v1/tasks", s.startTask)
	mux.HandleFunc("GET /v1/tasks/{id}", s.getTask)
	mux.HandleFunc("GET /v1/tasks/{id}/events", s.events)
	mux.HandleFunc("DELETE /v1/tasks/{id}", s.cancelTask)
	mux.HandleFunc("GET /v1/backends/{name}", s.getBackend)
	mux.HandleFunc("POST /v1/backends/{name}/install", s.install)
	mux.HandleFunc("POST /v1/backends/{name}/login", s.login)
	mux.HandleFunc("POST /v1/backends/{name}/login/code", s.loginCode)
	mux.HandleFunc("DELETE /v1/backends/{name}/login", s.logout)
	s.handler = s.auth(mux)
	return s, nil
}

func orDefault[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

func (s *Server) Handler() http.Handler { return s.handler }

// Close cancels running tasks, installs and sign-ins and waits for them.
func (s *Server) Close() {
	s.stop()
	s.wg.Wait()
}

func (s *Server) auth(next http.Handler) http.Handler {
	want := sha256.Sum256([]byte("Bearer " + s.cfg.Secret))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			writeErr(w, http.StatusUnauthorized, CodeUnauthorized, "missing or wrong bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, ErrorBody{Code: code, Message: msg})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h := Health{Version: s.cfg.Version, Proxy: s.cfg.Proxy}
	if host, _, err := net.SplitHostPort(s.cfg.Proxy); err == nil {
		h.Proxy = host
	}
	names := s.backendNames()
	h.Backends = make([]Backend, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { h.Backends[i] = s.backend(r.Context(), name, false) })
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) backendNames() []string {
	names := append([]string(nil), Backends...)
	if s.cfg.Fake {
		names = append(names, BackendFake)
	}
	return names
}

func (s *Server) isBackend(name string) bool {
	if name == BackendFake {
		return s.cfg.Fake
	}
	_, ok := s.clis[name]
	return ok
}

func (s *Server) getBackend(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.isBackend(name) {
		writeErr(w, http.StatusNotFound, CodeNotFound, "unknown backend")
		return
	}
	writeJSON(w, http.StatusOK, s.backend(r.Context(), name, true))
}

func (s *Server) bin(name string) string { return filepath.Join(s.cfg.BinDir, name) }

func (s *Server) installed(name string) bool {
	if name == BackendFake {
		return s.cfg.Fake
	}
	st, err := os.Stat(s.bin(name))
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// backend is a CLI's state: the cached or fresh sign-in check plus what
// the daemon itself knows (tasks, installs, pending sign-ins).
func (s *Server) backend(ctx context.Context, name string, fresh bool) Backend {
	now := s.cfg.Now().UTC()
	if name == BackendFake {
		yes := true
		s.mu.Lock()
		busy := s.running[name] != ""
		s.mu.Unlock()
		return Backend{Name: name, Installed: true, Version: s.cfg.Version, LoggedIn: &yes, Busy: busy, CheckedAt: now}
	}
	c := s.clis[name]
	s.mu.Lock()
	b, ok := s.cache[name]
	installing := s.installing[name]
	s.mu.Unlock()
	if installing {
		b = Backend{Name: name, CheckedAt: now, Installed: s.installed(name)}
	} else if fresh || !ok || now.Sub(b.CheckedAt) > s.cfg.CacheFor {
		b = Backend{Name: name, CheckedAt: now}
		if s.installed(name) {
			b.Installed = true
			c.status(ctx, s.runner(name), &b)
		}
		s.mu.Lock()
		s.cache[name] = b
		s.mu.Unlock()
	}
	b.Experiment = c.experimental()
	s.mu.Lock()
	defer s.mu.Unlock()
	b.Installing = s.installing[name]
	b.Busy = s.running[name] != ""
	if e := s.installErr[name]; e != "" && b.Error == "" {
		b.Error = e
	}
	if v, ok := s.known[name]; ok && b.LoggedIn == nil && b.Installed {
		b.LoggedIn = &v
	}
	if lp := s.logins[name]; lp != nil {
		l := lp.info
		b.Login = &l
	}
	return b
}

func (s *Server) forget(name string) {
	s.mu.Lock()
	delete(s.cache, name)
	s.mu.Unlock()
}

func (s *Server) runner(name string) runFunc {
	return func(ctx context.Context, args ...string) (string, int, error) {
		ctx, cancel := context.WithTimeout(ctx, statusTimeout)
		defer cancel()
		cmd, reap := s.command(ctx, s.bin(name), args...)
		out, err := cmd.CombinedOutput()
		reap()
		var ee *exec.ExitError
		if errors.As(err, &ee) && ctx.Err() == nil {
			return string(out), ee.ExitCode(), nil
		}
		return string(out), 0, err
	}
}

// command is a child in its own process group: when ctx ends the group
// gets SIGTERM, then SIGKILL after KillAfter. Call reap after Wait.
func (s *Server) command(ctx context.Context, path string, args ...string) (*exec.Cmd, func()) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = s.cfg.TmpDir
	cmd.Env = s.childEnv(nil)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var mu sync.Mutex
	reaped := false
	kill := func(sig syscall.Signal) {
		mu.Lock()
		defer mu.Unlock()
		if !reaped && cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, sig)
		}
	}
	cmd.Cancel = func() error {
		time.AfterFunc(s.cfg.KillAfter, func() { kill(syscall.SIGKILL) })
		kill(syscall.SIGTERM)
		return nil
	}
	cmd.WaitDelay = s.cfg.KillAfter + time.Second
	reap := func() {
		kill(syscall.SIGKILL)
		mu.Lock()
		reaped = true
		mu.Unlock()
	}
	return cmd, reap
}

var dropEnv = map[string]bool{
	"MOLO_AGENTD_SECRET": true, "MOLO_AGENTD_SECRET_FILE": true,
	"ANTHROPIC_API_KEY": true, "OPENAI_API_KEY": true, "GEMINI_API_KEY": true, "GOOGLE_API_KEY": true,
	"CODEX_API_KEY": true, "CLAUDE_CODE_OAUTH_TOKEN": true,
}

var proxyEnv = []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy", "NO_PROXY", "no_proxy"}

func (s *Server) childEnv(mcp *MCPServer) []string {
	var env []string
	for _, kv := range s.cfg.Env {
		k, _, _ := strings.Cut(kv, "=")
		if dropEnv[k] || (s.cfg.Proxy != "" && slices.Contains(proxyEnv, k)) {
			continue
		}
		env = append(env, kv)
	}
	if s.cfg.Proxy == "" {
		return env
	}
	p := "http://agent:" + s.proxyPwd + "@" + s.cfg.Proxy
	no := "localhost,127.0.0.1"
	if mcp != nil {
		if h := hostOf(mcp.URL); h != "" {
			no = h + "," + no
		}
	}
	return append(env, "HTTPS_PROXY="+p, "HTTP_PROXY="+p, "https_proxy="+p, "http_proxy="+p, "NO_PROXY="+no, "no_proxy="+no)
}
