// Package hub is the Molo Hub client: one signed batch of daily counters a
// day (and early when the owner opens Achievements), the cached state and
// catalog, and the support info for the Support page.
package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/counters"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/moloid"
)

const (
	EarlyEvery   = 10 * time.Minute
	WindowStart  = 30 * time.Minute
	WindowLength = 6 * time.Hour
	MaxBackoff   = 6 * time.Hour
	supportTTL   = 10 * time.Minute
	timeout      = 15 * time.Second

	keyInstance    = "hub.instance"
	keySeq         = "hub.seq"
	keyLastBatch   = "hub.lastBatch"
	keyLastBatchAt = "hub.lastBatchAt"
	keySyncedAt    = "hub.syncedAt"
	keyState       = "hub.state"
	keyCatalog     = "hub.catalog"
	keySupport     = "hub.support"
)

var (
	ErrDisabled = errors.New("hub: achievements are off or the server has no Molo ID")
	ErrMerged   = errors.New("hub: this Molo ID was merged into another")
	ErrDeleted  = errors.New("hub: this Molo ID was deleted on Molo Hub")
)

type Options struct {
	URL      string
	HTTP     *http.Client
	DB       *db.DB
	Counters *counters.Store
	Identity func() *moloid.Identity
	// Enabled is false when MOLO_INTEGRATIONS=off or achievements are paused.
	Enabled  func(context.Context) (bool, error)
	Version  string
	OnUnlock func(context.Context, []hubapi.Unlock)
	Now      func() time.Time
	Logger   *slog.Logger
}

type Client struct {
	opts Options

	mu          sync.Mutex
	lastAttempt time.Time
	failures    int
	retryAt     time.Time
	skew        time.Duration
	supportAt   time.Time
	into        string
}

func New(opts Options) *Client {
	if opts.HTTP == nil {
		opts.HTTP = &http.Client{Timeout: timeout}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	opts.URL = strings.TrimRight(opts.URL, "/")
	return &Client{opts: opts}
}

func (c *Client) identity(ctx context.Context) (*moloid.Identity, error) {
	on, err := c.opts.Enabled(ctx)
	if err != nil {
		return nil, err
	}
	id := c.opts.Identity()
	if !on || id == nil {
		return nil, ErrDisabled
	}
	return id, nil
}

// Instance is this server's random id for Hub, created once with the
// database.
func (c *Client) Instance(ctx context.Context) (string, error) {
	v, err := c.opts.DB.GetSetting(ctx, keyInstance)
	if err == nil {
		return v, nil
	}
	if !db.IsNotFound(err) {
		return "", err
	}
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	v = "in_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	return v, c.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: keyInstance, Value: v})
}

// NextDaily is when the daily batch after lastSent is due: a moment in
// 00:30–06:30 UTC the next day, fixed per instance to spread the load.
func NextDaily(lastSent time.Time, instance string) time.Time {
	if lastSent.IsZero() {
		return time.Time{}
	}
	sum := sha256.Sum256([]byte(instance))
	offset := time.Duration(binary.BigEndian.Uint64(sum[:8]) % uint64(WindowLength))
	day := lastSent.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	return day.Add(WindowStart + offset)
}

// Backoff after n failed attempts in a row: 1, 2, 4… minutes up to 6 hours.
func Backoff(n int) time.Duration {
	if n < 1 {
		return 0
	}
	d := time.Minute << min(n-1, 20)
	return min(d, MaxBackoff)
}

func (c *Client) time(ctx context.Context, key string) (time.Time, error) {
	v, err := c.opts.DB.GetSetting(ctx, key)
	if db.IsNotFound(err) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, v)
}

func (c *Client) put(ctx context.Context, key, value string) error {
	return c.opts.DB.PutSetting(ctx, db.PutSettingParams{Key: key, Value: value})
}

// Due reports whether the daily batch should go now.
func (c *Client) Due(ctx context.Context) (bool, error) {
	last, err := c.time(ctx, keySyncedAt)
	if err != nil {
		return false, err
	}
	inst, err := c.Instance(ctx)
	if err != nil {
		return false, err
	}
	now := c.opts.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	return !now.Before(NextDaily(last, inst)) && !now.Before(c.retryAt), nil
}

