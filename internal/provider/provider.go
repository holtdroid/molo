// Package provider runs holtdroid providers for Molo: provider/docker behind
// `molo provider`, and provider/fake in process for `molo dev`.
package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/holtdroid/holtdroid/contract"
	dockerprovider "github.com/holtdroid/holtdroid/provider/docker"
	"github.com/holtdroid/holtdroid/provider/fake"
	"github.com/holtdroid/holtdroid/secrets"

	"github.com/holtdroid/molo/internal/config"
)

// SessionImage is the agent image of the holtdroid commit pinned in go.mod.
const SessionImage = "ghcr.io/holtdroid/holtdroid-session:e79eced200534c03d37d308f5bedf894dcc13509"

// Screen is the default screen of Molo's devices: 1x density, so px are dp,
// and 16:9, which leaves a phone's browser room for controls around it.
var Screen = contract.Display{ID: "molo", Label: "Molo 16:9", Like: "360×640 dp, 1x", Width: 360, Height: 640, DPI: 160, Radius: 12, Cutout: "none"}

// BarsArg tells holtdroid-redroid to drop the navigation bar and leave an
// empty 8 dp status bar without the notification shade: Molo's clients draw
// the controls and the inbox.
const BarsArg = "androidboot.holtdroid_bars=minimal"

// DockerConfig is holtdroid's provider/docker configuration with Molo's
// defaults, overridden by the provider.docker keys. On a host with zram,
// devices may swap as much as their memory limit unless resources.limits.swap
// is set.
func DockerConfig(listen string, raw map[string]any, host contract.HostInfo) (dockerprovider.Config, error) {
	cfg := dockerprovider.DefaultConfig()
	cfg.Image = SessionImage
	cfg.HostName = "molo"
	cfg.Redroid.Screens = append([]contract.Display{Screen}, cfg.Redroid.Screens...)
	dec, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			mapstructure.StringToSliceHookFunc(","),
			mapstructure.TextUnmarshallerHookFunc(),
		),
		Result:           &cfg,
		WeaklyTypedInput: true,
		ErrorUnused:      true,
		MatchName:        strings.EqualFold,
	})
	if err != nil {
		return cfg, err
	}
	if err := dec.Decode(raw); err != nil {
		return cfg, fmt.Errorf("provider.docker: %w", err)
	}
	if !slices.Contains(cfg.Redroid.Args, BarsArg) {
		cfg.Redroid.Args = append(cfg.Redroid.Args, BarsArg)
	}
	if _, set := cfg.Resources.Limits["swap"]; !set && host.Zram > 0 && cfg.Resources.Limits["memory"] != "" {
		cfg.Resources.Limits = maps.Clone(cfg.Resources.Limits)
		cfg.Resources.Limits["swap"] = cfg.Resources.Limits["memory"]
	}
	cfg.Listen = listen
	return cfg, cfg.Validate()
}

// Docker serves the Provider contract on top of the Docker Engine, and the
// molo-agent container's route next to it. Only this process talks to the
// Docker socket.
func Docker(ctx context.Context, cfg dockerprovider.Config, reg *secrets.Registry, agent config.ProviderAgent) (http.Handler, error) {
	engine, err := dockerprovider.NewClient(cfg.Host)
	if err != nil {
		return nil, err
	}
	p, err := dockerprovider.New(ctx, cfg, engine, reg)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	contract.RegisterProvider(contract.NewAPI(mux, "Molo provider"), p)
	if agent.Image != "" {
		eng, err := NewEngine(cfg.Host)
		if err != nil {
			return nil, err
		}
		(&Agent{Cfg: agent, Docker: eng, Logger: slog.Default()}).Register(mux)
	}
	return mux, nil
}

// StartFake serves holtdroid's provider/fake and its simulated agents on a
// loopback port until ctx ends, and returns its base URL. Boot stages take
// step each.
func StartFake(ctx context.Context, slots int, step time.Duration) (string, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	base := "http://" + ln.Addr().String()
	p := fake.New(fake.Config{Slots: slots, PublicURL: base, StepDelay: step})
	mux := http.NewServeMux()
	contract.RegisterProvider(contract.NewAPI(mux, "Molo fake provider"), p)
	mux.Handle("/agents/", p.AgentHandler())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("fake provider stopped", "err", err)
		}
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	return base, nil
}
