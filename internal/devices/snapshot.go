package devices

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	MaxSnapshotLabelLen = 64
	snapshotTimeout     = 2 * time.Hour
)

type Busy string

const (
	BusySnapshot Busy = "snapshot"
	BusyRestore  Busy = "restore"
	BusyExport   Busy = "export"
	BusyImport   Busy = "import"
)

type Snapshot struct {
	ID        string    `json:"id"`
	Label     string    `json:"label,omitempty"`
	Size      int64     `json:"size,omitempty" doc:"bytes; absent when the provider doesn't know"`
	CreatedAt time.Time `json:"createdAt"`
}

func snapshots(d contract.Device) []Snapshot {
	out := make([]Snapshot, 0, len(d.Snapshots))
	for _, s := range d.Snapshots {
		out = append(out, Snapshot{ID: s.ID, Label: s.Label, Size: s.Size, CreatedAt: s.CreatedAt})
	}
	return out
}

// Snapshots lists the device's snapshots, oldest first.
func (c *Client) Snapshots(ctx context.Context, id string) ([]Snapshot, error) {
	d, err := c.get(ctx, id)
	if err != nil {
		return nil, err
	}
	return snapshots(d), nil
}

// CreateSnapshot copies the data of the stopped device. A device that runs
// is put to sleep first only when sleep is set, as the owner asked;
// otherwise it is ErrBusy.
func (c *Client) CreateSnapshot(ctx context.Context, id, label string, sleep bool) (Snapshot, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > MaxSnapshotLabelLen {
		return Snapshot{}, fmt.Errorf("%w: a label has at most %d characters", ErrInvalid, MaxSnapshotLabelLen)
	}
	var s contract.Snapshot
	err := c.whileStopped(ctx, id, BusySnapshot, sleep, func(ctx context.Context) error {
		var err error
		s, err = c.p.CreateSnapshot(ctx, id, contract.CreateSnapshot{Label: label})
		return err
	})
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{ID: s.ID, Label: s.Label, Size: s.Size, CreatedAt: s.CreatedAt}, nil
}

// RestoreSnapshot replaces the stopped device's data with the snapshot's;
// sleep works as in CreateSnapshot. The device stays asleep afterwards.
func (c *Client) RestoreSnapshot(ctx context.Context, id, snapshot string, sleep bool) (Device, error) {
	var d contract.Device
	err := c.whileStopped(ctx, id, BusyRestore, sleep, func(ctx context.Context) error {
		var err error
		d, err = c.p.RestoreSnapshot(ctx, id, snapshot)
		return err
	})
	if err != nil {
		return Device{}, err
	}
	return c.viewNow(context.WithoutCancel(ctx), d)
}

func (c *Client) DeleteSnapshot(ctx context.Context, id, snapshot string) error {
	unlock, err := c.acquire(id)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := c.get(ctx, id); err != nil {
		return err
	}
	return providerError(c.p.DeleteSnapshot(ctx, id, snapshot))
}

// ExportSnapshot streams the snapshot's archive. The device counts as busy
// until the caller closes the stream, since the provider refuses other
// operations on it while the copy runs.
func (c *Client) ExportSnapshot(ctx context.Context, id, snapshot string) (io.ReadCloser, Snapshot, error) {
	s, err := c.FindSnapshot(ctx, id, snapshot)
	if err != nil {
		return nil, Snapshot{}, err
	}
	if err := c.markBusy(id, BusyExport); err != nil {
		return nil, Snapshot{}, err
	}
	rc, err := c.p.ExportSnapshot(ctx, id, snapshot)
	if err != nil {
		c.clearBusy(id)
		return nil, Snapshot{}, providerError(err)
	}
	return &busyStream{ReadCloser: rc, done: func() { c.clearBusy(id) }}, s, nil
}

// FindSnapshot is the device's snapshot by id.
func (c *Client) FindSnapshot(ctx context.Context, id, snapshot string) (Snapshot, error) {
	list, err := c.Snapshots(ctx, id)
	if err != nil {
		return Snapshot{}, err
	}
	for _, s := range list {
		if s.ID == snapshot {
			return s, nil
		}
	}
	return Snapshot{}, ErrNotFound
}

type busyStream struct {
	io.ReadCloser
	once sync.Once
	done func()
}

func (b *busyStream) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.done)
	return err
}

// ImportSnapshot creates a snapshot of the device from an exported archive,
// streamed to the provider as it arrives. An empty label keeps the
// archive's.
func (c *Client) ImportSnapshot(ctx context.Context, id, label string, archive io.Reader) (Snapshot, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > MaxSnapshotLabelLen {
		return Snapshot{}, fmt.Errorf("%w: a label has at most %d characters", ErrInvalid, MaxSnapshotLabelLen)
	}
	if _, err := c.get(ctx, id); err != nil {
		return Snapshot{}, err
	}
	if err := c.markBusy(id, BusyImport); err != nil {
		return Snapshot{}, err
	}
	defer c.clearBusy(id)
	s, err := c.p.ImportSnapshot(ctx, id, contract.ImportSnapshot{Label: label}, archive)
	if err != nil {
		return Snapshot{}, providerError(err)
	}
	return Snapshot{ID: s.ID, Label: s.Label, Size: s.Size, CreatedAt: s.CreatedAt}, nil
}

// whileStopped runs op on a stopped device with the device's lock held and
// the device marked busy, so neither reconcile nor idle sleep nor the owner's
// wake starts it meanwhile. The copy outlives the caller's request: the
// provider finishes it anyway, and the lock must cover it.
func (c *Client) whileStopped(ctx context.Context, id string, busy Busy, sleep bool, op func(context.Context) error) error {
	if err := c.markBusy(id, busy); err != nil {
		return err
	}
	defer c.clearBusy(id)
	m := c.lock(id)
	m.Lock()
	defer m.Unlock()
	d, err := c.get(ctx, id)
	if err != nil {
		return err
	}
	if d.State != contract.DeviceStopped {
		if !sleep {
			return fmt.Errorf("%w: the device is %s; put it to sleep first", ErrBusy, d.State)
		}
		if err := c.opts.Sleep.SetSleeping(ctx, id, true); err != nil {
			return err
		}
		c.forget(id)
		if _, err := c.p.StopDevice(ctx, id); err != nil {
			return providerError(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotTimeout)
	defer cancel()
	return providerError(op(ctx))
}

func (c *Client) markBusy(id string, b Busy) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur, ok := c.busy[id]; ok {
		return busyError(cur)
	}
	c.busy[id] = b
	return nil
}

func (c *Client) clearBusy(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.busy, id)
}

func (c *Client) busyNow(id string) Busy {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy[id]
}

func busyError(b Busy) error {
	switch b {
	case BusyRestore:
		return fmt.Errorf("%w: a snapshot is being restored", ErrBusy)
	case BusyExport:
		return fmt.Errorf("%w: a snapshot is being downloaded", ErrBusy)
	case BusyImport:
		return fmt.Errorf("%w: a snapshot is being uploaded", ErrBusy)
	}
	return fmt.Errorf("%w: a snapshot is being taken", ErrBusy)
}

// acquire takes the device's lock unless a snapshot or restore holds it.
func (c *Client) acquire(id string) (func(), error) {
	if b := c.busyNow(id); b != "" {
		return nil, busyError(b)
	}
	m := c.lock(id)
	m.Lock()
	if b := c.busyNow(id); b != "" {
		m.Unlock()
		return nil, busyError(b)
	}
	return m.Unlock, nil
}
