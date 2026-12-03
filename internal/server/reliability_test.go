package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
)

func TestTokensReviewAfterCredentialReset(t *testing.T) {
	tests := []struct {
		name   string
		reset  func(*harness, *browser)
		finish func(*harness, *browser)
		left   int
	}{
		{"password change, revoke all", func(h *harness, b *browser) {
			b.expect(b.do(http.MethodPut, "/api/v1/auth/password", map[string]any{"password": "another long password"}), http.StatusNoContent)
		}, func(h *harness, b *browser) {
			h.now = h.now.Add(10 * time.Minute)
			b.expect(b.do(http.MethodPost, "/api/v1/mcp/tokens/revoke-all", nil), http.StatusForbidden)
			b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "another long password"}), http.StatusNoContent)
			rec := b.do(http.MethodPost, "/api/v1/mcp/tokens/revoke-all", nil)
			b.expect(rec, http.StatusOK)
			if got := decode[RevokedTokens](t, rec); got.Revoked != 2 {
				t.Fatalf("revoked = %+v", got)
			}
		}, 0},
		{"recovery, keep them", func(h *harness, b *browser) {
			link, err := h.app.Owner.RecoveryLink(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			b.expect(b.do(http.MethodPost, "/api/v1/auth/setup",
				map[string]any{"token": link[strings.Index(link, "#token=")+7:], "password": "recovered password"}), http.StatusNoContent)
		}, func(h *harness, b *browser) {
			b.expect(b.do(http.MethodDelete, "/api/v1/mcp/tokens/review", nil), http.StatusNoContent)
		}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, nil)
			b := signedInBrowser(t, h)
			for _, name := range []string{"Claude", "CI"} {
				b.expect(b.do(http.MethodPost, "/api/v1/mcp/tokens", map[string]any{"name": name}), http.StatusCreated)
			}
			if me := decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil)); me.TokensReview != nil {
				t.Fatalf("review before a reset: %v", me.TokensReview)
			}
			h.now = h.now.Add(time.Minute)
			tt.reset(h, b)
			me := decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil))
			if me.TokensReview == nil || !me.TokensReview.Equal(h.now) {
				t.Fatalf("review = %v, want %v", me.TokensReview, h.now)
			}
			if list := decode[[]any](t, b.do(http.MethodGet, "/api/v1/mcp/tokens", nil)); len(list) != 2 {
				t.Fatalf("a reset revoked tokens: %d left", len(list))
			}
			tt.finish(h, b)
			if me := decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil)); me.TokensReview != nil {
				t.Fatalf("review still shown: %v", me.TokensReview)
			}
			if list := decode[[]any](t, b.do(http.MethodGet, "/api/v1/mcp/tokens", nil)); len(list) != tt.left {
				t.Fatalf("tokens = %d, want %d", len(list), tt.left)
			}
		})
	}
}

func TestConcurrentWakesCountOnce(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Lazy", "mode": "on-demand"}))
	tests := []struct {
		name   string
		wakers int
		want   int64
	}{
		{"together", 6, 1},
		{"again after sleep", 3, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/sleep", nil), http.StatusOK)
			before, err := h.app.opts.Devices.Get(t.Context(), d.ID)
			if err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			for range tt.wakers {
				wg.Go(func() {
					after, err := h.app.opts.Devices.Start(context.Background(), d.ID)
					if err != nil {
						t.Error(err)
						return
					}
					h.app.countWake(context.Background(), before, after)
				})
			}
			wg.Wait()
			if got := h.counter("devices.wakeups"); got != tt.want {
				t.Fatalf("wakeups = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAgentProxyCachesAgentURL(t *testing.T) {
	var gets atomic.Int32
	h := newHarness(t, func(cfg *config.Config) {
		target, _ := url.Parse(cfg.Provider.URL)
		rp := httputil.NewSingleHostReverseProxy(target)
		counting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/devices/") {
				gets.Add(1)
			}
			rp.ServeHTTP(w, r)
		}))
		t.Cleanup(counting.Close)
		cfg.Provider.URL = counting.URL
	})
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"}))
	b.waitDevice(d.ID, devices.StateRunning)
	tests := []struct {
		name     string
		advance  time.Duration
		requests int
		want     int32
	}{
		{"within the ttl", 0, 10, 1},
		{"after the ttl", 3 * time.Second, 10, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h.now = h.now.Add(tt.advance)
			gets.Store(0)
			for range tt.requests {
				b.expect(b.do(http.MethodGet, d.AgentPath+"/v1/state", nil), http.StatusOK)
			}
			if got := gets.Load(); got != tt.want {
				t.Fatalf("provider calls = %d, want %d", got, tt.want)
			}
		})
	}
}
