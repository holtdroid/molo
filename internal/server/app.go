package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/identity"
	"github.com/holtdroid/molo/internal/integrations"
	"github.com/holtdroid/molo/internal/owner"
)

// App is the server with everything it is built from.
type App struct {
	*Server
	DB    *db.DB
	Owner *owner.Service
}

type AppOptions struct {
	Version string
	Logger  *slog.Logger
	Now     func() time.Time
	Devices devices.Provider
	UI      fs.FS
}

func SessionKey(ctx context.Context, cfg config.Config, logger *slog.Logger) ([]byte, error) {
	if cfg.SessionKey == "" {
		if cfg.Database.Type == config.DatabaseSQLite {
			return nil, errors.New("sessionKey is required with database.type sqlite")
		}
		logger.Warn("no sessionKey: using a random one, sign-ins end when the server restarts")
		key := make([]byte, 32)
		_, err := rand.Read(key)
		return key, err
	}
	v, err := config.Resolve(ctx, cfg.Registry(), cfg.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("sessionKey: %w", err)
	}
	if len(v) < 32 {
		return nil, errors.New("sessionKey: needs at least 32 bytes")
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
	if opts.Devices == nil {
		opts.Devices = devices.NewFake(opts.Now)
	}
	srv := New(Options{
		Version: opts.Version, Database: cfg.Database.Type, Owner: own, Identity: ident,
		Integrations: integrations.New(d, cfg.IntegrationsOff()), Devices: opts.Devices, UI: opts.UI, Logger: opts.Logger, Now: opts.Now,
	})
	return &App{Server: srv, DB: d, Owner: own}, nil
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

func (a *App) Close() error { return a.DB.Close() }
