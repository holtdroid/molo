package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/descope/virtualwebauthn"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/hub/hubtest"
	"github.com/holtdroid/molo/internal/identity"
	"github.com/holtdroid/molo/internal/integrations"
	"github.com/holtdroid/molo/internal/provider"
)

const (
	origin  = "https://molo.example.dev"
	phraseA = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
	idA     = "molo1d3hhc30g5xfqk2xfkj8ynjqzm4hynjqk7qs6lw7knd43mesf3e2qfhyrrp"
	phraseB = "legal winner thank year wave sausage worth useful legal winner thank yellow"
	idB     = "molo14xvcj0sm4g84tt58jxrum5t2axs2clmezu0qua908jggmr4l7q5sv9f3dm"
)

var rp = virtualwebauthn.RelyingParty{ID: "molo.example.dev", Name: "Molo", Origin: origin}

type harness struct {
	t    *testing.T
	app  *App
	hub  *hubtest.Hub
	mu   sync.Mutex
	now  time.Time
	logs *bytes.Buffer
	push *httptest.Server
	// pushed answers the push service's requests when set.
	pushed http.HandlerFunc
}

func (h *harness) clock() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

func (h *harness) setClock(t time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = t
}

func newHarness(t *testing.T, mutate func(*config.Config)) *harness {
	t.Helper()
	cfg := config.Config{
		PublicURL: origin, SessionKey: strings.Repeat("s", 32), SessionTTL: 24 * time.Hour,
		Database: config.Database{Type: config.DatabaseMemory}, Integrations: config.IntegrationsOn,
		Apps: config.Apps{UploadDir: t.TempDir()},
	}
	fake, err := provider.StartFake(t.Context(), 8, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider.URL = fake
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, now: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), logs: &bytes.Buffer{}}
	h.hub = hubtest.New(h.clock)
	t.Cleanup(h.hub.Close)
	cfg.Hub.URL = h.hub.URL
	h.push = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		f := h.pushed
		h.mu.Unlock()
		if f == nil {
			w.WriteHeader(http.StatusCreated)
			return
		}
		f(w, r)
	}))
	t.Cleanup(h.push.Close)
	app, err := OpenApp(context.Background(), cfg, AppOptions{
		Version: "test", Logger: slog.New(slog.NewTextHandler(h.logs, nil)), Now: h.clock, PushHTTP: h.push.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	h.app = app
	return h
}

func (h *harness) setupToken() string {
	h.t.Helper()
	if err := h.app.AnnounceSetup(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	logs := h.logs.String()
	_, after, ok := strings.CutLast(logs, "#token=")
	if !ok {
		h.t.Fatalf("no setup link in logs: %s", logs)
	}
	return strings.TrimRight(strings.Fields(after)[0], `"`)
}

type browser struct {
	h       *harness
	ip      string
	xff     string
	cookies map[string]*http.Cookie
	auth    virtualwebauthn.Authenticator
	creds   []virtualwebauthn.Credential
}

func (h *harness) browser() *browser {
	return &browser{h: h, ip: "192.0.2.1", cookies: map[string]*http.Cookie{}, auth: virtualwebauthn.NewAuthenticator()}
}

func (b *browser) do(method, path string, body any) *httptest.ResponseRecorder {
	b.h.t.Helper()
	var raw io.Reader = http.NoBody
	if body != nil {
		data, _ := json.Marshal(body)
		raw = bytes.NewReader(data)
	}
	r := httptest.NewRequest(method, path, raw)
	r.RemoteAddr = b.ip + ":4000"
	if b.xff != "" {
		r.Header.Set("X-Forwarded-For", b.xff)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.h.app.Handler().ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return rec
}

func (b *browser) expect(rec *httptest.ResponseRecorder, code int) {
	b.h.t.Helper()
	if rec.Code != code {
		b.h.t.Fatalf("got %d, want %d: %s", rec.Code, code, rec.Body.String())
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return v
}

func (b *browser) register(body map[string]any) *httptest.ResponseRecorder {
	b.h.t.Helper()
	rec := b.do(http.MethodPost, "/api/v1/auth/passkey/register/begin", body)
	if rec.Code != http.StatusOK {
		return rec
	}
	opts, err := virtualwebauthn.ParseAttestationOptions(string(decode[struct{ Options json.RawMessage }](b.h.t, rec).Options))
	if err != nil {
		b.h.t.Fatal(err)
	}
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	b.auth.Options.UserHandle = []byte(opts.UserID)
	b.auth.AddCredential(cred)
	b.creds = append(b.creds, cred)
	finish := map[string]any{"credential": json.RawMessage(virtualwebauthn.CreateAttestationResponse(rp, b.auth, cred, *opts)), "name": "Phone"}
	if tok, ok := body["token"]; ok {
		finish["token"] = tok
	}
	return b.do(http.MethodPost, "/api/v1/auth/passkey/register/finish", finish)
}

func (b *browser) passkeyLogin() *httptest.ResponseRecorder {
	b.h.t.Helper()
	rec := b.do(http.MethodPost, "/api/v1/auth/passkey/login/begin", nil)
	b.expect(rec, http.StatusOK)
	opts, err := virtualwebauthn.ParseAssertionOptions(string(decode[struct{ Options json.RawMessage }](b.h.t, rec).Options))
	if err != nil {
		b.h.t.Fatal(err)
	}
	resp := virtualwebauthn.CreateAssertionResponse(rp, b.auth, b.creds[0], *opts)
	return b.do(http.MethodPost, "/api/v1/auth/passkey/login/finish", map[string]any{"credential": json.RawMessage(resp)})
}

func TestUnauthenticatedRoutes(t *testing.T) {
	h := newHarness(t, nil)
	b := h.browser()
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodGet, "/api/v1/identity"},
		{http.MethodPost, "/api/v1/identity/reveal"},
		{http.MethodPost, "/api/v1/identity/generate"},
		{http.MethodGet, "/api/v1/integrations"},
		{http.MethodGet, "/api/v1/devices"},
		{http.MethodGet, "/api/v1/devices/dev_x"},
		{http.MethodPost, "/api/v1/devices/dev_x/wake"},
		{http.MethodPost, "/api/v1/devices/dev_x/sleep"},
		{http.MethodDelete, "/api/v1/devices/dev_x"},
		{http.MethodGet, "/api/v1/settings"},
		{http.MethodGet, "/api/v1/achievements"},
		{http.MethodPost, "/api/v1/achievements/sync"},
		{http.MethodGet, "/api/v1/achievements/last-batch"},
		{http.MethodGet, "/api/v1/support"},
		{http.MethodGet, "/api/v1/reminders"},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			b.expect(b.do(r.method, r.path, nil), http.StatusUnauthorized)
		})
	}
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "x"}), http.StatusUnauthorized)
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/dev_x", map[string]any{"name": "x"}), http.StatusUnauthorized)

	info := decode[ServerInfo](t, b.do(http.MethodGet, "/api/v1/server", nil))
	if info.Version != "test" || info.Database != "memory" || info.Integrations != "on" {
		t.Fatalf("server = %+v", info)
	}
	st := decode[AuthStatus](t, b.do(http.MethodGet, "/api/v1/auth", nil))
	if !st.SetupRequired || st.SignedIn {
		t.Fatalf("auth = %+v", st)
	}
	b.expect(b.do(http.MethodGet, "/api/openapi.json", nil), http.StatusOK)
}

