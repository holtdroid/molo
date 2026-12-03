package devices

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	SessionOwner = "molo"
	refPrefix    = "molo-device/"
)

type Artifact struct {
	URL     string
	Package string
}

// Sessions keeps devices on a holtdroid provider through the Session
// contract: a device is a long-lived session, wake creates it and sleep
// deletes it. Device records live in memory; running sessions are adopted
// back by Restore from the artifactRef molo-device/{id}/{name}.
type Sessions struct {
	provider contract.Provider
	artifact Artifact
	now      func() time.Time

	mu      sync.Mutex
	devices map[string]*record
}

type record struct {
	Device
	session string
}

func NewSessions(p contract.Provider, artifact Artifact, now func() time.Time) *Sessions {
	if now == nil {
		now = time.Now
	}
	return &Sessions{provider: p, artifact: artifact, now: now, devices: map[string]*record{}}
}

func (s *Sessions) Restore(ctx context.Context) (int, error) {
	list, err := s.provider.List(ctx)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, sess := range list {
		id, name, ok := parseRef(sess.ArtifactRef)
		if sess.Owner != SessionOwner || !ok || s.devices[id] != nil {
			continue
		}
		r := &record{ID: id, Name: cmp.Or(name, id), Mode: ModeAlwaysOn, CreatedAt: sess.CreatedAt, session: sess.ID}
		r.apply(sess)
		s.devices[id] = r
		n++
	}
	return n, nil
}

func (s *Sessions) List(ctx context.Context) ([]Device, error) {
	list, err := s.provider.List(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]contract.Session, len(list))
	for _, sess := range list {
		byID[sess.ID] = sess
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Device, 0, len(s.devices))
	for _, r := range s.devices {
		if r.session != "" {
			if sess, ok := byID[r.session]; ok {
				r.apply(sess)
			} else {
				r.stopped()
			}
		}
		out = append(out, r.Device)
	}
	slices.SortFunc(out, func(a, b Device) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *Sessions) Get(ctx context.Context, id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.refresh(ctx, id)
	if err != nil {
		return Device{}, err
	}
	return r.Device, nil
}

func (s *Sessions) Create(ctx context.Context, spec Spec) (Device, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Device{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &record{ID: newID(), Name: spec.Name, Mode: spec.Mode, State: StateStopped, CreatedAt: s.now()}
	s.devices[r.ID] = r
	if spec.Mode == ModeAlwaysOn {
		if err := s.start(ctx, r); err != nil {
			delete(s.devices, r.ID)
			return Device{}, err
		}
	}
	return r.Device, nil
}

func (s *Sessions) Start(ctx context.Context, id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.refresh(ctx, id)
	if err != nil {
		return Device{}, err
	}
	if r.session == "" {
		if err := s.start(ctx, r); err != nil {
			return Device{}, err
		}
	}
	return r.Device, nil
}

func (s *Sessions) Stop(ctx context.Context, id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.devices[id]
	if !ok {
		return Device{}, ErrNotFound
	}
	if err := s.stop(ctx, r); err != nil {
		return Device{}, err
	}
	return r.Device, nil
}

func (s *Sessions) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.devices[id]
	if !ok {
		return ErrNotFound
	}
	if err := s.stop(ctx, r); err != nil {
		return err
	}
	delete(s.devices, id)
	return nil
}

func (s *Sessions) refresh(ctx context.Context, id string) (*record, error) {
	r, ok := s.devices[id]
	if !ok {
		return nil, ErrNotFound
	}
	if r.session == "" {
		return r, nil
	}
	sess, err := s.provider.Get(ctx, r.session)
	switch {
	case errors.Is(err, contract.ErrNotFound):
		r.stopped()
	case err != nil:
		return nil, err
	default:
		r.apply(sess)
	}
	return r, nil
}

func (s *Sessions) start(ctx context.Context, r *record) error {
	sess, err := s.provider.Create(ctx, contract.CreateSession{
		ArtifactURL: s.artifact.URL,
		ArtifactRef: refPrefix + r.ID + "/" + url.PathEscape(r.Name),
		Package:     s.artifact.Package,
		Owner:       SessionOwner,
	})
	if errors.Is(err, contract.ErrNoCapacity) {
		return fmt.Errorf("%w: %w", ErrNoRoom, err)
	}
	if err != nil {
		return err
	}
	r.session = sess.ID
	r.apply(sess)
	return nil
}

func (s *Sessions) stop(ctx context.Context, r *record) error {
	if r.session != "" {
		if err := s.provider.Delete(ctx, r.session); err != nil && !errors.Is(err, contract.ErrNotFound) {
			return err
		}
	}
	r.stopped()
	return nil
}

func parseRef(ref string) (id, name string, ok bool) {
	rest, ok := strings.CutPrefix(ref, refPrefix)
	if !ok {
		return "", "", false
	}
	id, escaped, _ := strings.Cut(rest, "/")
	name, _ = url.PathUnescape(escaped)
	return id, name, id != ""
}

func (r *record) stopped() {
	r.session, r.State, r.StartedAt = "", StateStopped, nil
}

func (r *record) apply(sess contract.Session) {
	started := sess.CreatedAt
	r.StartedAt = &started
	switch sess.State {
	case contract.StateReady:
		r.State = StateRunning
	case contract.StateStopping:
		r.State = StateStopping
	case contract.StateFailed:
		r.State = StateFailed
	default:
		r.State = StateStarting
	}
}
