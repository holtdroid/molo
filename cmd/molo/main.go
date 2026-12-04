package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/holtdroid/holtdroid/hostinfo"
	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/doctor"
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/server"
	"github.com/holtdroid/molo/web"
)

var version = "dev"

type common struct {
	configPath string
	logLevel   string
	logFormat  string
}

func main() {
	var c common
	root := &cobra.Command{
		Use:           "molo",
		Short:         "Persistent remote Android devices on your own server",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return setupLogging(c.logLevel, c.logFormat)
		},
	}
	root.PersistentFlags().StringVarP(&c.configPath, "config", "c", "", "path to a YAML config file")
	root.PersistentFlags().StringVar(&c.logLevel, "log-level", envOr("MOLO_LOG_LEVEL", "info"), "debug, info, warn or error")
	root.PersistentFlags().StringVar(&c.logFormat, "log-format", envOr("MOLO_LOG_FORMAT", "json"), "json or text")

	root.AddCommand(serverCmd(&c), devCmd(&c), providerCmd(&c), doctorCmd(), healthCmd(), identityCmd(&c), ownerCmd(&c), varsCmd(&c), openapiCmd(), scriptHostCmd())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := root.ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func setupLogging(level, format string) error {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		return err
	}
	opts := &slog.HandlerOptions{Level: lvl}
	switch strings.ToLower(format) {
	case "json":
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, opts)))
	case "text":
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, opts)))
	default:
		return fmt.Errorf("unknown log format %q", format)
	}
	return nil
}

func serverCmd(c *common) *cobra.Command {
	return &cobra.Command{
		Use:   "server",
		Short: "Run the Molo server: the UI API and the web panel",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			if cfg.Provider.URL == "" {
				slog.Warn("no provider.url: devices are simulated by holtdroid's fake provider in process and gone after a restart")
				url, err := provider.StartFake(cmd.Context(), 4, 2*time.Second)
				if err != nil {
					return err
				}
				cfg.Provider.URL = url
			}
			return serve(cmd.Context(), cfg)
		},
	}
}

func devCmd(c *common) *cobra.Command {
	var (
		listen string
		slots  int
	)
	cmd := &cobra.Command{
		Use:   "dev",
		Short: "Run the server for local development: in-memory database and holtdroid's fake provider in process",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			cfg.Database = config.Database{Type: config.DatabaseMemory}
			if listen != "" {
				cfg.Listen = listen
			}
			url, err := provider.StartFake(cmd.Context(), slots, 2*time.Second)
			if err != nil {
				return err
			}
			cfg.Provider.URL = url
			slog.Info("fake provider started", "url", url, "slots", slots)
			return serve(cmd.Context(), cfg)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "address to listen on (default from config, :8080)")
	cmd.Flags().IntVar(&slots, "slots", 4, "number of fake device slots")
	return cmd
}

func serve(ctx context.Context, cfg config.Config) error {
	app, err := server.OpenApp(ctx, cfg, server.AppOptions{Version: version, UI: web.FS()})
	if err != nil {
		return err
	}
	defer app.Close()
	if err := app.AnnounceSetup(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		app.Run(ctx)
	}()
	defer func() {
		cancel()
		<-ran
	}()
	srvs := server.HTTPServers(cfg, app.Handler())
	if cfg.Agent.ProxyListen != "" {
		srvs = append(srvs, &http.Server{Addr: cfg.Agent.ProxyListen, Handler: app.AgentProxy, ReadHeaderTimeout: 10 * time.Second})
		slog.Info("agent egress proxy listening", "addr", cfg.Agent.ProxyListen)
	}
	if cfg.Autocert() {
		slog.Info("molo server listening", "http", cfg.Listen, "https", cfg.TLS.Listen, "domains", cfg.TLS.Autocert.Domains,
			"publicUrl", cfg.PublicURL, "database", cfg.Database.Type)
	} else {
		slog.Info("molo server listening", "addr", cfg.Listen, "publicUrl", cfg.PublicURL, "database", cfg.Database.Type,
			"trustedProxies", len(cfg.TrustedProxies))
	}
	return listenAndServe(ctx, srvs...)
}

func listenAndServe(ctx context.Context, srvs ...*http.Server) error {
	errc := make(chan error, len(srvs))
	for _, srv := range srvs {
		srv.BaseContext = func(net.Listener) context.Context { return ctx }
		go func() {
			if srv.TLSConfig != nil {
				errc <- srv.ListenAndServeTLS("", "")
			} else {
				errc <- srv.ListenAndServe()
			}
		}()
	}
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, srv := range srvs {
		if serr := srv.Shutdown(shutdown); serr != nil && !errors.Is(serr, http.ErrServerClosed) && err == nil {
			err = serr
		}
	}
	return err
}

func providerCmd(c *common) *cobra.Command {
	return &cobra.Command{
		Use:   "provider",
		Short: "Run devices on Docker: holtdroid's provider/docker, the only process with the Docker socket",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			dcfg, err := provider.DockerConfig(cfg.Provider.Listen, cfg.Provider.Docker, hostinfo.Read(os.DirFS("/")))
			if err != nil {
				return err
			}
			agent := cfg.Provider.Agent
			agent.Image = cmp.Or(agent.Image, provider.AgentImage(version))
			h, err := provider.Docker(cmd.Context(), dcfg, cfg.Registry(), agent)
			if err != nil {
				return err
			}
			slog.Info("molo provider listening", "addr", dcfg.Listen, "image", dcfg.Image, "slots", dcfg.Slots, "swap", dcfg.Resources.Limits["swap"])
			return listenAndServe(cmd.Context(), &http.Server{Addr: dcfg.Listen, Handler: h, ReadHeaderTimeout: 10 * time.Second})
		},
	}
}

func doctorCmd() *cobra.Command {
	var (
		asJSON bool
		slots  int
	)
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check that this host can run devices: virtualization, binder, loop, cgroups, memory, disk, Docker, ports, DNS",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rs := doctor.Run(cmd.Context(), doctor.System(), doctor.Options{Slots: slots})
			write := doctor.WriteText
			if asJSON {
				write = doctor.WriteJSON
			}
			if err := write(cmd.OutOrStdout(), rs); err != nil {
				return err
			}
			if doctor.Failed(rs) {
				return errors.New("the host can't run devices yet: fix the failed checks")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the results as JSON")
	cmd.Flags().IntVar(&slots, "slots", envInt("MOLO_SLOTS", 2), "devices you plan to run at once, for the memory and disk recommendations")
	return cmd
}

func envInt(key string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return n
	}
	return fallback
}

func openapiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "openapi",
		Short: "Print the UI API's OpenAPI document",
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := json.MarshalIndent(server.New(server.Options{Version: version}).OpenAPI(), "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
			return err
		},
	}
}
