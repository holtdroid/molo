// Package lease decides who drives each device: one executor at a time, a
// priority queue for the rest, cooperative preemption at call boundaries
// and the owner's pause, stop, take over and release. The lease row and the
// owner's switches live in sqlite; the queue of waiting callers is in memory.
package lease

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

type Kind string

const (
	KindOwner Kind = "owner"
	KindMCP   Kind = "mcp"
	KindRun   Kind = "run"
)

const (
	PriorityOwner    = 100
	PriorityMCP      = 50
	PriorityRun      = 40
	PrioritySchedule = 10
)

const (
	Sticky         = 120 * time.Second
	DefaultTTL     = 2 * time.Minute
	AtomicMax      = 30 * time.Second
	DefaultMaxWait = 10 * time.Minute
	DefaultPoll    = time.Second
)

const (
	CodeBusy             = "device_busy"
	CodePaused           = "paused_by_owner"
	CodeStopped          = "stopped_by_owner"
	CodePreemptedByOwner = "preempted_by_owner"
	CodePreempted        = "preempted"
)

type Holder struct {
	Kind     Kind   `json:"kind" enum:"owner,mcp,run"`
	ID       string `json:"id" doc:"MCP token id, run id, or owner"`
	Name     string `json:"name"`
	Token    string `json:"token,omitempty" doc:"MCP token behind the executor"`
	Priority int    `json:"priority"`
}

func (h Holder) same(o Holder) bool { return h.Kind == o.Kind && h.ID == o.ID }

var owner = Holder{Kind: KindOwner, ID: "owner", Name: "owner", Priority: PriorityOwner}

// Error says why a caller does not have the device.
type Error struct {
	Code       string
	Holder     *Holder
	Position   int
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	msg := e.Code
	if e.Holder != nil {
		msg += ": held by " + e.Holder.Name
	}
	return msg
}

func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

type QueueEntry struct {
	Holder
	Since time.Time  `json:"since"`
	Until *time.Time `json:"until,omitempty" doc:"when the caller gives up waiting"`
}

type DeviceLease struct {
	Holder    *Holder      `json:"holder,omitempty"`
	Active    bool         `json:"active" doc:"the holder is inside a call or a run; false while an agent's lease lingers between its calls"`
	Since     *time.Time   `json:"since,omitempty"`
	ExpiresAt *time.Time   `json:"expiresAt,omitempty" doc:"when the lease lapses; absent while the owner holds it"`
	Atomic    bool         `json:"atomic,omitempty" doc:"the holder is inside an atomic step and is not preempted"`
	Queue     []QueueEntry `json:"queue"`
	Paused    bool         `json:"paused"`
	Stopped   bool         `json:"stopped"`
}

// Change is one thing that happened to a device's lease.
type Change struct {
	Device string
	What   string
	By     Holder
}

type Options struct {
	DB       *db.DB
	Now      func() time.Time
	Poll     time.Duration
	Logger   *slog.Logger
	OnChange func(Change)
}

type Manager struct {
	opts    Options
	mu      sync.Mutex
	seq     int64
	devices map[string]*device
	pending []Change
}

type device struct {
	holder  *Holder
	gen     int64
	refs    int
	since   time.Time
	expires time.Time
	ttl     time.Duration
	sticky  time.Duration
	atomic  time.Time
	paused  bool
	stopped bool
	waiters []*waiter
	changed chan struct{}
}

type waiter struct {
	h     Holder
	seq   int64
	since time.Time
	until time.Time
}

type Request struct {
	Holder
	Wait   time.Duration
	TTL    time.Duration
	Sticky time.Duration
}

func New(opts Options) *Manager {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	opts.Poll = cmp.Or(opts.Poll, DefaultPoll)
	return &Manager{opts: opts, devices: map[string]*device{}}
}

