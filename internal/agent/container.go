package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/holtdroid/molo/internal/agentd"
)

const installWindow = 15 * time.Minute

// AgentStatus is everything the panel shows about the built-in agent.
type AgentStatus struct {
	Settings    AgentSettings          `json:"settings"`
	Mode        string                 `json:"mode" enum:"provider,manual,none" doc:"provider: the panel switch runs the container through molo provider; manual: the compose profile agent runs it; none: this server can't run it"`
	Backends    []string               `json:"backends" doc:"the backends this server offers"`
	Container   *agentd.ContainerState `json:"container,omitempty"`
	Daemon      *agentd.Health         `json:"daemon,omitempty"`
	DaemonError string                 `json:"daemonError,omitempty"`
	Proxy       bool                   `json:"proxy" doc:"the egress proxy listens"`
	Allowlist   []string               `json:"allowlist" doc:"hosts the agent may reach now"`
	Hosts       []AgentHost            `json:"hosts" doc:"the latest hosts the agent asked for, allowed or not"`
	Installing  []string               `json:"installing"`
	SigningIn   []string               `json:"signingIn" doc:"backends whose sign-in runs; their hosts are open meanwhile"`
	Queue       int                    `json:"queue"`
	Running     *AgentTask             `json:"running,omitempty"`
	Usage       AgentUsage             `json:"usage"`
}

func (s *Service) mode() string {
	switch {
	case s.Manual():
		return "manual"
	case s.opts.Container != nil:
		return "provider"
	}
	return "none"
}

func (s *Service) backends() []string {
	out := slices.Clone(agentd.Backends)
	if s.opts.Fake {
		out = append(out, agentd.BackendFake)
	}
	return out
}

func (s *Service) Status(ctx context.Context) (AgentStatus, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return AgentStatus{}, err
	}
	out := AgentStatus{Settings: st, Mode: s.mode(), Backends: s.backends(), Proxy: s.opts.Proxy, Hosts: []AgentHost{}, Installing: []string{}}
	if s.opts.Container != nil {
		c, err := s.opts.Container.Get(ctx)
		if err != nil {
			c = agentd.ContainerState{Error: err.Error()}
		}
		out.Container = &c
	}
	if d, _ := s.client(); d != nil {
		hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		h, err := d.Health(hctx)
		cancel()
		if err != nil {
			out.DaemonError = err.Error()
		} else {
			out.Daemon = &h
			s.settleInstalls(h)
		}
	}
	s.mu.Lock()
	out.Hosts = append([]AgentHost{}, s.hosts...)
	out.Installing = s.installingNow()
	out.SigningIn = s.signingInNow()
	out.Queue = len(s.queue)
	if s.running != nil {
		t := s.running.task
		t.Hosts = hostList(s.running.hosts)
		out.Running = &t
	}
	s.mu.Unlock()
	out.Allowlist = Allowlist(st, out.Installing, out.SigningIn)
	if out.Usage, err = s.Usage(ctx); err != nil {
		return AgentStatus{}, err
	}
	return out, nil
}

func (s *Service) signingInNow() []string {
	return openNow(s.signingIn, s.opts.Now())
}

func (s *Service) installingNow() []string {
	return openNow(s.installing, s.opts.Now())
}

