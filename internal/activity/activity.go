// Package activity is what MCP agents do on each device, as a ring of
// recent events per device with live subscribers, and the owner's pause and
// stop switch. It lives in memory: a restart empties it and resumes every
// device.
package activity

import (
	"sync"
	"time"
)

const DefaultSize = 500

type ActorKind string

const (
	ActorAgent  ActorKind = "agent"
	ActorOwner  ActorKind = "owner"
	ActorServer ActorKind = "server"
	ActorScript ActorKind = "script"
)

type Actor struct {
	Kind  ActorKind `json:"kind" enum:"agent,owner,server,script"`
	Name  string    `json:"name"`
	Token string    `json:"token,omitempty" doc:"id of the agent's MCP token"`
}

type Type string

const (
	TypeCall    Type = "call"
	TypeStep    Type = "step"
	TypeControl Type = "control"
	TypePower   Type = "power"
)

type Status string

const (
	StatusRunning Status = "running"
	StatusOK      Status = "ok"
	StatusFailed  Status = "failed"
	StatusPaused  Status = "paused"
	StatusStopped Status = "stopped"
)

type Step struct {
	Index    int    `json:"index" doc:"1-based position in the batch"`
	Kind     string `json:"kind"`
	Selector string `json:"selector,omitempty"`
	At       []int  `json:"at,omitempty" doc:"device pixels [x, y] of the touch"`
	Bounds   []int  `json:"bounds,omitempty" doc:"target element [x, y, w, h] in device pixels"`
	Chars    int    `json:"chars,omitempty" doc:"length of typed text; the text itself is never kept"`
}

// Event is one thing an agent, the owner or the server did. note and task come from the
// agent and are shown as plain text.
type Event struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Device string    `json:"device"`
	Actor  Actor     `json:"actor"`
	Type   Type      `json:"type" enum:"call,step,control,power"`
	Tool   string    `json:"tool,omitempty"`
	Action string    `json:"action,omitempty"`
	Task   string    `json:"task,omitempty"`
	Note   string    `json:"note,omitempty"`
	Step   *Step     `json:"step,omitempty"`
	Status Status    `json:"status" enum:"running,ok,failed,paused,stopped"`
	Error  string    `json:"error,omitempty"`
	MS     int64     `json:"ms,omitempty"`
}

type Control string

const (
	Running Control = "running"
	Paused  Control = "paused"
	Stopped Control = "stopped"
)

type device struct {
	events  []Event
	control Control
	subs    map[chan Event]struct{}
}

type Hub struct {
	mu      sync.Mutex
	size    int
	next    int64
	now     func() time.Time
	mask    func(string) string
	devices map[string]*device
}

func New(size int, now func() time.Time) *Hub {
	if size <= 0 {
		size = DefaultSize
	}
	if now == nil {
		now = time.Now
	}
	return &Hub{size: size, now: now, next: now().UnixMicro(), devices: map[string]*device{}}
}

func (h *Hub) dev(id string) *device {
	d := h.devices[id]
	if d == nil {
		d = &device{control: Running, subs: map[chan Event]struct{}{}}
		h.devices[id] = d
	}
	return d
}

// SetMask sets what scrubs the agent's task, note, selector and error text before an
// event is kept.
func (h *Hub) SetMask(mask func(string) string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mask = mask
}

// Publish stamps the event with an id and time, keeps it and hands it to
// subscribers; one too slow to keep up misses it.
func (h *Hub) Publish(e Event) Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	e.ID = h.next
	e.At = h.now().UTC()
	if h.mask != nil {
		e.Task, e.Note, e.Error = h.mask(e.Task), h.mask(e.Note), h.mask(e.Error)
		if e.Step != nil {
			step := *e.Step
			step.Selector = h.mask(step.Selector)
			e.Step = &step
		}
	}
	d := h.dev(e.Device)
	d.events = append(d.events, e)
	if over := len(d.events) - h.size; over > 0 {
		d.events = append(d.events[:0:0], d.events[over:]...)
	}
	for ch := range d.subs {
		select {
		case ch <- e:
		default:
		}
	}
	return e
}

// Since returns the kept events of a device newer than id, oldest first.
func (h *Hub) Since(device string, id int64) []Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Event
	for _, e := range h.dev(device).events {
		if e.ID > id {
			out = append(out, e)
		}
	}
	return out
}

// Subscribe returns the kept events newer than since and a channel of the
// ones that follow, until cancel.
func (h *Hub) Subscribe(device string, since int64) ([]Event, <-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	d := h.dev(device)
	var past []Event
	for _, e := range d.events {
		if e.ID > since {
			past = append(past, e)
		}
	}
	d.subs[ch] = struct{}{}
	h.mu.Unlock()
	return past, ch, func() {
		h.mu.Lock()
		delete(d.subs, ch)
		h.mu.Unlock()
	}
}

// Forget drops a deleted device's events and switch.
func (h *Hub) Forget(device string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.devices, device)
}

func (h *Hub) Control(device string) Control {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dev(device).control
}

// SetControl switches the device and records who did it.
func (h *Hub) SetControl(device string, c Control, by Actor) Event {
	h.mu.Lock()
	h.dev(device).control = c
	h.mu.Unlock()
	status := StatusRunning
	switch c {
	case Paused:
		status = StatusPaused
	case Stopped:
		status = StatusStopped
	}
	return h.Publish(Event{Device: device, Actor: by, Type: TypeControl, Status: status})
}
