package main

import (
	"context"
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

	"github.com/holtdroid/molo/internal/agentd"
)

var version = "dev"

func main() {
	root := &cobra.Command{
		Use:           "molo-agentd",
		Short:         "Runs the vendors' agent CLIs for the Molo server",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          func(cmd *cobra.Command, _ []string) error { return serve(cmd.Context()) },
	}
	root.AddCommand(
		&cobra.Command{Use: "serve", Short: "Serve the daemon API (default)", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return serve(cmd.Context()) }},
		&cobra.Command{Use: "health", Short: "Exit 0 when the local daemon answers /v1/health", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return health(cmd.Context()) }},
	)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := root.ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func listenAddr() string {
	if v := os.Getenv("MOLO_AGENTD_LISTEN"); v != "" {
		return v
	}
	return agentd.DefaultListen
}

func secret() (string, error) {
	s := os.Getenv("MOLO_AGENTD_SECRET")
	if f := os.Getenv("MOLO_AGENTD_SECRET_FILE"); s == "" && f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("read MOLO_AGENTD_SECRET_FILE: %w", err)
		}
		s = string(b)
	}
	_ = os.Unsetenv("MOLO_AGENTD_SECRET")
	_ = os.Unsetenv("MOLO_AGENTD_SECRET_FILE")
	s = strings.TrimSpace(s)
	if len(s) < 32 {
		return "", errors.New("MOLO_AGENTD_SECRET or MOLO_AGENTD_SECRET_FILE must hold at least 32 characters")
	}
	return s, nil
}

func serve(ctx context.Context) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)
	sec, err := secret()
	if err != nil {
		return err
	}
	d, err := agentd.New(agentd.Config{
		Secret:  sec,
		Proxy:   os.Getenv("MOLO_AGENTD_PROXY"),
		Fake:    os.Getenv("MOLO_AGENTD_FAKE") == "1",
		Version: version,
		Logger:  log,
	})
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: listenAddr(), Handler: d.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("molo-agentd listening", "addr", srv.Addr, "version", version)
	select {
	case err := <-errc:
		d.Close()
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	d.Close()
	return nil
}

func health(ctx context.Context) error {
	sec, err := secret()
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(listenAddr())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	_, err = agentd.NewClient("http://"+net.JoinHostPort("127.0.0.1", port), sec, nil).Health(ctx)
	return err
}
