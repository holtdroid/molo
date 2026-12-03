// Package devices is the server's view of persistent devices behind a
// Provider: Sessions on a holtdroid provider, or Fake in memory for tests.
package devices

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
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

const MaxNameLen = 64

var (
	ErrNotFound = errors.New("devices: no such device")
	ErrInvalid  = errors.New("devices: invalid device")
	ErrNoRoom   = errors.New("devices: no free slot on the provider")
)

type Device struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Mode      Mode       `json:"mode" enum:"always-on,on-demand"`
	State     State      `json:"state" enum:"stopped,starting,running,stopping,failed"`
	CreatedAt time.Time  `json:"createdAt"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
}

type Spec struct {
	Name string `json:"name" minLength:"1" maxLength:"64"`
	Mode Mode   `json:"mode,omitempty" enum:"always-on,on-demand" doc:"defaults to always-on"`
}

func (s Spec) Normalize() (Spec, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || utf8.RuneCountInString(s.Name) > MaxNameLen {
		return s, fmt.Errorf("%w: a name has 1 to %d characters", ErrInvalid, MaxNameLen)
	}
	switch s.Mode {
	case "":
		s.Mode = ModeAlwaysOn
	case ModeAlwaysOn, ModeOnDemand:
	default:
		return s, fmt.Errorf("%w: mode %q", ErrInvalid, s.Mode)
	}
	return s, nil
}

type Provider interface {
	List(ctx context.Context) ([]Device, error)
	Get(ctx context.Context, id string) (Device, error)
	Create(ctx context.Context, spec Spec) (Device, error)
	Start(ctx context.Context, id string) (Device, error)
	Stop(ctx context.Context, id string) (Device, error)
	Delete(ctx context.Context, id string) error
}

// Fake keeps devices in memory and switches states instantly.
type Fake struct {
	mu      sync.Mutex
	devices map[string]Device
	now     func() time.Time
}

func NewFake(now func() time.Time) *Fake {
	if now == nil {
		now = time.Now
	}
	return &Fake{devices: map[string]Device{}, now: now}
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "dev_" + hex.EncodeToString(b)
}

func (f *Fake) List(context.Context) ([]Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Device, 0, len(f.devices))
	for _, d := range f.devices {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Device) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (f *Fake) Get(_ context.Context, id string) (Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[id]
	if !ok {
		return Device{}, ErrNotFound
	}
	return d, nil
}

func (f *Fake) Create(_ context.Context, spec Spec) (Device, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Device{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	d := Device{ID: newID(), Name: spec.Name, Mode: spec.Mode, State: StateStopped, CreatedAt: now}
	if spec.Mode == ModeAlwaysOn {
		d.State, d.StartedAt = StateRunning, &now
	}
	f.devices[d.ID] = d
	return d, nil
}

func (f *Fake) set(id string, fn func(*Device)) (Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[id]
	if !ok {
		return Device{}, ErrNotFound
	}
	fn(&d)
	f.devices[id] = d
	return d, nil
}

func (f *Fake) Start(_ context.Context, id string) (Device, error) {
	return f.set(id, func(d *Device) {
		if d.State != StateRunning {
			now := f.now()
			d.State, d.StartedAt = StateRunning, &now
		}
	})
}

func (f *Fake) Stop(_ context.Context, id string) (Device, error) {
	return f.set(id, func(d *Device) { d.State, d.StartedAt = StateStopped, nil })
}

func (f *Fake) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.devices[id]; !ok {
		return ErrNotFound
	}
	delete(f.devices, id)
	return nil
}