// Run sends the daily batch until ctx ends.
func (c *Client) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if due, err := c.Due(ctx); err == nil && due {
			if err := c.Sync(ctx, false); err != nil && !errors.Is(err, ErrDisabled) {
				c.opts.Logger.Warn("molo hub sync failed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Sync sends what is pending and refreshes the cached state. An early sync
// (the owner opened Achievements) happens at most every 10 minutes and
// waits out a backoff.
func (c *Client) Sync(ctx context.Context, early bool) error {
	id, err := c.identity(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.opts.Now()
	if early && (now.Sub(c.lastAttempt) < EarlyEvery || now.Before(c.retryAt)) {
		return nil
	}
	c.lastAttempt = now
	if err := c.sync(ctx, id); err != nil {
		c.failures++
		if c.retryAt.Before(now.Add(Backoff(c.failures))) {
			c.retryAt = now.Add(Backoff(c.failures))
		}
		return err
	}
	c.failures, c.retryAt = 0, time.Time{}
	return nil
}

func (c *Client) sync(ctx context.Context, id *moloid.Identity) error {
	pending, err := c.opts.Counters.Pending(ctx)
	if err != nil {
		return err
	}
	if worthSending(pending.Days, c.opts.Now().UTC().Format(time.DateOnly)) {
		if err := c.send(ctx, id, pending); err != nil {
			return err
		}
	}
	if err := c.refresh(ctx, id); err != nil {
		return err
	}
	return c.put(ctx, keySyncedAt, c.opts.Now().UTC().Format(time.RFC3339Nano))
}

// worthSending skips a batch that would only repeat today's gauges and
// online mark.
func worthSending(days []hubapi.Day, today string) bool {
	for _, d := range days {
		if len(d.Counters) > 0 || d.Date < today {
			return true
		}
	}
	return false
}

func (c *Client) send(ctx context.Context, id *moloid.Identity, pending counters.Pending) error {
	inst, err := c.Instance(ctx)
	if err != nil {
		return err
	}
	seq := int64(0)
	if v, err := c.opts.DB.GetSetting(ctx, keySeq); err == nil {
		seq, _ = strconv.ParseInt(v, 10, 64)
	} else if !db.IsNotFound(err) {
		return err
	}
	seq++
	if err := c.put(ctx, keySeq, strconv.FormatInt(seq, 10)); err != nil {
		return err
	}
	catalog, _ := c.catalog(ctx)
	batch := hubapi.Batch{
		V: hubapi.Version, Instance: inst, Seq: seq,
		Server: hubapi.ServerInfo{Version: c.opts.Version, Catalog: catalog.Version},
		Days:   pending.Days,
	}
	if err := batch.Validate(); err != nil {
		return err
	}
	body, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	if len(body) > hubapi.MaxBodyLen {
		return fmt.Errorf("hub: batch is %d bytes", len(body))
	}
	var res hubapi.BatchResponse
	if err := c.do(ctx, http.MethodPost, hubapi.PathBatches, id, body, &res); err != nil {
		return err
	}
	if err := c.opts.Counters.Sent(ctx, pending); err != nil {
		return err
	}
	if err := c.put(ctx, keyLastBatch, string(body)); err != nil {
		return err
	}
	if err := c.put(ctx, keyLastBatchAt, c.opts.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if len(res.Unlocked) > 0 && c.opts.OnUnlock != nil {
		c.opts.OnUnlock(ctx, res.Unlocked)
	}
	if res.Catalog > catalog.Version {
		return c.fetchCatalog(ctx)
	}
	return nil
}

func (c *Client) refresh(ctx context.Context, id *moloid.Identity) error {
	var st hubapi.State
	if err := c.do(ctx, http.MethodGet, hubapi.PathState(id.ID()), id, nil, &st); err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := c.put(ctx, keyState, string(raw)); err != nil {
		return err
	}
	if cat, _ := c.catalog(ctx); cat.Version == 0 || st.Catalog > cat.Version {
		return c.fetchCatalog(ctx)
	}
	return nil
}

func (c *Client) fetchCatalog(ctx context.Context) error {
	var cat hubapi.Catalog
	if err := c.do(ctx, http.MethodGet, hubapi.PathCatalog, nil, nil, &cat); err != nil {
		return err
	}
	raw, err := json.Marshal(cat)
	if err != nil {
		return err
	}
	return c.put(ctx, keyCatalog, string(raw))
}

func (c *Client) do(ctx context.Context, method, path string, id *moloid.Identity, body []byte, out any) error {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.opts.URL+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if id != nil {
			hubapi.Sign(req, id, body, c.opts.Now().Add(c.skew))
		}
		resp, err := c.opts.HTTP.Do(req)
		if err != nil {
			return fmt.Errorf("hub: %w", err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("hub: %w", err)
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnprocessableEntity {
			return json.Unmarshal(raw, out)
		}
		var e hubapi.ErrorResponse
		_ = json.Unmarshal(raw, &e)
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			skew := e.ServerTime.Sub(c.opts.Now())
			if attempt == 0 && !e.ServerTime.IsZero() && (skew > hubapi.Window || skew < -hubapi.Window) {
				c.skew = skew
				c.opts.Logger.Warn("server clock is off; signing with Molo Hub's time", "offset", skew.Round(time.Second).String())
				continue
			}
		case http.StatusConflict:
			c.into = e.Into
			return fmt.Errorf("%w: %s", ErrMerged, e.Into)
		case http.StatusGone:
			return ErrDeleted
		case http.StatusTooManyRequests:
			if e.RetryAfter != nil {
				c.retryAt = c.opts.Now().Add(time.Duration(*e.RetryAfter) * time.Second)
			}
		}
		return fmt.Errorf("hub: %s %s: %s", method, path, resp.Status)
	}
}

func (c *Client) catalog(ctx context.Context) (hubapi.Catalog, error) {
	var cat hubapi.Catalog
	return cat, c.load(ctx, keyCatalog, &cat)
}

func (c *Client) load(ctx context.Context, key string, v any) error {
	raw, err := c.opts.DB.GetSetting(ctx, key)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), v)
}

// Cache is the last state and catalog Hub returned.
type Cache struct {
	State    *hubapi.State
	Catalog  hubapi.Catalog
	SyncedAt time.Time
	// MergedInto is set when Hub said this ID was merged into another.
	MergedInto string
}

func (c *Client) Cached(ctx context.Context) (Cache, error) {
	var out Cache
	var st hubapi.State
	switch err := c.load(ctx, keyState, &st); {
	case err == nil:
		out.State = &st
	case !db.IsNotFound(err):
		return out, err
	}
	if err := c.load(ctx, keyCatalog, &out.Catalog); err != nil && !db.IsNotFound(err) {
		return out, err
	}
	at, err := c.time(ctx, keySyncedAt)
	if err != nil {
		return out, err
	}
	out.SyncedAt = at
	c.mu.Lock()
	out.MergedInto = c.into
	c.mu.Unlock()
	return out, nil
}

// LastBatch is the last batch sent, byte for byte, for "Show what was sent".
func (c *Client) LastBatch(ctx context.Context) (json.RawMessage, time.Time, error) {
	raw, err := c.opts.DB.GetSetting(ctx, keyLastBatch)
	if db.IsNotFound(err) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	at, err := c.time(ctx, keyLastBatchAt)
	return json.RawMessage(raw), at, err
}

// Support returns prices and links for the Support page, cached for ten
// minutes; the stale copy is used while Hub is unreachable.
func (c *Client) Support(ctx context.Context) (hubapi.SupportInfo, error) {
	if _, err := c.identity(ctx); err != nil {
		return hubapi.SupportInfo{}, err
	}
	var cached hubapi.SupportInfo
	loadErr := c.load(ctx, keySupport, &cached)
	if loadErr != nil && !db.IsNotFound(loadErr) {
		return cached, loadErr
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if loadErr == nil && c.opts.Now().Sub(c.supportAt) < supportTTL {
		return cached, nil
	}
	var info hubapi.SupportInfo
	if err := c.do(ctx, http.MethodGet, hubapi.PathSupport, nil, nil, &info); err != nil {
		if loadErr == nil {
			return cached, nil
		}
		return info, err
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return info, err
	}
	c.supportAt = c.opts.Now()
	return info, c.put(ctx, keySupport, string(raw))
}
