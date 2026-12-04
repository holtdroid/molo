// Package traffic keeps the owner's per-device choice of app traffic
// inspection (off, on-demand, always), the capture windows agents, scripts
// and the owner open in on-demand mode, and reads the device agent's ring of
// finished flows.
package traffic

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
)

type Mode string

const (
	ModeOff      Mode = "off"
	ModeOnDemand Mode = "on-demand"
	ModeAlways   Mode = "always"
)

const (
	MaxWindow     = 30 * time.Minute
	DefaultWindow = 10 * time.Minute
	sweepEvery    = 15 * time.Second
)

var (
	ErrInvalid     = errors.New("traffic: invalid")
	ErrOff         = errors.New("traffic is off on this device: the owner turns it on in the device's Traffic tab (on-demand or always)")
	ErrUnavailable = errors.New("traffic is not available on this device: its provider runs without the VPN sidecar that routes app traffic through the agent; the owner sets provider.docker.vpn.locations and wakes the device again")
)

// Agents lists the devices and finds the agent of a running one.
type Agents interface {
	List(ctx context.Context) ([]devices.Device, error)
	AgentURL(ctx context.Context, id string) (string, error)
}

type Window struct {
	ID     string    `json:"id"`
	By     string    `json:"by" doc:"who opened it: owner, an MCP token's name or a script run"`
	Opened time.Time `json:"opened"`
	Until  time.Time `json:"until"`
	agent  bool
}

type State struct {
	Mode        Mode     `json:"mode" enum:"off,on-demand,always"`
	Running     bool     `json:"running" doc:"the device's agent answered; the fields below come from it"`
	Available   bool     `json:"available" doc:"the device's traffic goes through the agent's proxy; false without the provider's VPN sidecar"`
	Inspecting  bool     `json:"inspecting" doc:"HTTPS is decrypted now"`
	CAInstalled bool     `json:"caInstalled"`
	CAError     string   `json:"caError,omitempty"`
	Flows       int      `json:"flows" doc:"finished flows the agent keeps"`
	Windows     []Window `json:"windows" doc:"open capture windows; in on-demand mode HTTPS is decrypted while one is open"`
	Error       string   `json:"error,omitempty" doc:"why the agent could not be asked or set"`
}

type Options struct {
	DB     *db.DB
	Agents Agents
	HTTP   *http.Client
	Now    func() time.Time
	Logger *slog.Logger
	// Hide decides, on every read by an agent or a script, what of the
	// device's traffic they may see: an error closes it, a filter drops the
	// flows it reports true for, nil and nil show everything. The owner's
	// reads skip it. An *appblock.TrafficClosed also ends the agents' and
	// scripts' capture windows, and once traffic opens again they don't see
	// the flows from before.
	Hide func(ctx context.Context, device string, a *contract.AgentClient) (func(contract.DevToolsRequest) bool, error)
}

// maxPages bounds the reads one filtered agent read makes.
const maxPages = 50

type Service struct {
	opts    Options
	mu      sync.Mutex
	modes   map[string]Mode
	windows map[string][]Window
	applied map[string]time.Time
	locks   map[string]*sync.Mutex
	guards  map[string]*guard
}

// guard is what the service saw of a device's traffic being closed to
// agents: closed now, and the seq up to which flows stay hidden from them
// after it opened again.
type guard struct {
	closed bool
	floor  int64
}

func New(ctx context.Context, opts Options) (*Service, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Service{opts: opts, modes: map[string]Mode{}, windows: map[string][]Window{}, applied: map[string]time.Time{}, locks: map[string]*sync.Mutex{}, guards: map[string]*guard{}}
	rows, err := opts.DB.ListDeviceTraffic(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		s.modes[r.DeviceID] = Mode(r.Mode)
	}
	return s, nil
}

func ParseMode(raw string) (Mode, error) {
	switch m := Mode(raw); m {
	case ModeOff, ModeOnDemand, ModeAlways:
		return m, nil
	}
	return "", fmt.Errorf("%w: mode is off, on-demand or always, not %q", ErrInvalid, raw)
}

func (s *Service) Mode(id string) Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cmp.Or(s.modes[id], ModeOff)
}

