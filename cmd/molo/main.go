package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/server"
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

	root.AddCommand(serverCmd(&c), devCmd(&c), providerCmd(), doctorCmd(), identityCmd(&c), ownerCmd(&c), openapiCmd())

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
		Short: "Run the Molo server: the UI API and, later, the web panel",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			slog.Warn("devices are simulated in memory until molo provider exists")
			return serve(cmd.Context(), cfg)
		},
	}
}

func devCmd(c *common) *cobra.Command {
	var listen string
	cmd := &cobra.Command{
		Use:   "dev",
		Short: "Run the server for local development: in-memory database and simulated devices",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(c.configPath)
			if err != nil {
				return err
			}
			cfg.Database = config.Database{Type: config.DatabaseMemory}
			if listen != "" {
				cfg.Listen = listen
			}
			return serve(cmd.Context(), cfg)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "address to listen on (default from config, :8080)")
	return cmd
}

func serve(ctx context.Context, cfg config.Config) error {
	app, err := server.OpenApp(ctx, cfg, server.AppOptions{Version: version})
	if err != nil {
		return err
	}
	defer app.Close()
	if err := app.AnnounceSetup(ctx); err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	go app.Run(ctx)
	slog.Info("molo server listening", "addr", cfg.Listen, "publicUrl", cfg.PublicURL, "database", cfg.Database.Type)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func providerCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "provider",
		Short: "Run devices on Docker (not implemented yet: needs holtdroid's public provider/docker)",
		RunE: func(*cobra.Command, []string) error {
			return errors.New("molo provider is not implemented yet")
		},
	}
}

func doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the host for running devices (not implemented yet: needs holtdroid's doctor)",
		RunE: func(*cobra.Command, []string) error {
			return errors.New("molo doctor is not implemented yet")
		},
	}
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
