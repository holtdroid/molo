// Package server is Molo's BFF: the /api/v1 UI API described by OpenAPI.
package server

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/agent"
	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/appblock"
	"github.com/holtdroid/molo/internal/approvals"
	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/counters"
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
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/tasks"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/traffic"
	"github.com/holtdroid/molo/internal/vars"
	"github.com/holtdroid/molo/internal/widgets"
	"github.com/holtdroid/molo/moloid"
)

const Title = "Molo"

type Options struct {
	Version      string
	Database     string
	Owner        *owner.Service
	Identity     *identity.Service
	Integrations *integrations.Service
	Devices      *devices.Client
	AgentHTTP    *http.Client
	Origin       string
	UI           fs.FS
	Counters     *counters.Store
	Hub          *hub.Client
	Reminders    *reminders.Store
	Limiter      *owner.Limiter
	Proxies      []netip.Prefix
	Tokens       *tokens.Store
	Variables    *vars.Store
	Activity     *activity.Hub
	Leases       *lease.Manager
	MCP          http.Handler
	Uploads      *apps.Uploads
	// MaxSnapshotImport caps an uploaded snapshot archive; zero is 16 GiB.
	MaxSnapshotImport int64
	Tasks             *tasks.Store
	Runs              ScriptRuns
	Widgets           *widgets.Store
	Home              *home.Store
	Scheduler         *scheduler.Scheduler
	Notifications     *notify.Store
	Traffic           *traffic.Service
	Approvals         *approvals.Store
	AppBlocks         *appblock.Store
	OAuth             *oauth.Server
	AI                *ai.Service
	Push              *push.Service
	Agent             *agent.Service
	Logger            *slog.Logger
	Now               func() time.Time
}

type Server struct {
	opts    Options
	uptime  *uptime
	wakesMu sync.Mutex
	wakes   map[string]time.Time

	installsMu    sync.Mutex
	installs      map[string]bool
	registrations *owner.Limiter
	api           huma.API
	handler       http.Handler
}

func New(opts Options) *Server {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Leases == nil {
		opts.Leases = lease.New(lease.Options{Now: opts.Now, Logger: opts.Logger})
	}
	if opts.Limiter == nil {
		opts.Limiter = owner.NewLimiter(12*time.Second, 5, opts.Now)
	}
	mux := http.NewServeMux()
	cfg := huma.DefaultConfig(Title, opts.Version)
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"
	cfg.SchemasPath = "/api/schemas"
	cfg.Info.Description = "The Molo server's UI API."
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"session": {Type: "apiKey", In: "cookie", Name: owner.CookieName},
	}
	api := humago.New(mux, cfg)
	s := &Server{
		opts: opts, api: api, uptime: newUptime(opts.Now()), wakes: map[string]time.Time{}, installs: map[string]bool{},
		registrations: owner.NewLimiter(6*time.Second, 10, opts.Now),
	}
	s.registerServer(api)
	s.registerSettings(api)
	s.registerAuth(api)
	s.registerIdentity(api)
	s.registerIntegrations(api)
	s.registerDevices(api)
	s.registerSnapshots(api)
	s.registerSnapshotIO(api, mux)
	s.registerAchievements(api)
	s.registerSupport(api)
	s.registerReminders(api)
	s.registerApps(api, mux)
	s.registerHome(api)
	s.registerAgent(mux)
	s.registerBuiltinAgent(api)
	s.registerMCP(api, mux)
	s.registerOAuth(api, mux)
	s.registerVariables(api)
	s.registerTasks(api, mux)
	s.registerWidgets(api, mux)
	s.registerLogins(api)
	s.registerSchedules(api)
	s.registerTraffic(api)
	s.registerSafety(api)
	s.registerAI(api)
	s.registerPush(api)
	s.registerCamera(api, mux)
	s.registerUI(mux)
	s.handler = s.withRequest(s.crossOrigin().Handler(mux))
	return s
}

func (s *Server) crossOrigin() *http.CrossOriginProtection {
	c := http.NewCrossOriginProtection()
	c.AddInsecureBypassPattern(mcp.Path)
	for _, p := range []string{oauth.TokenPath, oauth.RegisterPath, oauth.RevokePath} {
		c.AddInsecureBypassPattern(p)
	}
	if s.opts.Origin != "" {
		if err := c.AddTrustedOrigin(s.opts.Origin); err != nil {
			s.opts.Logger.Warn("trusted origin", "origin", s.opts.Origin, "err", err)
		}
	}
	return c
}

func (s *Server) Handler() http.Handler  { return s.handler }
func (s *Server) OpenAPI() *huma.OpenAPI { return s.api.OpenAPI() }

type requestKey struct{}

type requestInfo struct {
	ip     string
	cookie string
}

func (s *Server) withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'self'; object-src 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(s.opts.Origin, "https://") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		info := requestInfo{ip: clientKey(clientAddr(r, s.opts.Proxies))}
		if c, err := r.Cookie(owner.CookieName); err == nil {
			info.cookie = c.Value
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, info)))
	})
}

