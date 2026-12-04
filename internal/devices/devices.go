// Package devices is the server's view of persistent devices, kept by a
// holtdroid provider through its Devices extension. The provider is the
// source of truth for the devices; the server keeps only the owner's intent
// (which always-on devices are asleep, idle timeouts of on-demand ones), keeps
// always-on devices running and puts idle on-demand devices to sleep.
package devices

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	mrand "math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
)

type State string

const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopping State = "stopping"
	StateFailed   State = "failed"
)

type Mode string

const (
	ModeAlwaysOn Mode = "always-on"
	ModeOnDemand Mode = "on-demand"
)

const (
	MaxNameLen = 64
	Owner      = "owner"

	ReconcileEvery = 30 * time.Second
	agentTTL       = 2 * time.Second
	retryBase      = 30 * time.Second
	retryCap       = 15 * time.Minute
)

var (
	ErrNotFound    = errors.New("devices: no such device")
	ErrInvalid     = errors.New("devices: invalid device")
	ErrNoRoom      = errors.New("devices: no free slot on the provider")
	ErrNotRunning  = errors.New("devices: the device is not running")
	ErrUnsupported = errors.New("devices: the provider keeps no persistent devices")
	ErrBusy        = errors.New("devices: the device is busy")
	ErrNoSpace     = errors.New("devices: not enough free disk space on the server")
	ErrTooLarge    = errors.New("devices: too large")
)