func TestPasswordFlow(t *testing.T) {
	h := newHarness(t, nil)
	b := h.browser()
	tok := h.setupToken()

	b.expect(b.do(http.MethodPost, "/api/v1/auth/setup", map[string]any{"token": tok, "password": "short"}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/setup", map[string]any{"token": "nope", "password": "long enough password"}), http.StatusGone)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/setup", map[string]any{"token": tok, "password": "long enough password"}), http.StatusNoContent)
	if c := b.cookies["molo_session"]; c == nil || !c.HttpOnly || !c.Secure {
		t.Fatalf("session cookie = %+v", c)
	}
	st := decode[AuthStatus](t, b.do(http.MethodGet, "/api/v1/auth", nil))
	if st.SetupRequired || !st.SignedIn || !st.PasswordSet || st.Passkeys {
		t.Fatalf("auth = %+v", st)
	}
	me := decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil))
	if !me.PasswordSet || !me.AuthTime.Equal(h.now) || len(me.Passkeys) != 0 {
		t.Fatalf("me = %+v", me)
	}

	b.expect(b.do(http.MethodPost, "/api/v1/auth/logout", nil), http.StatusNoContent)
	b.expect(b.do(http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), http.StatusUnauthorized)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodGet, "/api/v1/me", nil), http.StatusOK)

	h.now = h.now.Add(10 * time.Minute)
	b.expect(b.do(http.MethodPut, "/api/v1/auth/password", map[string]any{"password": "another long password"}), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodPut, "/api/v1/auth/password", map[string]any{"password": "another long password"}), http.StatusNoContent)

	link, err := h.app.Owner.RecoveryLink(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other := h.browser()
	other.ip = "192.0.2.2"
	other.expect(other.do(http.MethodPost, "/api/v1/auth/setup",
		map[string]any{"token": link[strings.Index(link, "#token=")+7:], "password": "recovered password"}), http.StatusNoContent)
	b.expect(b.do(http.MethodGet, "/api/v1/me", nil), http.StatusUnauthorized)
	other.expect(other.do(http.MethodGet, "/api/v1/me", nil), http.StatusOK)
}

