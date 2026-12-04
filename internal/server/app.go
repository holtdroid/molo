package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os/exec"
	"sync"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/counters"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/hub"
	"github.com/holtdroid/molo/internal/identity"
	"github.com/holtdroid/molo/internal/integrations"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/oauth"
	"github.com/holtdroid/molo/internal/owner"
	"github.com/holtdroid/molo/internal/push"
	"github.com/holtdroid/molo/internal/reminders"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/scripthost"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/tasks"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/traffic"
	"github.com/holtdroid/molo/internal/vars"
	"github.com/holtdroid/molo/internal/widgets"
)

// App is the server with everything it is built from.
type App struct {
	*Server
	DB     *db.DB
	Owner  *owner.Service
	Runs   *runs.Runner
	Studio *studio.Studio
	Push   *push.Service
}

type AppOptions struct {
	Version string
	Logger  *slog.Logger
	Now     func() time.Time
	UI      fs.FS
	HubHTTP *http.Client
	AIHTTP  *http.Client
	// PushHTTP reaches the browsers' push services; nil is a default client.
	PushHTTP *http.Client
	// ScriptHost starts `molo script-host`; nil is this binary.
	ScriptHost func(ctx context.Context) *exec.Cmd
}

const sessionKeyHint = "generate one with `openssl rand -hex 32 > session_key`"

func SessionKey(ctx context.Context, cfg config.Config, logger *slog.Logger) ([]byte, error) {
	if cfg.SessionKey == "" {
		if cfg.Database.Type == config.DatabaseSQLite {
			return nil, errors.New("sessionKey is required with database.type sqlite: " + sessionKeyHint)
		}
		logger.Warn("no sessionKey: using a random one, sign-ins end when the server restarts")
		key := make([]byte, 32)
		_, err := rand.Read(key)
		return key, err
	}
	v, err := config.Resolve(ctx, cfg.Registry(), cfg.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("sessionKey: %w (%s)", err, sessionKeyHint)
	}
	if len(v) < 32 {
		return nil, errors.New("sessionKey: needs at least 32 bytes (" + sessionKeyHint + ")")
	}
	return []byte(v), nil
}

func OpenDB(ctx context.Context, cfg config.Config) (*db.DB, error) {
	if cfg.Database.Type == config.DatabaseSQLite {
		return db.OpenFile(ctx, cfg.Database.Path)
	}
	return db.OpenMemory(ctx)
}

func OpenApp(ctx context.Context, cfg config.Config, opts AppOptions) (*App, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	key, err := SessionKey(ctx, cfg, opts.Logger)
	if err != nil {
		return nil, err
	}
	d, err := OpenDB(ctx, cfg)
	if err != nil {
		return nil, err
	}
	app, err := build(ctx, cfg, opts, d, key)
	if err != nil {
		_ = d.Close()
		return nil, err
	}
	return app, nil
}