func openNow(m map[string]time.Time, now time.Time) []string {
	out := []string{}
	for b, until := range m {
		if now.Before(until) {
			out = append(out, b)
		} else {
			delete(m, b)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Service) settleInstalls(h agentd.Health) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range h.Backends {
		if _, ok := s.installing[b.Name]; ok && !b.Installing && b.Installed {
			delete(s.installing, b.Name)
		}
		if _, ok := s.signingIn[b.Name]; ok && b.Login != nil && b.Login.Done {
			delete(s.signingIn, b.Name)
		}
	}
}

// Save stores new settings and starts or stops the container to match.
func (s *Service) Save(ctx context.Context, next AgentSettings) (AgentSettings, error) {
	next, err := Normalize(next, s.opts.Fake)
	if err != nil {
		return AgentSettings{}, err
	}
	prev, err := s.Settings(ctx)
	if err != nil {
		return AgentSettings{}, err
	}
	if next.Enabled && !s.Available() {
		return AgentSettings{}, fmt.Errorf("%w: this server can't run the built-in agent: molo provider with the Docker socket or the compose profile agent is needed", ErrInvalid)
	}
	if err := s.saveSettings(ctx, next); err != nil {
		return AgentSettings{}, err
	}
	switch {
	case next.Enabled && !prev.Enabled:
		if err := s.start(ctx); err != nil {
			next.Enabled = false
			_ = s.saveSettings(ctx, next)
			return AgentSettings{}, err
		}
	case !next.Enabled && prev.Enabled:
		s.CancelAll(ctx)
		if err := s.halt(ctx); err != nil {
			return next, err
		}
	}
	return next, nil
}

func (s *Service) start(ctx context.Context) error {
	if s.Manual() || s.opts.Container == nil {
		return nil
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	secret := hex.EncodeToString(b)
	if _, err := s.opts.Container.Put(ctx, agentd.ContainerSpec{Secret: secret}); err != nil {
		return fmt.Errorf("starting the agent container: %w", err)
	}
	s.mu.Lock()
	s.secret = secret
	s.mu.Unlock()
	s.opts.Logger.Info("agent container started")
	return nil
}

func (s *Service) halt(ctx context.Context) error {
	if s.Manual() || s.opts.Container == nil {
		return nil
	}
	s.mu.Lock()
	s.secret = ""
	s.mu.Unlock()
	if err := s.opts.Container.Delete(ctx); err != nil {
		return fmt.Errorf("stopping the agent container: %w", err)
	}
	s.opts.Logger.Info("agent container stopped")
	return nil
}

// Stop is the owner's emergency stop: every task is canceled and the
// container switched off.
func (s *Service) Stop(ctx context.Context) (int, error) {
	n := s.CancelAll(ctx)
	st, err := s.Settings(ctx)
	if err != nil {
		return n, err
	}
	st.Enabled = false
	if err := s.saveSettings(ctx, st); err != nil {
		return n, err
	}
	return n, s.halt(ctx)
}

func (s *Service) daemon(backend string) (Daemon, error) {
	if !slices.Contains(s.backends(), backend) {
		return nil, fmt.Errorf("%w: unknown backend %q", ErrInvalid, backend)
	}
	d, _ := s.client()
	if d == nil {
		return nil, fail(agentd.CodeUnconfigured, "the built-in agent is off")
	}
	return d, nil
}

// Install runs the backend's official installer in the container; the
// installer's hosts are open for 15 minutes or until it ends.
func (s *Service) Install(ctx context.Context, backend string) (agentd.Backend, error) {
	d, err := s.daemon(backend)
	if err != nil {
		return agentd.Backend{}, err
	}
	s.mu.Lock()
	s.installing[backend] = s.opts.Now().Add(installWindow)
	s.mu.Unlock()
	b, err := d.Install(ctx, backend)
	if err != nil {
		s.mu.Lock()
		delete(s.installing, backend)
		s.mu.Unlock()
	}
	s.opts.Logger.Info("agent backend install", "backend", backend, "err", err)
	return b, err
}

func (s *Service) Backend(ctx context.Context, backend string) (agentd.Backend, error) {
	d, err := s.daemon(backend)
	if err != nil {
		return agentd.Backend{}, err
	}
	return d.Backend(ctx, backend)
}

// Login starts the vendor's own sign-in in the container: the owner opens
// its URL and finishes in their browser.
func (s *Service) Login(ctx context.Context, backend string) (agentd.Backend, error) {
	d, err := s.daemon(backend)
	if err != nil {
		return agentd.Backend{}, err
	}
	s.mu.Lock()
	s.signingIn[backend] = s.opts.Now().Add(installWindow)
	s.mu.Unlock()
	s.opts.Logger.Info("agent backend sign-in started", "backend", backend)
	b, err := d.Login(ctx, backend)
	if err != nil {
		b.Name = backend
		b.Login = &agentd.SignIn{Done: true}
	}
	s.settleSignIn(b)
	return b, err
}

// LoginCode passes the code the vendor's page showed to the CLI; it is
// never stored or logged.
func (s *Service) LoginCode(ctx context.Context, backend, code string) (agentd.Backend, error) {
	d, err := s.daemon(backend)
	if err != nil {
		return agentd.Backend{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 2048 || strings.ContainsAny(code, "\r\n") {
		return agentd.Backend{}, fmt.Errorf("%w: the code is one line up to 2 KB", ErrInvalid)
	}
	b, err := d.LoginCode(ctx, backend, code)
	s.settleSignIn(b)
	s.opts.Logger.Info("agent backend sign-in code sent", "backend", backend, "ok", err == nil)
	return b, err
}

func (s *Service) Logout(ctx context.Context, backend string) (agentd.Backend, error) {
	d, err := s.daemon(backend)
	if err != nil {
		return agentd.Backend{}, err
	}
	s.mu.Lock()
	delete(s.signingIn, backend)
	s.mu.Unlock()
	s.opts.Logger.Info("agent backend sign-out", "backend", backend)
	return d.Logout(ctx, backend)
}

func (s *Service) settleSignIn(b agentd.Backend) {
	if b.Login == nil || !b.Login.Done {
		return
	}
	s.mu.Lock()
	delete(s.signingIn, b.Name)
	s.mu.Unlock()
}

// ProviderContainer is the Container of molo provider's agent route.
type ProviderContainer struct {
	URL  string
	HTTP *http.Client
}

func (p ProviderContainer) do(ctx context.Context, method string, body any, out any) error {
	var r io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(p.URL, "/")+agentd.ContainerPath, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	hc := p.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 3 * time.Minute}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("the provider does not run the built-in agent (molo provider on Docker is needed)")
	}
	if resp.StatusCode/100 != 2 {
		var e agentd.ErrorBody
		if json.Unmarshal(data, &e) == nil && e.Message != "" {
			return errors.New(e.Message)
		}
		return fmt.Errorf("provider answered %s", resp.Status)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (p ProviderContainer) Get(ctx context.Context) (agentd.ContainerState, error) {
	var st agentd.ContainerState
	return st, p.do(ctx, http.MethodGet, nil, &st)
}

func (p ProviderContainer) Put(ctx context.Context, spec agentd.ContainerSpec) (agentd.ContainerState, error) {
	var st agentd.ContainerState
	return st, p.do(ctx, http.MethodPut, spec, &st)
}

func (p ProviderContainer) Delete(ctx context.Context) error {
	return p.do(ctx, http.MethodDelete, nil, nil)
}