func TestLoginRateLimit(t *testing.T) {
	h := newHarness(t, nil)
	b := h.browser()
	b.expect(b.do(http.MethodPost, "/api/v1/auth/setup", map[string]any{"token": h.setupToken(), "password": "long enough password"}), http.StatusNoContent)
	for range 4 {
		b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "wrong password"}), http.StatusUnauthorized)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusTooManyRequests)
	other := h.browser()
	other.ip = "198.51.100.7"
	other.expect(other.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	h.now = h.now.Add(time.Minute)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
}

func TestPasskeyFlow(t *testing.T) {
	h := newHarness(t, nil)
	b := h.browser()
	b.expect(b.do(http.MethodPost, "/api/v1/auth/passkey/login/begin", nil), http.StatusConflict)
	b.expect(b.register(map[string]any{}), http.StatusUnauthorized)
	b.expect(b.register(map[string]any{"token": h.setupToken()}), http.StatusNoContent)
	me := decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil))
	if me.PasswordSet || len(me.Passkeys) != 1 || me.Passkeys[0].Name != "Phone" {
		t.Fatalf("me = %+v", me)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/auth/passkeys/"+me.Passkeys[0].ID, nil), http.StatusConflict)

	b.expect(b.do(http.MethodPost, "/api/v1/auth/logout", nil), http.StatusNoContent)
	h.now = h.now.Add(time.Hour)
	b.expect(b.passkeyLogin(), http.StatusNoContent)
	b.expect(b.do(http.MethodGet, "/api/v1/me", nil), http.StatusOK)
	if _, ok := b.cookies["molo_webauthn"]; ok {
		t.Fatal("challenge cookie kept after sign-in")
	}
	b.expect(b.register(map[string]any{}), http.StatusNoContent)
	me = decode[Me](t, b.do(http.MethodGet, "/api/v1/me", nil))
	if len(me.Passkeys) != 2 {
		t.Fatalf("passkeys = %d", len(me.Passkeys))
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/auth/passkeys/"+me.Passkeys[1].ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/auth/passkeys/"+me.Passkeys[1].ID, nil), http.StatusConflict)
}

func signedInBrowser(t *testing.T, h *harness) *browser {
	t.Helper()
	b := h.browser()
	b.expect(b.do(http.MethodPost, "/api/v1/auth/setup", map[string]any{"token": h.setupToken(), "password": "long enough password"}), http.StatusNoContent)
	return b
}

func TestIdentity(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*config.Config)
		mode       identity.Mode
		reveal     int
		use        map[string]any
		useStatus  int
		wantID     string
		wantMerged string
	}{
		{
			"memory has none", nil, identity.ModeNone, http.StatusNotFound,
			map[string]any{"phrase": phraseA},
			http.StatusConflict, "", "",
		},
		{
			"env locked", func(c *config.Config) { c.Identity = phraseA }, identity.ModeEnv, http.StatusForbidden,
			map[string]any{"phrase": phraseB},
			http.StatusForbidden, "", "",
		},
		{
			"env merge another into this", func(c *config.Config) { c.Identity = phraseA }, identity.ModeEnv, http.StatusForbidden,
			map[string]any{"phrase": phraseB, "merge": true},
			http.StatusOK, idA, idB,
		},
		{
			"off", func(c *config.Config) { c.Identity = phraseA; c.Integrations = config.IntegrationsOff }, identity.ModeOff, http.StatusForbidden,
			map[string]any{"phrase": phraseB},
			http.StatusForbidden, "", "",
		},
		{
			"bad phrase", func(c *config.Config) { c.Identity = phraseA }, identity.ModeEnv, http.StatusForbidden,
			map[string]any{"phrase": "abandon zoo", "merge": true},
			http.StatusUnprocessableEntity, "", "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.mutate)
			b := signedInBrowser(t, h)
			st := decode[identity.Status](t, b.do(http.MethodGet, "/api/v1/identity", nil))
			if st.Mode != tt.mode {
				t.Fatalf("status = %+v", st)
			}
			b.expect(b.do(http.MethodPost, "/api/v1/identity/reveal", nil), tt.reveal)
			rec := b.do(http.MethodPost, "/api/v1/identity/use", tt.use)
			b.expect(rec, tt.useStatus)
			if tt.useStatus == http.StatusOK {
				res := decode[identity.UseResult](t, rec)
				if res.ID != tt.wantID || res.Merged != tt.wantMerged {
					t.Fatalf("use = %+v", res)
				}
			}
			gen := decode[GeneratedPhrase](t, b.do(http.MethodPost, "/api/v1/identity/generate", nil))
			if len(strings.Fields(gen.Phrase)) != 12 || !strings.HasPrefix(gen.ID, "molo1") || gen.Env != "MOLO_IDENTITY="+gen.Phrase {
				t.Fatalf("generate = %+v", gen)
			}
		})
	}
}