// clientAddr is the connection's address or, when that is a trusted proxy,
// the rightmost X-Forwarded-For entry that is not one.
func clientAddr(r *http.Request, proxies []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !trusted(addr.Unmap(), proxies) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, raw := range slices.Backward(hops) {
		hop, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil {
			return host
		}
		host = hop.Unmap().String()
		if !trusted(hop.Unmap(), proxies) {
			break
		}
	}
	return host
}

func trusted(a netip.Addr, proxies []netip.Prefix) bool {
	for _, p := range proxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// clientKey is the rate-limit key of an address: the address for IPv4, its
// /64 for IPv6, where one client holds the whole prefix.
func clientKey(host string) string {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()
	if addr.Is6() {
		p, _ := addr.WithZone("").Prefix(64)
		return p.String()
	}
	return addr.String()
}

func request(ctx context.Context) requestInfo {
	info, _ := ctx.Value(requestKey{}).(requestInfo)
	return info
}

var signedIn = []map[string][]string{{"session": {}}}

func (s *Server) session(ctx context.Context) (owner.Session, error) {
	sess, err := s.opts.Owner.Authenticate(ctx, request(ctx).cookie)
	if err != nil {
		return owner.Session{}, apiError(err)
	}
	return sess, nil
}

func (s *Server) recentSession(ctx context.Context) (owner.Session, error) {
	sess, err := s.session(ctx)
	if err != nil {
		return sess, err
	}
	if !sess.Recent(s.opts.Now()) {
		return sess, apiError(owner.ErrReauth)
	}
	return sess, nil
}

func (s *Server) throttle(ctx context.Context) error {
	if ip := request(ctx).ip; !s.opts.Limiter.Allow(ip) {
		s.opts.Logger.Warn("sign-in throttled", "client", ip)
		return huma.Error429TooManyRequests("too many attempts, wait a minute")
	}
	return nil
}

func apiError(err error) error {
	var se huma.StatusError
	var unknown *moloid.UnknownWordError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err
	case errors.Is(err, owner.ErrUnauthenticated), errors.Is(err, owner.ErrBadCredentials):
		return huma.Error401Unauthorized(err.Error())
	case errors.Is(err, owner.ErrReauth):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, owner.ErrInvalidToken):
		return huma.Error410Gone(err.Error())
	case errors.Is(err, owner.ErrNoOwner):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, owner.ErrWeakPassword), errors.Is(err, devices.ErrInvalid),
		errors.Is(err, moloid.ErrWordCount), errors.Is(err, moloid.ErrChecksum), errors.As(err, &unknown),
		errors.Is(err, reminders.ErrVariant):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, owner.ErrLastCredential), errors.Is(err, identity.ErrSameID):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, owner.ErrNotFound), errors.Is(err, devices.ErrNotFound), errors.Is(err, identity.ErrNoIdentity):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, identity.ErrLocked), errors.Is(err, identity.ErrOff), errors.Is(err, integrations.ErrLocked):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, identity.ErrNotStored):
		return huma.Error409Conflict(err.Error())
	}
	return err
}

type ServerInfo struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Database     string `json:"database" enum:"memory,sqlite" doc:"memory loses everything on restart"`
	Integrations string `json:"integrations" enum:"on,off"`
}

type Settings struct {
	Version      string        `json:"version"`
	Database     string        `json:"database" enum:"memory,sqlite"`
	PublicURL    string        `json:"publicUrl" doc:"origin of the panel, from publicUrl"`
	MCPURL       string        `json:"mcpUrl"`
	Devices      *devices.Info `json:"devices,omitempty" doc:"slots and versions; missing while the provider doesn't answer"`
	DevicesError string        `json:"devicesError,omitempty" enum:"unreachable,unsupported"`
}

func (s *Server) registerSettings(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "getSettings", Method: http.MethodGet, Path: "/api/v1/settings", Tags: []string{"server"}, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body Settings }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			out := Settings{Version: s.opts.Version, Database: s.opts.Database, PublicURL: s.opts.Origin, MCPURL: s.opts.Origin + "/mcp"}
			info, err := s.opts.Devices.Info(ctx)
			switch {
			case err == nil:
				out.Devices = &info
			case errors.Is(err, devices.ErrUnsupported):
				out.DevicesError = "unsupported"
			default:
				s.opts.Logger.Warn("provider info", "err", err)
				out.DevicesError = "unreachable"
			}
			return &struct{ Body Settings }{out}, nil
		})
}

func (s *Server) registerServer(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "getServer", Method: http.MethodGet, Path: "/api/v1/server", Tags: []string{"server"}},
		func(context.Context, *struct{}) (*struct{ Body ServerInfo }, error) {
			info := ServerInfo{Name: "molo", Version: s.opts.Version, Database: s.opts.Database, Integrations: "on"}
			if s.opts.Integrations.Off() {
				info.Integrations = "off"
			}
			return &struct{ Body ServerInfo }{info}, nil
		})
}