// Load restores the owner's switches and takeovers; any other holder was a
// caller of the previous process and is dropped.
func (m *Manager) Load(ctx context.Context) error {
	if m.opts.DB == nil {
		return nil
	}
	rows, err := m.opts.DB.ListDeviceLeases(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.unlock()
	for _, r := range rows {
		d := m.dev(r.DeviceID)
		d.paused, d.stopped = r.Paused, r.Stopped
		if Kind(r.HolderKind) == KindOwner {
			h := owner
			d.holder, d.refs = &h, 1
			if r.Since != nil {
				d.since = *r.Since
			}
		} else if r.HolderKind != "" {
			m.save(r.DeviceID, d)
		}
	}
	return nil
}

func (m *Manager) unlock() {
	pending := m.pending
	m.pending = nil
	m.mu.Unlock()
	if m.opts.OnChange != nil {
		for _, c := range pending {
			m.opts.OnChange(c)
		}
	}
}

func (m *Manager) dev(id string) *device {
	d := m.devices[id]
	if d == nil {
		d = &device{changed: make(chan struct{})}
		m.devices[id] = d
	}
	return d
}

func (m *Manager) changed(id string, d *device, what string, by Holder, persist bool) {
	close(d.changed)
	d.changed = make(chan struct{})
	if persist {
		m.save(id, d)
	}
	if what != "" {
		m.pending = append(m.pending, Change{Device: id, What: what, By: by})
	}
}

func (m *Manager) save(id string, d *device) {
	if m.opts.DB == nil {
		return
	}
	p := db.UpsertDeviceLeaseParams{DeviceID: id, Paused: d.paused, Stopped: d.stopped, UpdatedAt: m.opts.Now().UTC()}
	if h := d.holder; h != nil {
		since := d.since.UTC()
		p.HolderKind, p.HolderID, p.HolderName, p.HolderToken, p.Priority, p.Since = string(h.Kind), h.ID, h.Name, h.Token, int64(h.Priority), &since
		if !d.expires.IsZero() {
			exp := d.expires.UTC()
			p.ExpiresAt = &exp
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.opts.DB.UpsertDeviceLease(ctx, p); err != nil {
		m.opts.Logger.Warn("device lease not saved", "device", id, "err", err)
	}
}

func (m *Manager) expire(id string, d *device, now time.Time) {
	if d.holder != nil && !d.expires.IsZero() && !now.Before(d.expires) {
		by := *d.holder
		d.holder, d.refs = nil, 0
		m.changed(id, d, "expired", by, true)
	}
}

func before(a, b *waiter) bool {
	if a.h.Priority != b.h.Priority {
		return a.h.Priority > b.h.Priority
	}
	return a.seq < b.seq
}

func (d *device) sorted() []*waiter {
	out := slices.Clone(d.waiters)
	slices.SortStableFunc(out, func(a, b *waiter) int {
		if before(a, b) {
			return -1
		}
		if before(b, a) {
			return 1
		}
		return 0
	})
	return out
}

func (d *device) position(w *waiter) int {
	n := 1
	for _, o := range d.waiters {
		if o != w && before(o, w) {
			n++
		}
	}
	return n
}

func (d *device) atomicNow(now time.Time) bool { return now.Before(d.atomic) }

// free says whether w may take the device now.
func (d *device) free(w *waiter, now time.Time) bool {
	if d.stopped || d.paused {
		return false
	}
	h := d.holder
	own := h != nil && (h.same(w.h) || d.refs == 0 && h.Kind == KindMCP && h.Token != "" && h.Token == w.h.Token)
	for _, o := range d.waiters {
		if o != w && before(o, w) && (!own || o.h.Priority > w.h.Priority) {
			return false
		}
	}
	switch {
	case h == nil, own:
		return true
	case d.refs > 0:
		return false
	}
	return w.h.Priority > h.Priority
}

func (m *Manager) grant(id string, d *device, req Request, now time.Time) *Lease {
	if d.holder != nil && d.holder.same(req.Holder) {
		d.refs++
		if d.refs > 1 {
			if exp := now.Add(cmp.Or(req.TTL, DefaultTTL)); exp.After(d.expires) {
				d.expires = exp
			}
			return &Lease{m: m, device: id, h: req.Holder, gen: d.gen}
		}
	} else {
		h := req.Holder
		d.gen++
		d.holder, d.refs, d.since, d.atomic = &h, 1, now, time.Time{}
		m.changed(id, d, "acquired", h, true)
	}
	d.ttl, d.sticky = cmp.Or(req.TTL, DefaultTTL), req.Sticky
	d.expires = now.Add(d.ttl)
	return &Lease{m: m, device: id, h: req.Holder, gen: d.gen}
}

func (m *Manager) refuse(d *device, req Request, w *waiter, now time.Time) *Error {
	switch {
	case d.stopped:
		return &Error{Code: CodeStopped}
	case d.paused:
		return &Error{Code: CodePaused}
	}
	e := &Error{Code: CodeBusy, Position: 1}
	if w != nil {
		e.Position = d.position(w)
	} else {
		for _, o := range d.waiters {
			if o.h.Priority >= req.Priority {
				e.Position++
			}
		}
	}
	if h := d.holder; h != nil {
		hc := *h
		e.Holder = &hc
		switch {
		case h.Kind == KindOwner && d.expires.IsZero():
			e.RetryAfter = time.Minute
		case d.refs == 0 && !d.expires.IsZero():
			e.RetryAfter = d.expires.Sub(now)
		default:
			e.RetryAfter = 5 * time.Second
		}
	} else {
		e.RetryAfter = 5 * time.Second
	}
	return e
}

func (d *device) drop(w *waiter) {
	d.waiters = slices.DeleteFunc(d.waiters, func(o *waiter) bool { return o == w })
}

// Acquire gives the device to req or waits for it in the queue up to
// req.Wait. MCP callers are not queued behind the owner's switches or
// takeover: they get the reason at once.
func (m *Manager) Acquire(ctx context.Context, id string, req Request) (*Lease, error) {
	m.mu.Lock()
	now := m.opts.Now()
	d := m.dev(id)
	m.expire(id, d, now)
	m.seq++
	w := &waiter{h: req.Holder, seq: m.seq, since: now, until: now.Add(req.Wait)}
	if req.Kind != KindOwner && d.stopped {
		defer m.unlock()
		return nil, &Error{Code: CodeStopped}
	}
	if d.free(w, now) {
		defer m.unlock()
		return m.grant(id, d, req, now), nil
	}
	interactive := req.Kind == KindMCP && (d.paused || (d.holder != nil && d.holder.Kind == KindOwner))
	if req.Wait <= 0 || interactive {
		defer m.unlock()
		return nil, m.refuse(d, req, nil, now)
	}
	d.waiters = append(d.waiters, w)
	m.changed(id, d, "queued", req.Holder, false)
	return m.wait(ctx, id, d, w, req)
}

func (m *Manager) wait(ctx context.Context, id string, d *device, w *waiter, req Request) (*Lease, error) {
	for {
		ch := d.changed
		m.unlock()
		t := time.NewTimer(m.opts.Poll)
		select {
		case <-ctx.Done():
		case <-ch:
		case <-t.C:
		}
		t.Stop()
		m.mu.Lock()
		now := m.opts.Now()
		m.expire(id, d, now)
		if err := ctx.Err(); err != nil {
			d.drop(w)
			m.changed(id, d, "left", req.Holder, false)
			m.unlock()
			return nil, err
		}
		if d.stopped && req.Kind != KindOwner {
			d.drop(w)
			m.changed(id, d, "left", req.Holder, false)
			m.unlock()
			return nil, &Error{Code: CodeStopped}
		}
		if req.Kind == KindMCP && (d.paused || d.holder != nil && d.holder.Kind == KindOwner) {
			e := m.refuse(d, req, w, now)
			d.drop(w)
			m.changed(id, d, "left", req.Holder, false)
			m.unlock()
			return nil, e
		}
		if d.free(w, now) {
			d.drop(w)
			l := m.grant(id, d, req, now)
			l.seq = w.seq
			m.unlock()
			return l, nil
		}
		if !now.Before(w.until) {
			e := m.refuse(d, req, w, now)
			d.drop(w)
			m.changed(id, d, "skipped", req.Holder, false)
			m.unlock()
			return nil, e
		}
	}
}

// State is the device's lease and queue.
func (m *Manager) State(id string) DeviceLease {
	m.mu.Lock()
	defer m.unlock()
	now := m.opts.Now()
	d := m.dev(id)
	m.expire(id, d, now)
	st := DeviceLease{Paused: d.paused, Stopped: d.stopped, Queue: []QueueEntry{}}
	if h := d.holder; h != nil {
		hc := *h
		since := d.since.UTC()
		st.Holder, st.Active, st.Since, st.Atomic = &hc, d.refs > 0, &since, d.atomicNow(now)
		if !d.expires.IsZero() {
			exp := d.expires.UTC()
			st.ExpiresAt = &exp
		}
	}
	for _, w := range d.sorted() {
		wt := QueueEntry{Holder: w.h, Since: w.since.UTC()}
		if w.until.Sub(w.since) < 24*time.Hour {
			until := w.until.UTC()
			wt.Until = &until
		}
		st.Queue = append(st.Queue, wt)
	}
	return st
}

func (m *Manager) owned(id string, f func(d *device) string) DeviceLease {
	m.mu.Lock()
	d := m.dev(id)
	m.expire(id, d, m.opts.Now())
	if what := f(d); what != "" {
		m.changed(id, d, what, owner, true)
	}
	m.unlock()
	return m.State(id)
}

// Pause stops new executors from starting and pauses the current one at its
// next call.
func (m *Manager) Pause(id string) DeviceLease {
	return m.owned(id, func(d *device) string {
		if d.paused {
			return ""
		}
		d.paused = true
		return "paused"
	})
}

// Resume lifts a pause or a stop.
func (m *Manager) Resume(id string) DeviceLease {
	return m.owned(id, func(d *device) string {
		if !d.paused && !d.stopped {
			return ""
		}
		d.paused, d.stopped = false, false
		return "resumed"
	})
}

// Stop ends the current executor at its next call, empties the queue and
// refuses new ones until Resume.
func (m *Manager) Stop(id string) DeviceLease {
	return m.owned(id, func(d *device) string {
		if d.stopped {
			return ""
		}
		d.stopped = true
		if d.holder != nil && d.holder.Kind != KindOwner {
			d.holder, d.refs = nil, 0
		}
		return "stopped"
	})
}

// Takeover gives the device to the owner with no timer.
func (m *Manager) Takeover(id string) DeviceLease {
	return m.owned(id, func(d *device) string {
		if d.holder != nil && d.holder.Kind == KindOwner {
			return ""
		}
		h := owner
		d.holder, d.refs, d.since, d.expires, d.atomic = &h, 1, m.opts.Now(), time.Time{}, time.Time{}
		return "takeover"
	})
}

// Release hands the device back from the owner to the queue.
func (m *Manager) Release(id string) DeviceLease {
	return m.owned(id, func(d *device) string {
		if d.holder == nil || d.holder.Kind != KindOwner {
			return ""
		}
		d.holder, d.refs = nil, 0
		return "released_by_owner"
	})
}

// Revoke frees every device an MCP token holds between its calls.
func (m *Manager) Revoke(token string) {
	m.mu.Lock()
	defer m.unlock()
	for id, d := range m.devices {
		if h := d.holder; h != nil && h.Kind == KindMCP && h.Token == token && d.refs == 0 {
			by := *h
			d.holder = nil
			m.changed(id, d, "released", by, true)
		}
	}
}

// Forget drops a deleted device's lease.
func (m *Manager) Forget(id string) {
	m.mu.Lock()
	if d := m.devices[id]; d != nil {
		d.stopped, d.holder, d.refs = true, nil, 0
		m.changed(id, d, "", owner, false)
		delete(m.devices, id)
	}
	m.unlock()
	if m.opts.DB != nil {
		if err := m.opts.DB.DeleteDeviceLease(context.Background(), id); err != nil {
			m.opts.Logger.Warn("device lease not deleted", "device", id, "err", err)
		}
	}
}

// Lease is one caller's hold on a device.
type Lease struct {
	m      *Manager
	device string
	h      Holder
	seq    int64
	gen    int64
	mu     sync.Mutex
	done   bool
}

func (l *Lease) holds(d *device) bool {
	return d != nil && d.holder != nil && d.holder.same(l.h) && d.gen == l.gen
}

func (l *Lease) Device() string { return l.device }

func (l *Lease) Holder() Holder { return l.h }

func (l *Lease) state(strict bool) (*device, error) {
	m := l.m
	now := m.opts.Now()
	d := m.devices[l.device]
	if d == nil {
		return nil, &Error{Code: CodeStopped}
	}
	m.expire(l.device, d, now)
	if d.stopped && l.h.Kind != KindOwner {
		return d, &Error{Code: CodeStopped}
	}
	if !l.holds(d) {
		e := &Error{Code: CodePreempted}
		if d.holder != nil {
			hc := *d.holder
			e.Holder = &hc
			if hc.Kind == KindOwner {
				e.Code = CodePreemptedByOwner
			}
		}
		return d, e
	}
	d.expires = now.Add(d.ttl)
	if !strict || d.atomicNow(now) || l.h.Kind == KindOwner {
		return d, nil
	}
	if d.paused {
		return d, &Error{Code: CodePaused}
	}
	if q := d.sorted(); len(q) > 0 && q[0].h.Priority > l.h.Priority {
		wh := q[0].h
		return d, &Error{Code: CodePreempted, Holder: &wh}
	}
	return d, nil
}

// Check is the call-boundary test: nil while the caller keeps the device;
// otherwise the owner paused or stopped it, took it over, or someone with a
// higher priority waits. It also renews the lease.
func (l *Lease) Check() error {
	l.m.mu.Lock()
	defer l.m.unlock()
	_, err := l.state(true)
	return err
}

// Held is Check without pause and preemption: nil unless the device was
// stopped or taken away.
func (l *Lease) Held() error {
	l.m.mu.Lock()
	defer l.m.unlock()
	_, err := l.state(false)
	return err
}

// Yield gives the device up when Check says so and waits in the queue,
// ahead of later callers of the same priority, until it is back; it reports
// whether it waited. Only a stop or ctx end it with an error.
func (l *Lease) Yield(ctx context.Context) (bool, error) {
	m := l.m
	m.mu.Lock()
	d, err := l.state(true)
	if err == nil {
		m.unlock()
		return false, nil
	}
	if IsCode(err, CodeStopped) || d == nil {
		m.unlock()
		return false, err
	}
	now := m.opts.Now()
	ttl := d.ttl
	if l.holds(d) {
		d.holder, d.refs = nil, 0
	}
	w := &waiter{h: l.h, seq: l.seq, since: now, until: now.Add(100 * 365 * 24 * time.Hour)}
	if w.seq == 0 {
		m.seq++
		w.seq = m.seq
	}
	d.waiters = append(d.waiters, w)
	m.changed(l.device, d, "preempted", l.h, true)
	back, err := m.wait(ctx, l.device, d, w, Request{Holder: l.h, TTL: ttl})
	if err != nil {
		return true, err
	}
	l.seq, l.gen = back.seq, back.gen
	return true, nil
}

// Atomic shields the holder from preemption and pause for up to AtomicMax.
func (l *Lease) Atomic(on bool) {
	m := l.m
	m.mu.Lock()
	defer m.unlock()
	d := m.devices[l.device]
	if !l.holds(d) {
		return
	}
	if on {
		d.atomic = m.opts.Now().Add(AtomicMax)
	} else {
		d.atomic = time.Time{}
	}
}

// Release ends this hold. An MCP holder keeps the device idle for Sticky so
// that lower priorities do not slip in between its calls.
func (l *Lease) Release() {
	m := l.m
	l.mu.Lock()
	if l.done {
		l.mu.Unlock()
		return
	}
	l.done = true
	l.mu.Unlock()
	m.mu.Lock()
	defer m.unlock()
	d := m.devices[l.device]
	if !l.holds(d) {
		return
	}
	d.refs--
	if d.refs > 0 {
		return
	}
	d.refs, d.atomic = 0, time.Time{}
	if d.sticky > 0 {
		d.expires = m.opts.Now().Add(d.sticky)
		m.changed(l.device, d, "", l.h, false)
		return
	}
	d.holder = nil
	m.changed(l.device, d, "released", l.h, true)
}

type ctxKey struct{}

func With(ctx context.Context, l *Lease) context.Context { return context.WithValue(ctx, ctxKey{}, l) }

func From(ctx context.Context) *Lease {
	l, _ := ctx.Value(ctxKey{}).(*Lease)
	return l
}

func (e *Error) Hint() string {
	switch e.Code {
	case CodePaused:
		return "the owner paused the queue on this device; wait for them to resume, check molo_look state"
	case CodeStopped:
		return "the owner stopped agents on this device; do not continue without a new instruction from the user"
	case CodePreemptedByOwner:
		return "the owner took over this device; stop acting and wait until they release it (molo_look state shows the lease)"
	case CodePreempted:
		return "a higher-priority executor needs the device"
	}
	who := "another executor"
	if e.Holder != nil {
		who = fmt.Sprintf("%s (%s)", e.Holder.Name, e.Holder.Kind)
		if e.Holder.Kind == KindOwner {
			return "the owner holds this device; wait until they release it"
		}
	}
	return fmt.Sprintf("%s holds this device; you are number %d in its queue, call again after retryAfterMs", who, e.Position)
}