func TestStoredIdentityRevealNeedsRecentSignIn(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.Database = config.Database{Type: config.DatabaseSQLite, Path: t.TempDir() + "/molo.db"}
	})
	b := signedInBrowser(t, h)
	st := decode[identity.Status](t, b.do(http.MethodGet, "/api/v1/identity", nil))
	if st.Mode != identity.ModeStored || st.Locked || !strings.HasPrefix(st.ID, "molo1") {
		t.Fatalf("status = %+v", st)
	}
	phrase := decode[Phrase](t, b.do(http.MethodPost, "/api/v1/identity/reveal", nil))
	if len(strings.Fields(phrase.Phrase)) != 12 {
		t.Fatalf("phrase = %q", phrase.Phrase)
	}
	if strings.Contains(h.logs.String(), phrase.Phrase) || !strings.Contains(h.logs.String(), "recovery phrase revealed") {
		t.Fatal("reveal not logged as a fact, or phrase logged")
	}
	h.now = h.now.Add(6 * time.Minute)
	b.expect(b.do(http.MethodPost, "/api/v1/identity/reveal", nil), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/identity/use", map[string]any{"phrase": phraseB}), http.StatusForbidden)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
	res := decode[identity.UseResult](t, b.do(http.MethodPost, "/api/v1/identity/use", map[string]any{"phrase": phraseB, "merge": true}))
	if res.ID != idB || res.Merged != st.ID {
		t.Fatalf("use = %+v", res)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/identity/use", map[string]any{"phrase": phraseB}), http.StatusConflict)
}

func TestIntegrations(t *testing.T) {
	tests := []struct {
		name   string
		off    bool
		status int
		want   integrations.State
	}{
		{"on", false, http.StatusOK, integrations.State{Enabled: true, Relay: true, UpdateCheck: true}},
		{"off", true, http.StatusForbidden, integrations.State{Locked: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(c *config.Config) {
				if tt.off {
					c.Integrations = config.IntegrationsOff
				}
			})
			b := signedInBrowser(t, h)
			b.expect(b.do(http.MethodPut, "/api/v1/integrations", map[string]any{"achievements": false}), tt.status)
			if got := decode[integrations.State](t, b.do(http.MethodGet, "/api/v1/integrations", nil)); got != tt.want {
				t.Fatalf("state = %+v", got)
			}
			if tt.off {
				if info := decode[ServerInfo](t, b.do(http.MethodGet, "/api/v1/server", nil)); info.Integrations != "off" {
					t.Fatalf("server = %+v", info)
				}
			}
		})
	}
}