type Device struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Mode      Mode       `json:"mode" enum:"always-on,on-demand"`
	State     State      `json:"state" enum:"stopped,starting,running,stopping,failed"`
	Reason    string     `json:"reason,omitempty" doc:"why the last run failed"`
	Android   string     `json:"android,omitempty"`
	Screen    string     `json:"screenId,omitempty" doc:"the provider's screen the device runs with; empty is its first"`
	AgentPath string     `json:"agentPath" doc:"base path of the device agent on this server; it answers while the device runs"`
	CreatedAt time.Time  `json:"createdAt"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Asleep    bool       `json:"asleep,omitempty" doc:"an always-on device the owner put to sleep: it stays asleep until woken"`
	Idle      *int64     `json:"idleTimeout,omitempty" doc:"on-demand only: seconds without use after which the server puts the device to sleep; 0 never"`
	Retry     *Retry     `json:"retry,omitempty" doc:"an always-on device that keeps failing to start: the server retries it with a growing pause"`
	Busy      Busy       `json:"busy,omitempty" enum:"snapshot,restore,export,import" doc:"a snapshot is being taken, restored, downloaded or uploaded: the device can't be woken, put to sleep or deleted until it ends"`
	ScreenOff bool       `json:"screenOff" doc:"the server turns the screen off 30 s after the last viewer leaves and turns it on before agent calls that need it"`
	Economy   bool       `json:"economy" doc:"economy mode: a 1.5 GiB memory limit from the next start and Android's animations off"`
	Snapshots []Snapshot `json:"snapshots" nullable:"false" doc:"oldest first"`
}

type Retry struct {
	Attempts      int       `json:"attempts" doc:"starts the server tried since the device last ran"`
	Reason        string    `json:"reason"`
	NextAttemptAt time.Time `json:"nextAttemptAt"`
}

type Spec struct {
	Name    string `json:"name" minLength:"1" maxLength:"64"`
	Mode    Mode   `json:"mode,omitempty" enum:"always-on,on-demand" doc:"defaults to always-on"`
	Android string `json:"android,omitempty" doc:"one of the versions in GET /api/v1/settings; empty takes the server's default"`
	Economy *bool  `json:"economy,omitempty" doc:"a 1.5 GiB memory limit and no animations; empty turns it on when the server is constrained (GET /api/v1/settings)"`
}

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLen {
		return name, fmt.Errorf("%w: a name has 1 to %d characters", ErrInvalid, MaxNameLen)
	}
	return name, nil
}

func (s Spec) Normalize() (Spec, error) {
	var err error
	if s.Name, err = normalizeName(s.Name); err != nil {
		return s, err
	}
	s.Android = strings.TrimSpace(s.Android)
	switch s.Mode {
	case "":
		s.Mode = ModeAlwaysOn
	case ModeAlwaysOn, ModeOnDemand:
	default:
		return s, fmt.Errorf("%w: mode %q", ErrInvalid, s.Mode)
	}
	return s, nil
}

func AgentPath(id string) string { return "/d/" + id + "/agent" }

type Options struct {
	Android string
	Screen  string
	Logger  *slog.Logger
	Now     func() time.Time
	After   func(time.Duration) <-chan time.Time
	// Sleep keeps which devices the owner put to sleep; nil keeps it in memory.
	Sleep SleepStore
	// IdleTimeout is how long an on-demand device may sit unused before the
	// server stops it, unless Idle has the device's own; zero never.
	IdleTimeout time.Duration
	// Idle keeps the owner's idle timeouts per device; nil keeps them in memory.
	Idle        IdleStore
	OnIdleSleep func(ctx context.Context, before Device)
	// Screens keeps the owner's screen-off choice per device; nil keeps it
	// in memory.
	Screens ScreenStore
	// ScreenOff turns the screen of the agent at agentURL off; nil calls the
	// agent's screen-off action.
	ScreenOff func(ctx context.Context, agentURL string) error
	// ScreenAfter times the screen-off; nil is time.After.
	ScreenAfter func(time.Duration) <-chan time.Time
	// UpdateDevice changes the settings of the agent at agentURL; nil calls
	// the agent.
	UpdateDevice func(ctx context.Context, agentURL string, in contract.DeviceSettings) (contract.DeviceState, error)
	// Prepare runs once per device run after its agent is ready, up to
	// three tries; nil prepares nothing.
	Prepare func(ctx context.Context, id, agentURL string) error
}

// Client manages the owner's devices on a provider's /v1/devices.
type Client struct {
	p        *contract.ProviderClient
	opts     Options
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
	agents   map[string]agentEntry
	retries  map[string]*retryState
	uses     map[string]*use
	busy     map[string]Busy
	screens  map[string]*screen
	animated map[string]time.Time
	prepared map[string]prepared
}

type prepared struct {
	run   time.Time
	tries int
	done  bool
}

type intent struct {
	asleep     bool
	idle       time.Duration
	keepScreen bool
}

type agentEntry struct {
	url   string
	run   time.Time
	until time.Time
}

type retryState struct {
	attempts int
	reason   string
	next     time.Time
}

func New(p *contract.ProviderClient, opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.After == nil {
		opts.After = time.After
	}
	if opts.Sleep == nil {
		opts.Sleep = &memorySleep{ids: map[string]bool{}}
	}
	if opts.Idle == nil {
		opts.Idle = &memoryIdle{ids: map[string]time.Duration{}}
	}
	if opts.Screens == nil {
		opts.Screens = &memoryScreen{ids: map[string]bool{}}
	}
	if opts.ScreenOff == nil {
		opts.ScreenOff = agentScreenOff
	}
	if opts.ScreenAfter == nil {
		opts.ScreenAfter = time.After
	}
	if opts.UpdateDevice == nil {
		opts.UpdateDevice = func(ctx context.Context, agentURL string, in contract.DeviceSettings) (contract.DeviceState, error) {
			return contract.NewAgentClient(agentURL, nil).UpdateDevice(ctx, in)
		}
	}
	return &Client{
		p: p, opts: opts, locks: map[string]*sync.Mutex{}, agents: map[string]agentEntry{},
		retries: map[string]*retryState{}, uses: map[string]*use{}, busy: map[string]Busy{},
		screens: map[string]*screen{}, animated: map[string]time.Time{}, prepared: map[string]prepared{},
	}
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) List(ctx context.Context) ([]Device, error) {
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return nil, providerError(err)
	}
	intents, err := c.intents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(list))
	for _, d := range list {
		if d.Owner == Owner {
			c.observe(d)
			out = append(out, c.view(d, intents(d.ID)))
		}
	}
	slices.SortFunc(out, func(a, b Device) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (c *Client) Get(ctx context.Context, id string) (Device, error) {
	d, err := c.get(ctx, id)
	if err != nil {
		return Device{}, err
	}
	return c.viewNow(ctx, d)
}

func (c *Client) viewNow(ctx context.Context, d contract.Device) (Device, error) {
	intents, err := c.intents(ctx)
	if err != nil {
		return Device{}, err
	}
	return c.view(d, intents(d.ID)), nil
}

func (c *Client) intents(ctx context.Context) (func(id string) intent, error) {
	sleeping, err := c.opts.Sleep.Sleeping(ctx)
	if err != nil {
		return nil, err
	}
	timeouts, err := c.opts.Idle.IdleTimeouts(ctx)
	if err != nil {
		return nil, err
	}
	screens, err := c.opts.Screens.ScreenOff(ctx)
	if err != nil {
		return nil, err
	}
	return func(id string) intent {
		return intent{asleep: sleeping[id], idle: c.idleTimeout(id, timeouts), keepScreen: !screenOffOn(screens, id)}
	}, nil
}

func (c *Client) Create(ctx context.Context, spec Spec) (Device, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Device{}, err
	}
	android, err := c.android(ctx, spec.Android)
	if err != nil {
		return Device{}, err
	}
	economy, _ := c.constrained(ctx)
	if spec.Economy != nil {
		economy = *spec.Economy
	}
	id := newID()
	d, err := c.p.PutDevice(ctx, id, withEconomy(contract.DeviceSpec{
		Name: spec.Name, Owner: Owner, Mode: contract.DeviceMode(spec.Mode), Android: android, Screen: c.opts.Screen,
	}, economy, c.zram(ctx)))
	if err != nil {
		return Device{}, providerError(err)
	}
	if spec.Mode == ModeAlwaysOn {
		if d, err = c.p.StartDevice(ctx, id); err != nil {
			if derr := c.p.DeleteDevice(ctx, id); derr != nil {
				c.opts.Logger.Warn("device left behind after a failed start", "device", id, "err", derr)
			}
			return Device{}, providerError(err)
		}
	}
	if spec.Mode == ModeOnDemand {
		return c.viewNow(ctx, d)
	}
	return c.view(d, intent{}), nil
}

// Rename changes the device's name and keeps the rest of its spec.
func (c *Client) Rename(ctx context.Context, id, name string) (Device, error) {
	name, err := normalizeName(name)
	if err != nil {
		return Device{}, err
	}
	if b := c.busyNow(id); b != "" {
		return Device{}, busyError(b)
	}
	d, err := c.get(ctx, id)
	if err != nil {
		return Device{}, err
	}
	spec := d.DeviceSpec
	spec.Name = name
	d, err = c.p.PutDevice(ctx, id, spec)
	if err != nil {
		return Device{}, providerError(err)
	}
	c.Touch(id)
	return c.viewNow(ctx, d)
}

type Slots struct {
	Used  int `json:"used"`
	Total int `json:"total"`
}

// Info is what a new device can be: the provider's slots and versions.
type Info struct {
	Slots             Slots    `json:"slots"`
	Versions          []string `json:"versions" doc:"versions a new device can run, newest first; empty when the provider offers no choice"`
	Default           string   `json:"defaultVersion,omitempty" doc:"what a new device runs when it names no version"`
	Constrained       bool     `json:"constrained" doc:"the server is small for full-size devices, so new devices default to economy mode"`
	ConstrainedReason string   `json:"constrainedReason,omitempty"`
}

func (c *Client) Info(ctx context.Context) (Info, error) {
	caps, err := c.p.Capabilities(ctx)
	if err != nil {
		return Info{}, providerError(err)
	}
	if !caps.Devices {
		return Info{}, ErrUnsupported
	}
	capacity, err := c.p.Capacity(ctx)
	if err != nil {
		return Info{}, providerError(err)
	}
	info := Info{Versions: caps.Versions, Slots: Slots{Total: len(capacity.Slots)}}
	if info.Versions == nil {
		info.Versions = []string{}
	}
	for _, s := range capacity.Slots {
		if s.State == contract.SlotBusy {
			info.Slots.Used++
		}
	}
	info.Constrained, info.ConstrainedReason = c.constrained(ctx)
	info.Default = c.opts.Android
	if len(caps.Versions) > 0 && !slices.Contains(caps.Versions, info.Default) {
		info.Default = caps.Versions[0]
	}
	return info, nil
}

// Start wakes the device; an always-on one is kept running again.
func (c *Client) Start(ctx context.Context, id string) (Device, error) {
	return c.power(ctx, id, false, c.p.StartDevice)
}

// Stop puts the device to sleep; an always-on one stays asleep until woken.
func (c *Client) Stop(ctx context.Context, id string) (Device, error) {
	return c.power(ctx, id, true, c.p.StopDevice)
}

func (c *Client) Delete(ctx context.Context, id string) error {
	unlock, err := c.acquire(id)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := c.get(ctx, id); err != nil {
		return err
	}
	if err := c.p.DeleteDevice(ctx, id); err != nil {
		return providerError(err)
	}
	c.forget(id)
	c.mu.Lock()
	delete(c.uses, id)
	if s := c.screens[id]; s != nil {
		s.gen++
		delete(c.screens, id)
	}
	c.mu.Unlock()
	if err := c.opts.Idle.DeleteIdleTimeout(ctx, id); err != nil {
		return err
	}
	if err := c.opts.Screens.DeleteScreenOff(ctx, id); err != nil {
		return err
	}
	return c.opts.Sleep.SetSleeping(ctx, id, false)
}

// AgentURL is where the agent of the device's current run listens. It is
// cached for a moment per run, since the panel asks on every call it proxies.
// Every call marks the device used: the panel and MCP ask it before each use.
func (c *Client) AgentURL(ctx context.Context, id string) (string, error) {
	now := c.opts.Now()
	c.mu.Lock()
	e, ok := c.agents[id]
	c.mu.Unlock()
	if ok && now.Before(e.until) {
		c.Touch(id)
		return e.url, nil
	}
	d, err := c.get(ctx, id)
	if err != nil {
		return "", err
	}
	if d.State != contract.DeviceRunning || d.Run == nil || d.Run.AgentURL == "" {
		return "", ErrNotRunning
	}
	c.mu.Lock()
	c.agents[id] = agentEntry{url: d.Run.AgentURL, run: d.Run.CreatedAt, until: now.Add(agentTTL)}
	c.usage(id, now).last = now
	c.mu.Unlock()
	return d.Run.AgentURL, nil
}

// Reconcile brings the always-on devices that aren't asleep back to running:
// stopped after a restart of the host or the provider, or failed. A device
// that keeps failing is retried with a growing pause, and a device with a
// start or stop in flight is left alone. Only a provider that can't list
// its devices is an error.
func (c *Client) Reconcile(ctx context.Context) (int, error) {
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return 0, providerError(err)
	}
	sleeping, err := c.opts.Sleep.Sleeping(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if d.Owner != Owner {
			continue
		}
		c.observe(d)
		if view(d).Mode != ModeAlwaysOn || sleeping[d.ID] || c.busyNow(d.ID) != "" || !c.due(d) {
			continue
		}
		m := c.lock(d.ID)
		if !m.TryLock() {
			continue
		}
		started := c.revive(ctx, d.ID)
		m.Unlock()
		if started {
			n++
		}
	}
	return n, nil
}

// due reports whether a stopped or failed device may be started now.
func (c *Client) due(d contract.Device) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.retries[d.ID]
	switch d.State {
	case contract.DeviceRunning:
		delete(c.retries, d.ID)
		return false
	case contract.DeviceStopped, contract.DeviceFailed:
	default:
		return false
	}
	if r == nil {
		return true
	}
	if d.State == contract.DeviceFailed && d.Reason != "" {
		r.reason = "the last run failed: " + d.Reason
	}
	return !c.opts.Now().Before(r.next)
}

// revive starts the device unless the owner changed it meanwhile; the
// device's lock is held.
func (c *Client) revive(ctx context.Context, id string) bool {
	d, err := c.get(ctx, id)
	if err != nil {
		return false
	}
	sleeping, err := c.opts.Sleep.Sleeping(ctx)
	if err != nil || sleeping[id] || c.busyNow(id) != "" || (d.State != contract.DeviceStopped && d.State != contract.DeviceFailed) {
		return false
	}
	reason := ""
	if d.State == contract.DeviceFailed {
		reason = "the last run failed: " + cmp.Or(d.Reason, "no reason given")
	}
	_, err = c.p.StartDevice(ctx, id)
	if err != nil {
		reason = "start failed: " + providerError(err).Error()
		c.opts.Logger.Warn("always-on device did not start", "device", id, "err", providerError(err))
	}
	c.mu.Lock()
	r := c.retries[id]
	if r == nil {
		r = &retryState{}
		c.retries[id] = r
	}
	r.attempts++
	r.reason = reason
	r.next = c.opts.Now().Add(backoff(r.attempts))
	delete(c.agents, id)
	c.mu.Unlock()
	return err == nil
}

func backoff(attempts int) time.Duration {
	d := retryBase
	for i := 1; i < attempts && d < retryCap; i++ {
		d *= 2
	}
	return min(d, retryCap)
}

// Run reconciles until ctx ends: every ReconcileEvery, jittered, while the
// provider answers, and with a shorter, growing pause while it doesn't, so a
// provider that comes back is reconciled within seconds. Each pass also puts
// idle on-demand devices to sleep and turns unwatched screens off. onStarted gets the number of devices each
// pass started.
func (c *Client) Run(ctx context.Context, onStarted func(int)) {
	down := time.Duration(0)
	for {
		n, err := c.Reconcile(ctx)
		if n > 0 {
			c.opts.Logger.Info("started always-on devices", "count", n)
			if onStarted != nil {
				onStarted(n)
			}
		}
		if err == nil {
			if _, err := c.SleepIdle(ctx); err != nil {
				c.opts.Logger.Warn("putting idle devices to sleep", "err", err)
			}
			if err := c.SweepScreens(ctx); err != nil {
				c.opts.Logger.Warn("turning unwatched screens off", "err", err)
			}
			if err := c.SweepEconomy(ctx); err != nil {
				c.opts.Logger.Warn("turning animations off on economy devices", "err", err)
			}
			if err := c.SweepPrepare(ctx); err != nil {
				c.opts.Logger.Warn("preparing devices", "err", err)
			}
		}
		wait := ReconcileEvery + time.Duration(mrand.Int64N(int64(ReconcileEvery/5))) - ReconcileEvery/10
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, ErrUnsupported):
			c.opts.Logger.Error("the provider keeps no persistent devices", "err", err)
			return
		case err != nil:
			down = min(max(2*down, time.Second), ReconcileEvery)
			wait = down
			c.opts.Logger.Warn("reconciling devices: the provider is unavailable", "err", err, "retry", wait.String())
		case down > 0:
			c.opts.Logger.Info("the provider is back")
			down = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-c.opts.After(wait):
		}
	}
}

func (c *Client) power(ctx context.Context, id string, asleep bool, op func(context.Context, string) (contract.Device, error)) (Device, error) {
	unlock, err := c.acquire(id)
	if err != nil {
		return Device{}, err
	}
	defer unlock()
	if _, err := c.get(ctx, id); err != nil {
		return Device{}, err
	}
	if err := c.opts.Sleep.SetSleeping(ctx, id, asleep); err != nil {
		return Device{}, err
	}
	c.forget(id)
	d, err := op(ctx, id)
	if err != nil {
		return Device{}, providerError(err)
	}
	if !asleep {
		c.Touch(id)
	}
	in, err := c.intents(ctx)
	if err != nil {
		return Device{}, err
	}
	v := in(id)
	v.asleep = asleep
	return c.view(d, v), nil
}

func (c *Client) lock(id string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.locks[id]
	if m == nil {
		m = &sync.Mutex{}
		c.locks[id] = m
	}
	return m
}

func (c *Client) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.agents, id)
	delete(c.retries, id)
	delete(c.animated, id)
	delete(c.prepared, id)
}

// observe drops the cached agent URL once the device's run changed.
func (c *Client) observe(d contract.Device) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.agents[d.ID]
	if ok && (d.State != contract.DeviceRunning || d.Run == nil || !d.Run.CreatedAt.Equal(e.run)) {
		delete(c.agents, d.ID)
	}
}

func (c *Client) get(ctx context.Context, id string) (contract.Device, error) {
	if contract.ValidDeviceID(id) != nil {
		return contract.Device{}, ErrNotFound
	}
	d, err := c.p.GetDevice(ctx, id)
	if err != nil {
		return contract.Device{}, providerError(err)
	}
	if d.Owner != Owner {
		return contract.Device{}, ErrNotFound
	}
	c.observe(d)
	return d, nil
}

func (c *Client) android(ctx context.Context, asked string) (string, error) {
	caps, err := c.p.Capabilities(ctx)
	if err != nil {
		return "", providerError(err)
	}
	if !caps.Devices {
		return "", ErrUnsupported
	}
	if asked != "" {
		if !slices.Contains(caps.Versions, asked) {
			return "", fmt.Errorf("%w: version %q is not offered", ErrInvalid, asked)
		}
		return asked, nil
	}
	want := c.opts.Android
	if want == "" || len(caps.Versions) == 0 || slices.Contains(caps.Versions, want) {
		return want, nil
	}
	c.opts.Logger.Warn("the provider has no image for the configured Android version: the device gets its newest",
		"want", want, "offered", caps.Versions)
	return caps.Versions[0], nil
}

func (c *Client) view(d contract.Device, in intent) Device {
	v := view(d)
	v.Busy = c.busyNow(d.ID)
	v.ScreenOff = !in.keepScreen
	if v.Mode != ModeAlwaysOn {
		idle := int64(in.idle / time.Second)
		v.Idle = &idle
		return v
	}
	asleep := in.asleep
	v.Asleep = asleep
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.retries[d.ID]; r != nil && r.reason != "" && !asleep && v.State != StateRunning {
		v.Retry = &Retry{Attempts: r.attempts, Reason: r.reason, NextAttemptAt: r.next}
	}
	return v
}

func view(d contract.Device) Device {
	v := Device{
		ID: d.ID, Name: d.Name, Mode: ModeOnDemand, State: State(d.State), Reason: d.Reason,
		Android: d.Android, Screen: d.Screen, AgentPath: AgentPath(d.ID), CreatedAt: d.CreatedAt,
		Snapshots: snapshots(d), Economy: economyOn(d.DeviceSpec),
	}
	if d.Mode == "" || d.Mode == contract.DeviceAlwaysOn {
		v.Mode = ModeAlwaysOn
	}
	if d.Run != nil {
		started := d.Run.CreatedAt
		v.StartedAt = &started
	}
	return v
}

func providerError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, contract.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, contract.ErrNoCapacity):
		return ErrNoRoom
	case errors.Is(err, contract.ErrInvalid):
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	case errors.Is(err, contract.ErrUnsupported):
		return ErrUnsupported
	case errors.Is(err, contract.ErrBusy):
		return fmt.Errorf("%w: %w", ErrBusy, err)
	case errors.Is(err, contract.ErrNoSpace):
		return ErrNoSpace
	case errors.Is(err, contract.ErrTooLarge):
		return fmt.Errorf("%w: %w", ErrTooLarge, err)
	}
	return err
}
