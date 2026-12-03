package devices

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/db"
)

const MaxIdleTimeout = 24 * time.Hour

// IdleStore keeps the idle timeouts the owner set per device.
type IdleStore interface {
	IdleTimeouts(ctx context.Context) (map[string]time.Duration, error)
	SetIdleTimeout(ctx context.Context, id string, timeout time.Duration) error
	DeleteIdleTimeout(ctx context.Context, id string) error
}

// DBIdle keeps it in the server's database: with database.type memory a
// restart brings every device back to the server's default.
type DBIdle struct{ DB *db.DB }

func (s DBIdle) IdleTimeouts(ctx context.Context) (map[string]time.Duration, error) {
	rows, err := s.DB.ListDeviceIdle(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]time.Duration, len(rows))
	for _, r := range rows {
		out[r.DeviceID] = time.Duration(r.TimeoutSeconds) * time.Second
	}
	return out, nil
}

func (s DBIdle) SetIdleTimeout(ctx context.Context, id string, timeout time.Duration) error {
	return s.DB.PutDeviceIdle(ctx, db.PutDeviceIdleParams{DeviceID: id, TimeoutSeconds: int64(timeout / time.Second)})
}

func (s DBIdle) DeleteIdleTimeout(ctx context.Context, id string) error {
	return s.DB.DeleteDeviceIdle(ctx, id)
}

type memoryIdle struct {
	mu  sync.Mutex
	ids map[string]time.Duration
}

func (m *memoryIdle) IdleTimeouts(context.Context) (map[string]time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.ids), nil
}

func (m *memoryIdle) SetIdleTimeout(_ context.Context, id string, timeout time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ids[id] = timeout
	return nil
}

func (m *memoryIdle) DeleteIdleTimeout(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.ids, id)
	return nil
}

type use struct {
	last  time.Time
	holds int
}

// Idle reports whether an on-demand device last used at last, with holds
// connections open, has been idle for timeout; a zero timeout never is.
func Idle(last time.Time, holds int, timeout time.Duration, now time.Time) bool {
	return timeout > 0 && holds == 0 && now.Sub(last) >= timeout
}

// Touch marks the device used now.
func (c *Client) Touch(id string) {
	now := c.opts.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.usage(id, now).last = now
}

// Hold marks the device in use until release is called, for a connection
// that stays open such as the screen's WebSocket.
func (c *Client) Hold(id string) (release func()) {
	now := c.opts.Now()
	c.mu.Lock()
	u := c.usage(id, now)
	u.holds++
	u.last = now
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			now := c.opts.Now()
			c.mu.Lock()
			defer c.mu.Unlock()
			if u := c.uses[id]; u != nil {
				u.holds = max(u.holds-1, 0)
				u.last = now
			}
		})
	}
}

// usage is the device's use; one the server hasn't seen since it started
// counts as used now. c.mu is held.
func (c *Client) usage(id string, now time.Time) *use {
	u := c.uses[id]
	if u == nil {
		u = &use{last: now}
		c.uses[id] = u
	}
	return u
}

func (c *Client) idleFor(d contract.Device, timeouts map[string]time.Duration, now time.Time) (time.Duration, bool) {
	timeout := c.idleTimeout(d.ID, timeouts)
	c.mu.Lock()
	u := *c.usage(d.ID, now)
	c.mu.Unlock()
	if d.Run != nil && d.Run.CreatedAt.After(u.last) {
		u.last = d.Run.CreatedAt
	}
	return now.Sub(u.last), Idle(u.last, u.holds, timeout, now)
}

func (c *Client) idleTimeout(id string, timeouts map[string]time.Duration) time.Duration {
	if t, ok := timeouts[id]; ok {
		return t
	}
	return c.opts.IdleTimeout
}

// SetIdleTimeout sets how long the on-demand device may sit unused before
// the server puts it to sleep; zero keeps it running.
func (c *Client) SetIdleTimeout(ctx context.Context, id string, timeout time.Duration) (Device, error) {
	if timeout < 0 || (timeout > 0 && timeout < time.Minute) || timeout > MaxIdleTimeout {
		return Device{}, fmt.Errorf("%w: an idle timeout is 0 (never) or 1 minute to %s", ErrInvalid, MaxIdleTimeout)
	}
	d, err := c.get(ctx, id)
	if err != nil {
		return Device{}, err
	}
	if view(d).Mode != ModeOnDemand {
		return Device{}, fmt.Errorf("%w: only on-demand devices sleep when idle", ErrInvalid)
	}
	if err := c.opts.Idle.SetIdleTimeout(ctx, id, timeout); err != nil {
		return Device{}, err
	}
	c.Touch(id)
	return c.Get(ctx, id)
}

// SleepIdle stops the running on-demand devices nobody used for their idle
// timeout, without the owner's sleep intent, so they wake on the next open
// or MCP call. It returns the devices it stopped as they were before and
// hands each to OnIdleSleep.
func (c *Client) SleepIdle(ctx context.Context) ([]Device, error) {
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return nil, providerError(err)
	}
	timeouts, err := c.opts.Idle.IdleTimeouts(ctx)
	if err != nil {
		return nil, err
	}
	var out []Device
	for _, d := range list {
		if d.Owner != Owner || view(d).Mode != ModeOnDemand || d.State != contract.DeviceRunning {
			continue
		}
		c.observe(d)
		if _, idle := c.idleFor(d, timeouts, c.opts.Now()); !idle {
			continue
		}
		m := c.lock(d.ID)
		if !m.TryLock() {
			continue
		}
		before, ok := c.sleepIdle(ctx, d.ID, timeouts)
		m.Unlock()
		if ok {
			out = append(out, before)
			if c.opts.OnIdleSleep != nil {
				c.opts.OnIdleSleep(ctx, before)
			}
		}
	}
	return out, nil
}

func (c *Client) sleepIdle(ctx context.Context, id string, timeouts map[string]time.Duration) (Device, bool) {
	d, err := c.get(ctx, id)
	if err != nil || d.State != contract.DeviceRunning {
		return Device{}, false
	}
	idle, ok := c.idleFor(d, timeouts, c.opts.Now())
	if !ok {
		return Device{}, false
	}
	before := c.view(d, intent{idle: c.idleTimeout(id, timeouts)})
	if _, err := c.p.StopDevice(ctx, id); err != nil {
		c.opts.Logger.Warn("idle on-demand device did not stop", "device", id, "err", providerError(err))
		return Device{}, false
	}
	c.mu.Lock()
	delete(c.agents, id)
	delete(c.uses, id)
	c.mu.Unlock()
	c.opts.Logger.Info("on-demand device went to sleep: nobody used it", "device", id, "idle", idle.Round(time.Second).String())
	return before, true
}