func build(ctx context.Context, cfg config.Config, opts AppOptions, d *db.DB, key []byte) (*App, error) {
	proxies, err := cfg.TrustedProxyPrefixes()
	if err != nil {
		return nil, err
	}
	own, err := owner.New(d, owner.Options{PublicURL: cfg.PublicURL, SessionKey: key, SessionTTL: cfg.SessionTTL, Now: opts.Now})
	if err != nil {
		return nil, err
	}
	atRest, err := owner.DeriveKey(key, "molo-identity-at-rest")
	if err != nil {
		return nil, err
	}
	ident, err := identity.New(ctx, identity.Options{
		DB: d, AtRestKey: atRest, Env: cfg.Identity, Secrets: cfg.Registry(), IntegrationsOff: cfg.IntegrationsOff(), Logger: opts.Logger, Now: opts.Now,
	})
	if err != nil {
		return nil, err
	}
	var srv *Server
	dev := devices.New(contract.NewProviderClient(cfg.Provider.URL, nil), devices.Options{
		Android: cfg.Devices.Android, Screen: cfg.Devices.Screen, Logger: opts.Logger, Now: opts.Now,
		Sleep: devices.DBSleep{DB: d, Now: opts.Now}, IdleTimeout: cfg.Devices.IdleTimeout, Idle: devices.DBIdle{DB: d}, Screens: devices.DBScreen{DB: d},
		OnIdleSleep: func(ctx context.Context, before devices.Device) { srv.idleSlept(ctx, before) },
	})
	integ := integrations.New(d, cfg.IntegrationsOff())
	achievementsOn := func(ctx context.Context) (bool, error) {
		st, err := integ.State(ctx)
		return st.Enabled && st.Achievements, err
	}
	count := counters.New(d, opts.Now, func(ctx context.Context) bool {
		on, err := achievementsOn(ctx)
		return err == nil && on
	})
	rem := reminders.NewStore(d, opts.Now)
	if err := rem.Start(ctx, opts.Version); err != nil {
		return nil, err
	}
	h := hub.New(hub.Options{
		URL: cfg.Hub.URL, HTTP: opts.HubHTTP, DB: d, Counters: count, Identity: ident.Current, Enabled: achievementsOn,
		Version: opts.Version, Now: opts.Now, Logger: opts.Logger,
		OnUnlock: func(ctx context.Context, unlocked []hubapi.Unlock) { srv.unlocked(ctx, unlocked) },
	})
	toks := tokens.New(d, opts.Now, opts.Logger)
	vs, err := vars.New(ctx, d, key, opts.Now, opts.Logger)
	if err != nil {
		return nil, err
	}
	act := activity.New(activity.DefaultSize, opts.Now)
	act.SetMask(vs.Mask)
	leases := lease.New(lease.Options{DB: d, Now: opts.Now, Logger: opts.Logger, OnChange: leaseEvents(act)})
	if err := leases.Load(ctx); err != nil {
		return nil, err
	}
	blocks := appblock.New(d, opts.Now)
	appTraffic, err := traffic.New(ctx, traffic.Options{DB: d, Agents: dev, Now: opts.Now, Logger: opts.Logger, Hide: trafficHide(blocks)})
	if err != nil {
		return nil, err
	}
	auths := oauth.New(oauth.Options{DB: d, Tokens: toks, Origin: originOf(cfg.PublicURL), MCPPath: mcp.Path, Now: opts.Now, Logger: opts.Logger})
	agents := mcp.New(mcp.Options{
		Tokens: toks, ResourceMetadataURL: auths.MetadataURL(), Devices: dev, Activity: act, Leases: leases, Logger: opts.Logger, Version: opts.Version, Mask: vs.Mask, Vars: vs, Traffic: appTraffic,
		OnWake: func(ctx context.Context, before, after devices.Device) { srv.countWake(ctx, before, after) },
	})
	st, err := studio.Open(cfg.StudioDir(), opts.Now)
	if err != nil {
		return nil, err
	}
	if !st.Persistent() {
		opts.Logger.Warn("studio lives in memory until the server stops: scripts need database.type sqlite to persist")
	}
	host := opts.ScriptHost
	if host == nil {
		if host, err = scripthost.SelfCommand(); err != nil {
			return nil, err
		}
	}
	board := widgets.NewStore(st, d, opts.Now)
	board.AppIcons = &apps.Icons{Devices: dev, DB: d, TempDir: cfg.UploadDir(), Now: opts.Now, Logger: opts.Logger}
	pushKey, err := owner.DeriveKey(key, "molo-push-vapid")
	if err != nil {
		return nil, err
	}
	pusher, err := push.New(ctx, push.Options{DB: d, AtRestKey: pushKey, Subject: pushSubject(cfg.PublicURL), HTTP: opts.PushHTTP, Now: opts.Now, Logger: opts.Logger})
	if err != nil {
		return nil, err
	}
	notes := notify.New(notify.Options{DB: d, Now: opts.Now, Mask: vs.Mask, OnSend: func(n notify.AgentNotification) { pusher.Notify(notificationPush(n)) }})
	models := ai.New(ai.Options{DB: d, Secrets: vs, Mask: vs.Mask, HTTP: opts.AIHTTP, Now: opts.Now, Logger: opts.Logger})
	runner, err := runs.New(ctx, runs.Options{
		DB: d, Studio: st, Device: agents, Activity: act, Leases: leases, Vars: vs, Widgets: board, Notify: notes, Traffic: appTraffic, AI: models, Command: host, Now: opts.Now, Logger: opts.Logger,
		OnPrompt: func(p runs.Prompt) { pusher.Notify(promptPush(p)) },
	})
	if err != nil {
		return nil, err
	}
	agents.Attach(st, runner)
	sched := scheduler.New(scheduler.Options{DB: d, Studio: st, Runs: runner, Now: opts.Now, Logger: opts.Logger})
	agents.AttachScheduler(sched, notes)
	taskStore := tasks.New(d, opts.Now, vs.Mask)
	agents.AttachTasks(taskStore)
	agents.AttachWidgets(board)
	approvalEvents := mcp.ApprovalEvents(act)
	asks := approvals.New(opts.Now, func(a approvals.Approval) {
		approvalEvents(a)
		if m, ok := approvalPush(a); ok {
			pusher.Notify(m)
		}
	})
	agents.AttachSafety(asks, blocks)
	uploads, err := apps.NewUploads(cfg.UploadDir(), cfg.MaxUpload())
	if err != nil {
		return nil, fmt.Errorf("apps.uploadDir: %w", err)
	}
	srv = New(Options{
		Version: opts.Version, Database: cfg.Database.Type, Owner: own, Identity: ident,
		Integrations: integ, Devices: dev, Origin: originOf(cfg.PublicURL), Counters: count, Hub: h, Reminders: rem,
		Tokens: toks, Variables: vs, Activity: act, Leases: leases, MCP: agents.Handler(), Proxies: proxies, Uploads: uploads, MaxSnapshotImport: cfg.MaxSnapshotImport(), Tasks: taskStore, Runs: runner, Widgets: board,
		Scheduler: sched, Notifications: notes, Traffic: appTraffic, Approvals: asks, AppBlocks: blocks, OAuth: auths, AI: models, Push: pusher,
		UI: opts.UI, Logger: opts.Logger, Now: opts.Now,
	})
	if err := count.Online(ctx); err != nil {
		return nil, err
	}
	return &App{Server: srv, DB: d, Owner: own, Runs: runner, Studio: st, Push: pusher}, nil
}

