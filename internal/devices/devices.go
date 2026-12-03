// Package devices is the server's view of persistent devices, kept by a
// holtdroid provider through its Devices extension. The provider is the
// source of truth: nothing here outlives a request.
package devices

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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
)

var (
	ErrNotFound    = errors.New("devices: no such device")
	ErrInvalid     = errors.New("devices: invalid device")
	ErrNoRoom      = errors.New("devices: no free slot on the provider")
	ErrNotRunning  = errors.New("devices: the device is not running")
	ErrUnsupported = errors.New("devices: the provider keeps no persistent devices")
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
}

type Spec struct {
	Name    string `json:"name" minLength:"1" maxLength:"64"`
	Mode    Mode   `json:"mode,omitempty" enum:"always-on,on-demand" doc:"defaults to always-on"`
	Android string `json:"android,omitempty" doc:"one of the versions in GET /api/v1/settings; empty takes the server's default"`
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
}

// Client manages the owner's devices on a provider's /v1/devices.
type Client struct {
	p    *contract.ProviderClient
	opts Options
}

func New(p *contract.ProviderClient, opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Client{p: p, opts: opts}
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
	out := make([]Device, 0, len(list))
	for _, d := range list {
		if d.Owner == Owner {
			out = append(out, view(d))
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
	return view(d), nil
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
	id := newID()
	d, err := c.p.PutDevice(ctx, id, contract.DeviceSpec{
		Name: spec.Name, Owner: Owner, Mode: contract.DeviceMode(spec.Mode), Android: android, Screen: c.opts.Screen,
	})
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
	return view(d), nil
}

// Rename changes the device's name and keeps the rest of its spec.
func (c *Client) Rename(ctx context.Context, id, name string) (Device, error) {
	name, err := normalizeName(name)
	if err != nil {
		return Device{}, err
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
	return view(d), nil
}

type Slots struct {
	Used  int `json:"used"`
	Total int `json:"total"`
}

// Info is what a new device can be: the provider's slots and versions.
type Info struct {
	Slots    Slots    `json:"slots"`
	Versions []string `json:"versions" doc:"versions a new device can run, newest first; empty when the provider offers no choice"`
	Default  string   `json:"defaultVersion,omitempty" doc:"what a new device runs when it names no version"`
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
	info.Default = c.opts.Android
	if len(caps.Versions) > 0 && !slices.Contains(caps.Versions, info.Default) {
		info.Default = caps.Versions[0]
	}
	return info, nil
}

func (c *Client) Start(ctx context.Context, id string) (Device, error) {
	return c.power(ctx, id, c.p.StartDevice)
}

func (c *Client) Stop(ctx context.Context, id string) (Device, error) {
	return c.power(ctx, id, c.p.StopDevice)
}

func (c *Client) Delete(ctx context.Context, id string) error {
	if _, err := c.get(ctx, id); err != nil {
		return err
	}
	return providerError(c.p.DeleteDevice(ctx, id))
}

// AgentURL is where the agent of the device's current run listens.
func (c *Client) AgentURL(ctx context.Context, id string) (string, error) {
	d, err := c.get(ctx, id)
	if err != nil {
		return "", err
	}
	if d.State != contract.DeviceRunning || d.Run == nil || d.Run.AgentURL == "" {
		return "", ErrNotRunning
	}
	return d.Run.AgentURL, nil
}

// Reconcile starts the always-on devices that are stopped, as after a
// restart of the host. Only a provider that can't list its devices is an
// error; a device that fails to start is logged and left stopped.
func (c *Client) Reconcile(ctx context.Context) (int, error) {
	list, err := c.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if d.Mode != ModeAlwaysOn || d.State != StateStopped {
			continue
		}
		if _, err := c.p.StartDevice(ctx, d.ID); err != nil {
			c.opts.Logger.Warn("always-on device did not start", "device", d.ID, "err", providerError(err))
			continue
		}
		n++
	}
	return n, nil
}

func (c *Client) power(ctx context.Context, id string, op func(context.Context, string) (contract.Device, error)) (Device, error) {
	if _, err := c.get(ctx, id); err != nil {
		return Device{}, err
	}
	d, err := op(ctx, id)
	if err != nil {
		return Device{}, providerError(err)
	}
	return view(d), nil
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

func view(d contract.Device) Device {
	v := Device{
		ID: d.ID, Name: d.Name, Mode: ModeOnDemand, State: State(d.State), Reason: d.Reason,
		Android: d.Android, Screen: d.Screen, AgentPath: AgentPath(d.ID), CreatedAt: d.CreatedAt,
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
	}
	return err
}