// SetMode stores the owner's choice and applies it to a running device.
func (s *Service) SetMode(ctx context.Context, id string, m Mode) (State, error) {
	if _, err := ParseMode(string(m)); err != nil {
		return State{}, err
	}
	if err := s.store(ctx, id, m); err != nil {
		return State{}, err
	}
	return s.State(ctx, id), nil
}

func (s *Service) store(ctx context.Context, id string, m Mode) error {
	defer s.lock(id)()
	var err error
	if m == ModeOff {
		err = s.opts.DB.DeleteDeviceTraffic(ctx, id)
	} else {
		err = s.opts.DB.PutDeviceTraffic(ctx, db.PutDeviceTrafficParams{DeviceID: id, Mode: string(m)})
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m == ModeOff {
		delete(s.modes, id)
		delete(s.windows, id)
	} else {
		s.modes[id] = m
	}
	return nil
}

// State is the stored mode with what the device's agent says now; applying
// the mode on the way.
func (s *Service) State(ctx context.Context, id string) State {
	st := State{Mode: s.Mode(id), Windows: s.open(id)}
	ms, _, err := s.apply(ctx, id)
	if err != nil {
		if !errors.Is(err, devices.ErrNotRunning) {
			st.Error = err.Error()
		}
		return st
	}
	st.Running, st.Available, st.Inspecting = true, ms.Available, ms.InspectHTTPS
	st.CAInstalled, st.CAError, st.Flows = ms.CAInstalled, ms.CAError, ms.Flows
	return st
}

// Open starts or extends by's capture window on the device for d, at most
// MaxWindow after it first opened, and turns decryption on in on-demand
// mode; on a sleeping device it comes on when the device runs again.
func (s *Service) Open(ctx context.Context, id, by string, d time.Duration) (Window, error) {
	return s.openWindow(ctx, id, by, d, false)
}

// AgentOpen is Open for agents and scripts: it checks Hide first and opens
// nothing while the device's traffic is closed to them, so a blocked app's
// HTTPS is not decrypted on their behalf.
func (s *Service) AgentOpen(ctx context.Context, id, by string, d time.Duration) (Window, error) {
	if s.Mode(id) == ModeOff {
		return Window{}, ErrOff
	}
	a, _, err := s.ready(ctx, id)
	switch {
	case errors.Is(err, devices.ErrNotRunning):
	case err != nil:
		return Window{}, err
	default:
		if _, err := s.guard(ctx, id, a); err != nil {
			return Window{}, err
		}
	}
	return s.openWindow(ctx, id, by, d, true)
}

func (s *Service) openWindow(ctx context.Context, id, by string, d time.Duration, agent bool) (Window, error) {
	if s.Mode(id) == ModeOff {
		return Window{}, ErrOff
	}
	if d <= 0 {
		d = DefaultWindow
	}
	d = min(d, MaxWindow)
	now := s.opts.Now()
	s.mu.Lock()
	s.expire(id, now)
	list := s.windows[id]
	i := slices.IndexFunc(list, func(w Window) bool { return w.By == by })
	var w Window
	if i >= 0 {
		w = list[i]
		w.Until = maxTime(w.Until, minTime(now.Add(d), w.Opened.Add(MaxWindow)))
		list[i] = w
	} else {
		w = Window{ID: "w_" + randomHex(6), By: by, Opened: now, Until: now.Add(d), agent: agent}
		s.windows[id] = append(list, w)
	}
	s.mu.Unlock()
	if _, _, err := s.ready(ctx, id); err != nil && !errors.Is(err, devices.ErrNotRunning) {
		s.Close(ctx, id, w.ID)
		return Window{}, err
	}
	return w, nil
}

// Close ends a capture window and turns decryption off when it was the last
// one in on-demand mode.
func (s *Service) Close(ctx context.Context, id, window string) {
	s.mu.Lock()
	list := s.windows[id]
	n := len(list)
	s.windows[id] = slices.DeleteFunc(list, func(w Window) bool { return w.ID == window })
	changed := len(s.windows[id]) != n
	if len(s.windows[id]) == 0 {
		delete(s.windows, id)
	}
	s.mu.Unlock()
	if changed {
		s.settle(ctx, id)
	}
}

// CloseBy ends by's capture window on the device.
func (s *Service) CloseBy(ctx context.Context, id, by string) {
	for _, w := range s.open(id) {
		if w.By == by {
			s.Close(ctx, id, w.ID)
		}
	}
}

// Flows reads the agent's ring with q, without bodies, for the owner.
func (s *Service) Flows(ctx context.Context, id string, q contract.MITMQuery) (contract.MITMFlows, error) {
	if _, err := q.Matcher(); err != nil {
		return contract.MITMFlows{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	a, _, err := s.ready(ctx, id)
	if err != nil {
		return contract.MITMFlows{}, err
	}
	return a.MITMFlows(ctx, q)
}

// Flow is one finished flow with its bodies, for the owner.
func (s *Service) Flow(ctx context.Context, id, flow string) (contract.DevToolsRequest, error) {
	a, _, err := s.ready(ctx, id)
	if err != nil {
		return contract.DevToolsRequest{}, err
	}
	return a.MITMFlow(ctx, flow)
}

// AgentFlows is Flows for agents and scripts: without the flows Hide drops,
// still up to q.Limit of them, and a wait that a hidden flow doesn't end.
func (s *Service) AgentFlows(ctx context.Context, id string, q contract.MITMQuery) (contract.MITMFlows, error) {
	if _, err := q.Matcher(); err != nil {
		return contract.MITMFlows{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	a, _, err := s.ready(ctx, id)
	if err != nil {
		return contract.MITMFlows{}, err
	}
	hide, err := s.guard(ctx, id, a)
	if err != nil {
		return contract.MITMFlows{}, err
	}
	if hide == nil {
		return a.MITMFlows(ctx, q)
	}
	f, err := visible(ctx, a.MITMFlows, q, hide, s.opts.Now)
	if err != nil || q.Wait == 0 {
		return f, err
	}
	if _, err := s.guard(ctx, id, a); err != nil {
		return contract.MITMFlows{}, err
	}
	return f, nil
}

// AgentFlow is Flow for agents and scripts: a hidden flow is not found.
func (s *Service) AgentFlow(ctx context.Context, id, flow string) (contract.DevToolsRequest, error) {
	a, _, err := s.ready(ctx, id)
	if err != nil {
		return contract.DevToolsRequest{}, err
	}
	hide, err := s.guard(ctx, id, a)
	if err != nil {
		return contract.DevToolsRequest{}, err
	}
	f, err := a.MITMFlow(ctx, flow)
	if err != nil {
		return f, err
	}
	if hide != nil && hide(f) {
		return contract.DevToolsRequest{}, fmt.Errorf("%w: no flow %q", contract.ErrNotFound, flow)
	}
	return f, nil
}

// AgentLast is Last for agents and scripts: an error while the device's
// traffic is closed to them.
func (s *Service) AgentLast(ctx context.Context, id string) (int64, error) {
	a, _, err := s.ready(ctx, id)
	if err != nil {
		return 0, err
	}
	if _, err := s.guard(ctx, id, a); err != nil {
		return 0, err
	}
	f, err := a.MITMFlows(ctx, contract.MITMQuery{Limit: 1})
	return f.Last, err
}

// Check puts a running device into the state its mode asks for and asks
// Hide, so that a blocked app an agent is about to uninstall is seen while
// it is still there.
func (s *Service) Check(ctx context.Context, id string) {
	if s.Mode(id) == ModeOff {
		return
	}
	a, _, err := s.ready(ctx, id)
	if err != nil {
		if !errors.Is(err, devices.ErrNotRunning) && !errors.Is(err, ErrUnavailable) {
			s.opts.Logger.Warn("traffic mode not applied", "device", id, "err", err)
		}
		return
	}
	_, _ = s.guard(ctx, id, a)
}

// guard asks Hide and remembers what it said: closed traffic ends the
// agents' windows, and when it opens again the flows up to then stay hidden.
func (s *Service) guard(ctx context.Context, id string, a *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
	if s.opts.Hide == nil {
		return nil, nil
	}
	hide, err := s.opts.Hide(ctx, id, a)
	if _, closed := errors.AsType[*appblock.TrafficClosed](err); closed {
		s.mu.Lock()
		s.guardOf(id).closed = true
		s.mu.Unlock()
		s.closeAgents(ctx, id)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	g := s.guardOf(id)
	reopened, floor := g.closed, g.floor
	s.mu.Unlock()
	if reopened || floor > 0 {
		f, err := a.MITMFlows(ctx, contract.MITMQuery{Limit: 1})
		if err != nil {
			return nil, err
		}
		switch {
		case reopened:
			floor = f.Last
		case f.Last < floor:
			floor = 0
		}
		s.mu.Lock()
		g.closed, g.floor = false, floor
		s.mu.Unlock()
	}
	if floor == 0 {
		return hide, nil
	}
	return func(f contract.DevToolsRequest) bool { return f.Seq <= floor || (hide != nil && hide(f)) }, nil
}

// guardOf is the device's guard; s.mu is held.
func (s *Service) guardOf(id string) *guard {
	g, ok := s.guards[id]
	if !ok {
		g = &guard{}
		s.guards[id] = g
	}
	return g
}

func (s *Service) closeAgents(ctx context.Context, id string) {
	for _, w := range s.open(id) {
		if w.agent {
			s.Close(ctx, id, w.ID)
		}
	}
}

type reader func(ctx context.Context, q contract.MITMQuery) (contract.MITMFlows, error)

// visible answers q without the hidden flows. It reads further pages while
// hidden flows leave it short of q.Limit, and waits again after a wait that
// only hidden flows ended.
func visible(ctx context.Context, read reader, q contract.MITMQuery, hide func(contract.DevToolsRequest) bool, now func() time.Time) (contract.MITMFlows, error) {
	keep := func(list []contract.DevToolsRequest) []contract.DevToolsRequest {
		return slices.DeleteFunc(list, hide)
	}
	deadline := now().Add(time.Duration(q.Wait) * time.Millisecond)
	left := func() int { return int(max(0, deadline.Sub(now()).Milliseconds())) }
	limit := q.Limit
	out := contract.MITMFlows{Flows: []contract.DevToolsRequest{}}
	cur := q
	if !q.Windowed() {
		cur.Limit = 0
		f, err := read(ctx, cur)
		if err != nil {
			return f, err
		}
		shown := keep(f.Flows)
		if limit > 0 && len(shown) > limit {
			shown = shown[len(shown)-limit:]
		}
		out.Flows, out.Last = shown, f.Last
		if len(shown) > 0 || len(f.Flows) == 0 || q.Wait == 0 {
			return out, nil
		}
		cur.Since = f.Last
	}
	for range maxPages {
		cur.Limit = 0
		if limit > 0 {
			cur.Limit = limit - len(out.Flows)
		}
		cur.Wait = 0
		if len(out.Flows) == 0 && q.Wait > 0 {
			cur.Wait = left()
		}
		f, err := read(ctx, cur)
		if err != nil {
			return out, err
		}
		out.Flows = append(out.Flows, keep(f.Flows)...)
		out.Last, out.More = f.Last, f.More
		if f.More {
			if limit > 0 && len(out.Flows) >= limit {
				return out, nil
			}
			cur.Since = f.Last
			continue
		}
		if len(out.Flows) > 0 || len(f.Flows) == 0 || cur.Wait == 0 {
			return out, nil
		}
		cur.Since = f.Last
	}
	out.More = true
	return out, nil
}

// Last is the newest seq the device's proxy has handed out: flows after it
// are the ones from now on.
func (s *Service) Last(ctx context.Context, id string) (int64, error) {
	f, err := s.Flows(ctx, id, contract.MITMQuery{Limit: 1})
	return f.Last, err
}

// Forget drops a deleted device's mode and windows.
func (s *Service) Forget(ctx context.Context, id string) {
	defer s.lock(id)()
	if err := s.opts.DB.DeleteDeviceTraffic(ctx, id); err != nil {
		s.opts.Logger.Warn("traffic mode not deleted", "device", id, "err", err)
	}
	s.mu.Lock()
	delete(s.modes, id)
	delete(s.windows, id)
	delete(s.applied, id)
	delete(s.guards, id)
	s.mu.Unlock()
}

// Sweep ends expired windows and puts a running device into the state its
// mode asks for once per run, e.g. after its agent restarted with
// decryption off. A device that keeps running is left alone, so the sweep
// never keeps an on-demand device awake.
func (s *Service) Sweep(ctx context.Context) {
	now := s.opts.Now()
	s.mu.Lock()
	ended := map[string]bool{}
	for id := range s.windows {
		s.expire(id, now)
		if len(s.windows[id]) == 0 {
			ended[id] = true
		}
	}
	watched := len(s.modes) > 0 || len(ended) > 0
	s.mu.Unlock()
	if !watched {
		return
	}
	list, err := s.opts.Agents.List(ctx)
	if err != nil {
		s.opts.Logger.Warn("traffic sweep", "err", err)
		return
	}
	for _, d := range list {
		if d.State != devices.StateRunning || d.StartedAt == nil {
			continue
		}
		s.mu.Lock()
		_, watch := s.modes[d.ID]
		done := s.applied[d.ID].Equal(*d.StartedAt)
		s.mu.Unlock()
		if !ended[d.ID] && (!watch || done) {
			continue
		}
		if _, _, err := s.apply(ctx, d.ID); err != nil {
			if !errors.Is(err, devices.ErrNotRunning) {
				s.opts.Logger.Warn("traffic mode not applied", "device", d.ID, "err", err)
			}
			continue
		}
		s.mu.Lock()
		s.applied[d.ID] = *d.StartedAt
		s.mu.Unlock()
	}
}

func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}

// Sync puts a running device into the state its mode and windows ask for,
// e.g. right after it woke up.
func (s *Service) Sync(ctx context.Context, id string) { s.settle(ctx, id) }

func (s *Service) settle(ctx context.Context, id string) {
	if _, _, err := s.apply(ctx, id); err != nil && !errors.Is(err, devices.ErrNotRunning) && !errors.Is(err, ErrUnavailable) {
		s.opts.Logger.Warn("traffic mode not applied", "device", id, "err", err)
	}
}

// ready is apply for a read: the mode must not be off and the proxy must be
// there.
func (s *Service) ready(ctx context.Context, id string) (*contract.AgentClient, contract.MITMState, error) {
	if s.Mode(id) == ModeOff {
		return nil, contract.MITMState{}, ErrOff
	}
	ms, a, err := s.apply(ctx, id)
	if err != nil {
		return nil, ms, err
	}
	if !ms.Available {
		return nil, ms, ErrUnavailable
	}
	return a, ms, nil
}

// apply turns decryption on or off on the device's agent as its mode and
// open windows ask.
func (s *Service) apply(ctx context.Context, id string) (contract.MITMState, *contract.AgentClient, error) {
	defer s.lock(id)()
	raw, err := s.opts.Agents.AgentURL(ctx, id)
	if err != nil {
		return contract.MITMState{}, nil, err
	}
	a := contract.NewAgentClient(raw, s.opts.HTTP)
	ms, err := a.MITM(ctx)
	if err != nil {
		return ms, nil, fmt.Errorf("asking the agent about traffic: %w", err)
	}
	if !ms.Available {
		return ms, a, nil
	}
	want := s.want(id)
	if ms.InspectHTTPS == want {
		return ms, a, nil
	}
	ms, err = a.SetMITM(ctx, contract.SetMITM{InspectHTTPS: want})
	if err != nil {
		return ms, nil, fmt.Errorf("turning HTTPS decryption %s: %w", onOff(want), err)
	}
	if want && !ms.InspectHTTPS {
		return ms, nil, fmt.Errorf("the agent did not turn HTTPS decryption on: %s", cmp.Or(ms.CAError, "no reason given"))
	}
	return ms, a, nil
}

func (s *Service) lock(id string) func() {
	s.mu.Lock()
	l, ok := s.locks[id]
	if !ok {
		l = &sync.Mutex{}
		s.locks[id] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (s *Service) want(id string) bool {
	now := s.opts.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.modes[id] {
	case ModeAlways:
		return true
	case ModeOnDemand:
		s.expire(id, now)
		return len(s.windows[id]) > 0
	}
	return false
}

// expire drops the device's windows that ended; s.mu is held.
func (s *Service) expire(id string, now time.Time) {
	list := slices.DeleteFunc(s.windows[id], func(w Window) bool { return !now.Before(w.Until) })
	if len(list) == 0 {
		delete(s.windows, id)
		return
	}
	s.windows[id] = list
}

func (s *Service) open(id string) []Window {
	now := s.opts.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(id, now)
	return append([]Window{}, s.windows[id]...)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