func trafficHide(blocks *appblock.Store) func(context.Context, string, *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
	return func(ctx context.Context, device string, a *contract.AgentClient) (func(contract.DevToolsRequest) bool, error) {
		return blocks.Traffic(ctx, device, func(ctx context.Context) ([]string, error) { return apps.Packages(ctx, a) })
	}
}

func pushSubject(publicURL string) string {
	if u, err := url.Parse(publicURL); err == nil && u.Scheme == "https" && u.Host != "" {
		return "https://" + u.Host
	}
	return ""
}

func originOf(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Run sends the daily batch to Molo Hub, keeps the always-on devices running
// and keeps the day's online mark and device gauges until ctx ends; it
// returns once everything it started has stopped.
func (a *App) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { a.opts.Hub.Run(ctx) })
	wg.Go(func() { a.opts.Devices.Run(ctx, func(int) { a.RecordGauges(ctx) }) })
	if a.opts.Scheduler != nil {
		wg.Go(func() { a.opts.Scheduler.Run(ctx) })
	}
	if a.opts.Traffic != nil {
		wg.Go(func() { a.opts.Traffic.Run(ctx) })
	}
	a.RecordGauges(ctx)
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := a.opts.Counters.Online(ctx); err != nil {
				a.opts.Logger.Warn("counter online", "err", err)
			}
			a.RecordGauges(ctx)
			if err := a.opts.OAuth.Prune(ctx); err != nil {
				a.opts.Logger.Warn("oauth prune", "err", err)
			}
		}
	}
}

// AnnounceSetup logs a first-run link while the server has no owner.
func (a *App) AnnounceSetup(ctx context.Context) error {
	link, ok, err := a.Owner.SetupLink(ctx)
	if err != nil || !ok {
		return err
	}
	a.opts.Logger.Info("first-run setup link: open it to create the owner", "url", link, "expires", owner.SetupTTL.String())
	return nil
}

func (a *App) Close() error {
	a.Runs.Close()
	a.Push.Wait()
	return a.DB.Close()
}
