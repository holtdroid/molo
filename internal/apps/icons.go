package apps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/apk"
	"github.com/holtdroid/holtdroid/contract"
	"golang.org/x/sync/singleflight"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
)

const (
	IconPullLimit = 256 << 20
	iconFresh     = 7 * 24 * time.Hour
	iconMissTTL   = 10 * time.Minute
	iconTimeout   = 60 * time.Second
	iconPulls     = 2
)

var ErrNoIcon = errors.New("apps: no icon")

// IconDevices is what icon lookups need of internal/devices.
type IconDevices interface {
	List(ctx context.Context) ([]devices.Device, error)
	AgentURL(ctx context.Context, id string) (string, error)
}

// Icons finds an app's launcher icon on a running device (Rendered first,
// then pm path, the build over ADB sync and holtdroid's apk parser) and
// caches the PNG in sqlite; sleeping devices are never woken for it.
type Icons struct {
	Devices IconDevices
	DB      *db.DB
	HTTP    *http.Client
	TempDir string
	Now     func() time.Time
	Logger  *slog.Logger
	Limit   int64
	// Rendered asks the device itself for the icon and label; nil or an
	// error falls back to the build.
	Rendered func(ctx context.Context, r Runner, pkg string) ([]byte, string, error)

	group  singleflight.Group
	mu     sync.Mutex
	misses map[string]time.Time
	pulls  chan struct{}
}

func (i *Icons) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

// AppIcon is the cached PNG, fetched again once it is a week old; a stale
// icon is kept when the app can't be reached.
func (i *Icons) AppIcon(ctx context.Context, pkg string) ([]byte, error) {
	if err := Valid(pkg); err != nil {
		return nil, err
	}
	row, err := i.DB.GetAppIcon(ctx, pkg)
	cached := err == nil
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if cached && row.Label != "" && i.now().Sub(row.FetchedAt) < iconFresh {
		return row.Png, nil
	}
	i.mu.Lock()
	missed, ok := i.misses[pkg]
	i.mu.Unlock()
	if ok && i.now().Sub(missed) < iconMissTTL {
		if cached {
			return row.Png, nil
		}
		return nil, fmt.Errorf("%w for %s", ErrNoIcon, pkg)
	}
	v, err, _ := i.group.Do(pkg, func() (any, error) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), iconTimeout)
		defer cancel()
		i.mu.Lock()
		if i.pulls == nil {
			i.pulls = make(chan struct{}, iconPulls)
		}
		pulls := i.pulls
		i.mu.Unlock()
		select {
		case pulls <- struct{}{}:
			defer func() { <-pulls }()
		case <-fctx.Done():
			return nil, fmt.Errorf("%w for %s: %w", ErrNoIcon, pkg, fctx.Err())
		}
		png, label, err := i.fetch(fctx, pkg)
		if err != nil {
			i.mu.Lock()
			if i.misses == nil {
				i.misses = map[string]time.Time{}
			}
			i.misses[pkg] = i.now()
			i.mu.Unlock()
			return nil, err
		}
		if err := i.DB.PutAppIcon(context.WithoutCancel(ctx), db.PutAppIconParams{Package: pkg, Png: png, Label: label, FetchedAt: i.now().UTC()}); err != nil {
			return nil, err
		}
		return png, nil
	})
	if err != nil {
		if cached {
			return row.Png, nil
		}
		return nil, err
	}
	return v.([]byte), nil
}

// Labels are the app names read from the builds whose icons are cached.
func (i *Icons) Labels(ctx context.Context) (map[string]string, error) {
	rows, err := i.DB.ListAppLabels(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Package] = r.Label
	}
	return out, nil
}

func (i *Icons) fetch(ctx context.Context, pkg string) ([]byte, string, error) {
	list, err := i.Devices.List(ctx)
	if err != nil {
		return nil, "", err
	}
	var last error
	for _, d := range list {
		if d.State != devices.StateRunning || d.Asleep {
			continue
		}
		png, label, err := i.fromDevice(ctx, d.ID, pkg)
		if err == nil {
			return png, label, nil
		}
		last = err
	}
	if last == nil {
		last = errors.New("no running device")
	}
	if i.Logger != nil {
		i.Logger.Debug("app icon", "package", pkg, "err", last)
	}
	return nil, "", fmt.Errorf("%w for %s: %w", ErrNoIcon, pkg, last)
}

func (i *Icons) fromDevice(ctx context.Context, id, pkg string) ([]byte, string, error) {
	agentURL, err := i.Devices.AgentURL(ctx, id)
	if err != nil {
		return nil, "", err
	}
	agent := contract.NewAgentClient(agentURL, i.HTTP)
	if i.Rendered != nil {
		if png, label, err := i.Rendered(ctx, agent, pkg); err == nil {
			return png, label, nil
		}
	}
	path, err := PathOf(ctx, agent, pkg)
	if err != nil {
		return nil, "", err
	}
	f, err := os.CreateTemp(i.TempDir, "molo-icon-*.apk")
	if err != nil {
		return nil, "", err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	limit := i.Limit
	if limit <= 0 {
		limit = IconPullLimit
	}
	if _, err := Pull(ctx, agentURL, i.HTTP, path, limit, f); err != nil {
		return nil, "", err
	}
	if err := f.Close(); err != nil {
		return nil, "", err
	}
	meta, icon, err := parseAPK(f.Name())
	if err != nil {
		return nil, "", err
	}
	if meta.Package != pkg || len(icon) == 0 {
		return nil, "", fmt.Errorf("%w in %s's build", ErrNoIcon, pkg)
	}
	return icon, meta.Label, nil
}

func parseAPK(path string) (meta apk.Metadata, icon []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("reading the build: %v", r)
		}
	}()
	return apk.Parse(path)
}
