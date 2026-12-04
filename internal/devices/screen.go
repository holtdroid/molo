package devices

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/db"
)

// ScreenOffDelay is how long a running device's screen stays on after its
// last viewer left or the last agent call that needed it.
const ScreenOffDelay = 30 * time.Second

const screenOffTimeout = 10 * time.Second

// ScreenStore keeps the owner's "screen off when nobody watches" choice per
// device; a device without one has it on.
type ScreenStore interface {
	ScreenOff(ctx context.Context) (map[string]bool, error)
	SetScreenOff(ctx context.Context, id string, on bool) error
	DeleteScreenOff(ctx context.Context, id string) error
}

type DBScreen struct{ DB *db.DB }

func (s DBScreen) ScreenOff(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.ListDeviceScreen(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.DeviceID] = r.ScreenOff != 0
	}
	return out, nil
}

func (s DBScreen) SetScreenOff(ctx context.Context, id string, on bool) error {
	v := int64(0)
	if on {
		v = 1
	}
	return s.DB.PutDeviceScreen(ctx, db.PutDeviceScreenParams{DeviceID: id, ScreenOff: v})
}

func (s DBScreen) DeleteScreenOff(ctx context.Context, id string) error {
	return s.DB.DeleteDeviceScreen(ctx, id)
}

type memoryScreen struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (m *memoryScreen) ScreenOff(context.Context) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.ids), nil
}

func (m *memoryScreen) SetScreenOff(_ context.Context, id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ids[id] = on
	return nil
}

func (m *memoryScreen) DeleteScreenOff(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.ids, id)
	return nil
}

type screen struct {
	op      sync.Mutex
	viewers int
	gen     uint64
	pending bool
	offRun  time.Time
}

func screenOffOn(settings map[string]bool, id string) bool {
	on, ok := settings[id]
	return !ok || on
}

// Watch counts a viewer of the device's screen until release is called and
// keeps the device in use meanwhile, like Hold. When the last viewer leaves,
// the screen goes off after ScreenOffDelay.
func (c *Client) Watch(id string) (release func()) {
	unhold := c.Hold(id)
	unuse := c.UseScreen(id)
	return func() {
		unuse()
		unhold()
	}
}

// UseScreen keeps the screen on for a call that needs it until release is
// called; call it before waking the screen, since it waits for a screen-off
// already on its way. With nobody else using the screen it goes off
// ScreenOffDelay after release.
func (c *Client) UseScreen(id string) (release func()) {
	c.mu.Lock()
	s := c.screen(id)
	c.mu.Unlock()
	s.op.Lock()
	c.mu.Lock()
	s.viewers++
	s.gen++
	s.pending = false
	s.offRun = time.Time{}
	c.mu.Unlock()
	s.op.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			s.viewers = max(s.viewers-1, 0)
			arm := s.viewers == 0 && c.screens[id] == s
			c.mu.Unlock()
			if arm {
				c.armScreen(id)
			}
		})
	}
}

// screen is the device's screen state; c.mu is held.
func (c *Client) screen(id string) *screen {
	s := c.screens[id]
	if s == nil {
		s = &screen{}
		c.screens[id] = s
	}
	return s
}

func (c *Client) armScreen(id string) {
	c.mu.Lock()
	s := c.screen(id)
	s.gen++
	s.pending = true
	gen := s.gen
	c.mu.Unlock()
	fire := c.opts.ScreenAfter(ScreenOffDelay)
	go func() {
		<-fire
		c.screenIdle(id, gen)
	}()
}

func (c *Client) screenIdle(id string, gen uint64) {
	c.mu.Lock()
	s := c.screens[id]
	c.mu.Unlock()
	if s == nil {
		return
	}
	s.op.Lock()
	defer s.op.Unlock()
	c.mu.Lock()
	due := s.gen == gen && s.viewers == 0
	if due {
		s.pending = false
	}
	c.mu.Unlock()
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), screenOffTimeout)
	defer cancel()
	settings, err := c.opts.Screens.ScreenOff(ctx)
	if err != nil || !screenOffOn(settings, id) {
		return
	}
	d, err := c.get(ctx, id)
	if err != nil || d.State != contract.DeviceRunning || d.Run == nil || d.Run.AgentURL == "" {
		return
	}
	if err := c.opts.ScreenOff(ctx, d.Run.AgentURL); err != nil {
		c.opts.Logger.Warn("screen did not go off", "device", id, "err", err)
		return
	}
	c.mu.Lock()
	s.offRun = d.Run.CreatedAt
	c.mu.Unlock()
	c.opts.Logger.Debug("screen off: nobody watches", "device", id)
}

// SweepScreens arms the screen-off of running devices nobody watches whose
// screen is on as far as the server knows: started by reconcile or woken
// by the owner without opening the screen.
func (c *Client) SweepScreens(ctx context.Context) error {
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return providerError(err)
	}
	settings, err := c.opts.Screens.ScreenOff(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Owner != Owner || d.State != contract.DeviceRunning || d.Run == nil || !screenOffOn(settings, d.ID) {
			continue
		}
		c.mu.Lock()
		s := c.screen(d.ID)
		arm := s.viewers == 0 && !s.pending && !s.offRun.Equal(d.Run.CreatedAt)
		c.mu.Unlock()
		if arm {
			c.armScreen(d.ID)
		}
	}
	return nil
}

// SetScreenOff sets whether the server turns the device's screen off when
// nobody watches it.
func (c *Client) SetScreenOff(ctx context.Context, id string, on bool) (Device, error) {
	if _, err := c.get(ctx, id); err != nil {
		return Device{}, err
	}
	if err := c.opts.Screens.SetScreenOff(ctx, id, on); err != nil {
		return Device{}, err
	}
	c.mu.Lock()
	s := c.screen(id)
	arm := on && s.viewers == 0
	if !on {
		s.gen++
		s.pending = false
	}
	c.mu.Unlock()
	if arm {
		c.armScreen(id)
	}
	return c.Get(ctx, id)
}

func agentScreenOff(ctx context.Context, agentURL string) error {
	return contract.NewAgentClient(agentURL, nil).DeviceAction(ctx, contract.DeviceScreenOff)
}
