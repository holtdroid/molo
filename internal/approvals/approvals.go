// Package approvals holds the owner's confirmations of risky agent steps: a
// molo_do confirm step asks, the owner approves or denies in the panel, and
// an unanswered request is denied after TTL. It lives in memory: a restart
// drops open requests, and agents ask again.
package approvals

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"sync"
	"time"
)

const (
	TTL      = 10 * time.Minute
	keep     = 10 * time.Minute
	MaxText  = 120
	Pending  = "pending"
	Approved = "approved"
	Denied   = "denied"
	Expired  = "expired"
)

var (
	ErrNotFound = errors.New("approvals: no such request")
	ErrDecided  = errors.New("approvals: the request was already answered or expired")
)

// Approval is one request. Text and Note come from the agent and are shown
// as plain text.
type Approval struct {
	ID         string     `json:"id"`
	Device     string     `json:"device"`
	Agent      string     `json:"agent" doc:"the token's name, or the script's"`
	AgentKind  string     `json:"agentKind" enum:"agent,script"`
	Token      string     `json:"token,omitempty"`
	Text       string     `json:"text" doc:"what the agent wants to do, e.g. Pay 4.99 €"`
	Note       string     `json:"note,omitempty"`
	Task       string     `json:"task,omitempty"`
	Status     string     `json:"status" enum:"pending,approved,denied,expired"`
	AskedAt    time.Time  `json:"askedAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	DecidedAt  *time.Time `json:"decidedAt,omitempty"`
	Step       int        `json:"-"`
	Call       string     `json:"-"`
	consumed   bool
	notifyDone chan struct{}
}

type Ask struct {
	Device, Agent, AgentKind, Token, Text, Note, Task string
	// Step and Call tie the request to one molo_do batch: the step's index
	// and a digest of the batch's steps.
	Step int
	Call string
}

type Store struct {
	mu       sync.Mutex
	now      func() time.Time
	items    map[string]*Approval
	onChange func(Approval)
}

// New calls onChange, when set, after every request and decision.
func New(now func() time.Time, onChange func(Approval)) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: now, items: map[string]*Approval{}, onChange: onChange}
}

func (s *Store) Ask(in Ask) Approval {
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	now := s.now().UTC()
	a := &Approval{
		ID: "ap_" + hex.EncodeToString(idb), Device: in.Device, Agent: in.Agent, AgentKind: in.AgentKind, Token: in.Token,
		Text: in.Text, Note: in.Note, Task: in.Task, Status: Pending, AskedAt: now, ExpiresAt: now.Add(TTL),
		Step: in.Step, Call: in.Call, notifyDone: make(chan struct{}),
	}
	s.mu.Lock()
	gone := s.prune(now)
	s.items[a.ID] = a
	out := a.view()
	s.mu.Unlock()
	for _, g := range gone {
		s.changed(g)
	}
	s.changed(out)
	return out
}

func (a *Approval) view() Approval {
	out := *a
	out.notifyDone = nil
	return out
}

// expire marks a pending request expired once its time is up; the caller
// holds the lock and reports the change.
func (s *Store) expire(a *Approval, now time.Time) bool {
	if a.Status != Pending || now.Before(a.ExpiresAt) {
		return false
	}
	a.Status = Expired
	at := a.ExpiresAt
	a.DecidedAt = &at
	close(a.notifyDone)
	return true
}

// prune expires overdue requests nobody looked at and drops answered ones
// after keep; it returns the newly expired ones for the caller to report.
func (s *Store) prune(now time.Time) []Approval {
	var gone []Approval
	for id, a := range s.items {
		if s.expire(a, now) {
			gone = append(gone, a.view())
		}
		if a.Status != Pending && a.DecidedAt != nil && now.Sub(*a.DecidedAt) > keep {
			delete(s.items, id)
		}
	}
	return gone
}

func (s *Store) changed(a Approval) {
	if s.onChange != nil {
		s.onChange(a)
	}
}

func (s *Store) Get(id string) (Approval, error) {
	s.mu.Lock()
	a, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return Approval{}, ErrNotFound
	}
	expired := s.expire(a, s.now())
	out := a.view()
	s.mu.Unlock()
	if expired {
		s.changed(out)
	}
	return out, nil
}

// Pending lists the open requests, oldest first.
func (s *Store) Pending() []Approval {
	now := s.now()
	var out, gone []Approval
	s.mu.Lock()
	for _, a := range s.items {
		if s.expire(a, now) {
			gone = append(gone, a.view())
		}
		if a.Status == Pending {
			out = append(out, a.view())
		}
	}
	s.mu.Unlock()
	for _, a := range gone {
		s.changed(a)
	}
	slices.SortFunc(out, func(a, b Approval) int { return a.AskedAt.Compare(b.AskedAt) })
	if out == nil {
		out = []Approval{}
	}
	return out
}

// Decide approves or denies a pending request.
func (s *Store) Decide(id string, approve bool) (Approval, error) {
	now := s.now().UTC()
	s.mu.Lock()
	a, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return Approval{}, ErrNotFound
	}
	if s.expire(a, now) {
		out := a.view()
		s.mu.Unlock()
		s.changed(out)
		return out, ErrDecided
	}
	if a.Status != Pending {
		out := a.view()
		s.mu.Unlock()
		return out, ErrDecided
	}
	a.Status = Denied
	if approve {
		a.Status = Approved
	}
	a.DecidedAt = &now
	close(a.notifyDone)
	out := a.view()
	s.mu.Unlock()
	s.changed(out)
	return out, nil
}

// Wait blocks until the request is answered, expires, d passes or ctx ends,
// and returns its state then.
func (s *Store) Wait(ctx context.Context, id string, d time.Duration) (Approval, error) {
	s.mu.Lock()
	a, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return Approval{}, ErrNotFound
	}
	done := a.notifyDone
	left := a.ExpiresAt.Sub(s.now())
	s.mu.Unlock()
	t := time.NewTimer(max(min(d, left), 0))
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	case <-ctx.Done():
	}
	return s.Get(id)
}

// Consume marks an approved request used, so one approval lets one step
// through.
func (s *Store) Consume(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.items[id]
	if !ok || a.Status != Approved || a.consumed {
		return false
	}
	a.consumed = true
	return true
}
