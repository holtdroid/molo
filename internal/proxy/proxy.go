// Package proxy forwards the web panel's calls to a device agent through
// holtdroid's agentproxy, limited to an allowlist of agent routes.
package proxy

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/holtdroid/holtdroid/agentproxy"
)

// ScreenStream is the agent's scrcpy WebSocket: an open one is a viewer of
// the device's screen.
const ScreenStream = "/display/scrcpy"

type Route struct {
	Method string
	Path   string
	Prefix bool
}

// Panel are the agent calls the web panel makes: the scrcpy stream and its
// control channel, input, clipboard, status and screenshots. App data, ADB,
// Frida scripts, DevTools and everything else stay closed.
var Panel = []Route{
	{http.MethodGet, ScreenStream, false},
	{http.MethodGet, "/display/audio", false},
	{http.MethodGet, "/v1/health", false},
	{http.MethodGet, "/v1/status", false},
	{http.MethodGet, "/v1/state", false},
	{http.MethodGet, "/v1/screen", false},
	{http.MethodGet, "/v1/device", false},
	{http.MethodGet, "/v1/device/screenshot", false},
	{http.MethodGet, "/v1/device/insets", false},
	{http.MethodPost, "/v1/device/input", false},
	{http.MethodPost, "/v1/device/actions/", true},
	{http.MethodGet, "/v1/clipboard", false},
	{http.MethodPost, "/v1/clipboard", false},
	{http.MethodGet, "/v1/clipboard/events", false},
}

var ErrClosed = errors.New("this agent call is not open to the panel")

// Allow checks a request by its cleaned path below the agent prefix. A
// prefix route covers one more path segment.
func Allow(routes []Route, method, rel string) error {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	for _, rt := range routes {
		if rt.Method != method {
			continue
		}
		if !rt.Prefix && rel == rt.Path {
			return nil
		}
		if rest, ok := strings.CutPrefix(rel, rt.Path); rt.Prefix && ok && rest != "" && !strings.Contains(rest, "/") {
			return nil
		}
	}
	return ErrClosed
}

// Agent proxies r to the agent at target, with prefix stripped. The caller
// has authenticated r; its cookies and credentials never reach the agent.
func Agent(w http.ResponseWriter, r *http.Request, target *url.URL, prefix string, routes []Route, logger *slog.Logger) {
	r.Header.Del("Cookie")
	p := &agentproxy.Proxy{
		Target: target,
		Prefix: prefix,
		Strip:  []string{"Authorization", "X-Holtdroid-User"},
		Allow:  func(r *http.Request, rel string) error { return Allow(routes, r.Method, rel) },
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			logger.Warn("agent proxy", "target", target.Redacted(), "err", err)
			http.Error(w, "device agent unavailable", http.StatusBadGateway)
		},
	}
	p.ServeHTTP(w, r)
}
