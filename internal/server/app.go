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
	"github.com/holtdroid/molo/internal/agent"
	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/counters"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/home"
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
	Agent  *agent.Service
	// AgentProxy is the built-in agent's egress proxy and its way to /mcp.
	AgentProxy http.Handler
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
	// AgentDaemon makes the client of molo-agentd; nil dials agent.url.
	AgentDaemon func(secret string) agent.Daemon
	// AgentContainer replaces the provider's agent route; nil uses it unless
	// agent.secret is set.
	AgentContainer agent.Container
	// AgentHTTP reaches the provider's agent route and molo-agentd.
	AgentHTTP *http.Client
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
		Prepare:     prepareDevice(cfg, opts.Logger),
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
	board.AppIcons = &apps.Icons{Devices: dev, DB: d, TempDir: cfg.UploadDir(), Now: opts.Now, Logger: opts.Logger, Rendered: home.DeviceIcon}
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
	builtin, err := openAgent(ctx, cfg, opts, d, toks, vs, notes)
	if err != nil {
		return nil, err
	}
	runner, err := runs.New(ctx, runs.Options{
		DB: d, Studio: st, Device: agents, Activity: act, Leases: leases, Vars: vs, Widgets: board, Notify: notes, Traffic: appTraffic, AI: models, Agent: builtin, Command: host, Now: opts.Now, Logger: opts.Logger,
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
		Tokens: toks, Variables: vs, Activity: act, Leases: leases, MCP: agents.Handler(), Proxies: proxies, Uploads: uploads, MaxSnapshotImport: cfg.MaxSnapshotImport(), Tasks: taskStore, Runs: runner, Widgets: board, Home: &home.Store{DB: d, Now: opts.Now},
		Scheduler: sched, Notifications: notes, Traffic: appTraffic, Approvals: asks, AppBlocks: blocks, OAuth: auths, AI: models, Push: pusher, Agent: builtin,
		UI: opts.UI, Logger: opts.Logger, Now: opts.Now,
	})
	if err := count.Online(ctx); err != nil {
		return nil, err
	}
	return &App{Server: srv, DB: d, Owner: own, Runs: runner, Studio: st, Push: pusher, Agent: builtin, AgentProxy: &agent.EgressProxy{S: builtin, MCP: agents.Handler()}}, nil
}

func openAgent(ctx context.Context, cfg config.Config, opts AppOptions, d *db.DB, toks *tokens.Store, vs *vars.Store, notes *notify.Store) (*agent.Service, error) {
	secret := ""
	if cfg.Agent.Secret != "" {
		v, err := config.Resolve(ctx, cfg.Registry(), cfg.Agent.Secret)
		if err != nil {
			return nil, fmt.Errorf("agent.secret: %w", err)
		}
		if len(v) < 32 {
			return nil, errors.New("agent.secret: needs at least 32 characters")
		}
		secret = v
	}
	daemon := opts.AgentDaemon
	if daemon == nil {
		hc := opts.AgentHTTP
		daemon = func(secret string) agent.Daemon { return agentd.NewClient(cfg.Agent.URL, secret, hc) }
	}
	container := opts.AgentContainer
	if container == nil && secret == "" && cfg.Provider.URL != "" {
		container = agent.ProviderContainer{URL: cfg.Provider.URL, HTTP: opts.AgentHTTP}
	}
	s := agent.New(agent.Options{
		DB: d, Tokens: toks, Notify: notes, Vars: vs, Mask: vs.Mask, Now: opts.Now, Logger: opts.Logger, Daemon: daemon,
		Container: container, Secret: secret, MCPURL: cfg.Agent.MCPURL, Fake: cfg.Agent.Fake, Proxy: cfg.Agent.ProxyListen != "",
	})
	return s, s.Load(ctx)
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
	if a.Agent != nil {
		wg.Go(func() { a.Agent.Run(ctx) })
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
	a.Agent.Close()
	a.Runs.Close()
	a.Push.Wait()
	return a.DB.Close()
}

// prepareDevice installs Molo Home and makes it the HOME app on each run,
// unless devices.moloHome is off.
func prepareDevice(cfg config.Config, log *slog.Logger) func(ctx context.Context, id, agentURL string) error {
	if !cfg.Devices.MoloHome {
		return nil
	}
	return func(ctx context.Context, id, agentURL string) error {
		changed, err := home.Ensure(ctx, contract.NewAgentClient(agentURL, nil), home.Install, agentURL)
		if changed {
			log.Info("molo home set up", "device", id)
		}
		return err
	}
}
