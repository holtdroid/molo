package server

import (
	"sync"
	"time"
)

type uptime struct {
	mu    sync.Mutex
	since time.Time
	runs  map[string]counted
}

type counted struct{ started, until time.Time }

func newUptime(since time.Time) *uptime {
	return &uptime{since: since, runs: map[string]counted{}}
}

// take returns the whole minutes of the device's current run not counted yet
// and marks them counted.
func (u *uptime) take(id string, started *time.Time, now time.Time) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	if started == nil {
		delete(u.runs, id)
		return 0
	}
	c, ok := u.runs[id]
	if !ok || !c.started.Equal(*started) {
		c = counted{started: *started, until: *started}
		if u.since.After(c.until) {
			c.until = u.since
		}
	}
	n := max(now.Sub(c.until)/time.Minute, 0)
	c.until = c.until.Add(n * time.Minute)
	u.runs[id] = c
	return int64(n)
}

func (u *uptime) keep(ids map[string]bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for id := range u.runs {
		if !ids[id] {
			delete(u.runs, id)
		}
	}
}
