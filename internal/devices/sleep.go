package devices

import (
	"context"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

// SleepStore keeps which devices the owner put to sleep.
type SleepStore interface {
	Sleeping(ctx context.Context) (map[string]bool, error)
	SetSleeping(ctx context.Context, id string, asleep bool) error
}

// DBSleep keeps it in the server's database: with database.type memory a
// restart forgets it and every always-on device is started again.
type DBSleep struct {
	DB  *db.DB
	Now func() time.Time
}

func (s DBSleep) Sleeping(ctx context.Context) (map[string]bool, error) {
	ids, err := s.DB.ListSleepingDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (s DBSleep) SetSleeping(ctx context.Context, id string, asleep bool) error {
	if !asleep {
		return s.DB.DeleteDeviceSleep(ctx, id)
	}
	return s.DB.PutDeviceSleep(ctx, db.PutDeviceSleepParams{DeviceID: id, Since: s.Now().UTC()})
}

type memorySleep struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (m *memorySleep) Sleeping(context.Context) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]bool, len(m.ids))
	for id := range m.ids {
		out[id] = true
	}
	return out, nil
}

func (m *memorySleep) SetSleeping(_ context.Context, id string, asleep bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if asleep {
		m.ids[id] = true
	} else {
		delete(m.ids, id)
	}
	return nil
}