func (b *browser) waitDevice(id string, want devices.State) devices.Device {
	b.h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		d := decode[devices.Device](b.h.t, b.do(http.MethodGet, "/api/v1/devices/"+id, nil))
		if d.State == want {
			return d
		}
		if time.Now().After(deadline) {
			b.h.t.Fatalf("state = %s, want %s", d.State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDevices(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": ""}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "x", "mode": "scheduled"}), http.StatusUnprocessableEntity)
	rec := b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"})
	b.expect(rec, http.StatusCreated)
	d := decode[devices.Device](t, rec)
	if d.State != devices.StateStopped || d.Mode != devices.ModeOnDemand || d.AgentPath != "/d/"+d.ID+"/agent" {
		t.Fatalf("device = %+v", d)
	}
	steps := []struct {
		method, path string
		status       int
		state        devices.State
	}{
		{http.MethodGet, "/api/v1/devices/" + d.ID, http.StatusOK, devices.StateStopped},
		{http.MethodPost, "/api/v1/devices/" + d.ID + "/wake", http.StatusOK, devices.StateStarting},
		{http.MethodPost, "/api/v1/devices/" + d.ID + "/sleep", http.StatusOK, devices.StateStopped},
		{http.MethodPost, "/api/v1/devices/dev_nope/wake", http.StatusNotFound, ""},
		{http.MethodGet, "/api/v1/devices/nope", http.StatusNotFound, ""},
	}
	for _, s := range steps {
		rec := b.do(s.method, s.path, nil)
		b.expect(rec, s.status)
		if s.state != "" {
			if got := decode[devices.Device](t, rec); got.State != s.state {
				t.Fatalf("%s %s: state %s", s.method, s.path, got.State)
			}
		}
	}
	if list := decode[[]devices.Device](t, b.do(http.MethodGet, "/api/v1/devices", nil)); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	renamed := b.do(http.MethodPatch, "/api/v1/devices/"+d.ID, map[string]any{"name": " Work phone "})
	b.expect(renamed, http.StatusOK)
	if got := decode[devices.Device](t, renamed); got.Name != "Work phone" || got.Mode != devices.ModeOnDemand {
		t.Fatalf("renamed = %+v", got)
	}
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/"+d.ID, map[string]any{"name": ""}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPatch, "/api/v1/devices/nope", map[string]any{"name": "x"}), http.StatusNotFound)
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "x", "android": "9"}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodDelete, "/api/v1/devices/"+d.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/devices/"+d.ID, nil), http.StatusNotFound)
	if list := decode[[]devices.Device](t, b.do(http.MethodGet, "/api/v1/devices", nil)); len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestSettings(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"}))
	b.waitDevice(d.ID, devices.StateRunning)
	got := decode[Settings](t, b.do(http.MethodGet, "/api/v1/settings", nil))
	if got.Version != "test" || got.Database != "memory" || got.PublicURL != origin || got.MCPURL != origin+"/mcp" || got.DevicesError != "" {
		t.Fatalf("settings = %+v", got)
	}
	if got.Devices == nil || got.Devices.Slots != (devices.Slots{Used: 1, Total: 8}) || got.Devices.Default == "" || len(got.Devices.Versions) == 0 {
		t.Fatalf("devices = %+v", got.Devices)
	}
}

func TestAgentProxy(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	lazy := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Lazy", "mode": "on-demand"}))
	b.expect(b.do(http.MethodGet, lazy.AgentPath+"/v1/state", nil), http.StatusConflict)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"}))
	b.waitDevice(d.ID, devices.StateRunning)

	tests := []struct {
		name, method, path string
		origin             string
		anonymous          bool
		status             int
	}{
		{"state", http.MethodGet, "/v1/state", "", false, http.StatusOK},
		{"device", http.MethodGet, "/v1/device", "", false, http.StatusOK},
		{"clipboard", http.MethodGet, "/v1/clipboard", "", false, http.StatusOK},
		{"same origin", http.MethodGet, "/v1/state", origin, false, http.StatusOK},
		{"signed out", http.MethodGet, "/v1/state", "", true, http.StatusUnauthorized},
		{"other origin", http.MethodGet, "/v1/state", "https://evil.example.dev", false, http.StatusForbidden},
		{"adb", http.MethodGet, "/adb", "", false, http.StatusForbidden},
		{"app data", http.MethodGet, "/v1/app-data/export", "", false, http.StatusForbidden},
		{"devtools", http.MethodGet, "/v1/devtools/targets", "", false, http.StatusForbidden},
		{"shell", http.MethodPost, "/v1/adb/run", "", false, http.StatusForbidden},
		{"settings", http.MethodPatch, "/v1/device", "", false, http.StatusForbidden},
		{"traversal is redirected first", http.MethodGet, "/v1/device/../app-data/export", "", false, http.StatusTemporaryRedirect},
		{"nested action", http.MethodPost, "/v1/device/actions/home/x", "", false, http.StatusForbidden},
		{"volume up", http.MethodPost, "/v1/device/actions/volume-up", "", false, http.StatusNoContent},
		{"unknown device", http.MethodGet, "/v1/state", "", false, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := d.AgentPath
			if tt.name == "unknown device" {
				base = devices.AgentPath("missing")
			}
			r := httptest.NewRequest(tt.method, base+tt.path, http.NoBody)
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			if !tt.anonymous {
				for _, c := range b.cookies {
					r.AddCookie(c)
				}
			}
			rec := httptest.NewRecorder()
			h.app.Handler().ServeHTTP(rec, r)
			if rec.Code != tt.status {
				t.Fatalf("%s %s = %d %s", tt.method, tt.path, rec.Code, rec.Body)
			}
		})
	}

	srv := httptest.NewServer(h.app.Handler())
	defer srv.Close()
	header := http.Header{}
	for _, c := range b.cookies {
		header.Add("Cookie", c.String())
	}
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+d.AgentPath+"/display/scrcpy", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, msg, err := ws.Read(ctx); err != nil || len(msg) == 0 {
		t.Fatalf("first frame: %d bytes, %v", len(msg), err)
	}
}
