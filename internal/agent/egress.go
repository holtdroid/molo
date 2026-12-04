package agent

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/agentd"
)

const mcpPath = "/mcp"

// Egress is the agent's only way out: HTTPS CONNECT to allowlisted hosts
// on port 443, after the name resolves to public addresses only.
type EgressProxy struct {
	S        *Service
	Resolver interface {
		LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	}
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	MCP  http.Handler
}

func (p *EgressProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect && p.MCP != nil && (r.URL.Path == mcpPath || strings.HasPrefix(r.URL.Path, mcpPath+"/")) {
		p.MCP.ServeHTTP(w, r)
		return
	}
	if !p.authorized(r) {
		w.Header().Set("Proxy-Authenticate", `Basic realm="molo-agent"`)
		http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
		return
	}
	if r.Method != http.MethodConnect {
		http.Error(w, "only HTTPS through CONNECT", http.StatusMethodNotAllowed)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != "443" {
		http.Error(w, "only port 443", http.StatusForbidden)
		return
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	addr, reason := p.check(ctx, host)
	p.S.hit(host, reason == "")
	if reason != "" {
		http.Error(w, reason, http.StatusForbidden)
		return
	}
	dial := p.Dial
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	up, err := dial(ctx, "tcp", net.JoinHostPort(addr.String(), port))
	if err != nil {
		http.Error(w, "can't reach "+host, http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		http.Error(w, "no hijacking", http.StatusInternalServerError)
		return
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		return
	}
	_, _ = conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	var wg sync.WaitGroup
	wg.Go(func() {
		if n := buf.Reader.Buffered(); n > 0 {
			b, _ := buf.Peek(n)
			_, _ = up.Write(b)
		}
		_, _ = io.Copy(up, conn)
		closeWrite(up)
	})
	wg.Go(func() {
		_, _ = io.Copy(conn, up)
		closeWrite(conn)
	})
	wg.Wait()
	_ = up.Close()
	_ = conn.Close()
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

func (p *EgressProxy) authorized(r *http.Request) bool {
	_, secret := p.S.client()
	if secret == "" {
		return false
	}
	h := r.Header.Get("Proxy-Authorization")
	raw, ok := strings.CutPrefix(h, "Basic ")
	if !ok {
		return false
	}
	dec, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return false
	}
	user, pass, _ := strings.Cut(string(dec), ":")
	want := agentd.ProxyPassword(secret)
	return user == "agent" && subtle.ConstantTimeCompare([]byte(pass), []byte(want)) == 1
}

func (p *EgressProxy) check(ctx context.Context, host string) (netip.Addr, string) {
	if _, err := netip.ParseAddr(host); err == nil || host == "" {
		return netip.Addr{}, "addresses are not allowed, only host names"
	}
	st, err := p.S.Settings(ctx)
	if err != nil {
		return netip.Addr{}, "settings unavailable"
	}
	p.S.mu.Lock()
	installing, signingIn := p.S.installingNow(), p.S.signingInNow()
	p.S.mu.Unlock()
	if !Matches(Allowlist(st, installing, signingIn), host) {
		return netip.Addr{}, host + " is not on the agent's egress allowlist"
	}
	res := p.Resolver
	if res == nil {
		res = net.DefaultResolver
	}
	addrs, err := res.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return netip.Addr{}, "can't resolve " + host
	}
	for _, a := range addrs {
		if !Public(a) {
			return netip.Addr{}, host + " resolves to a private address"
		}
	}
	return addrs[0], ""
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Public says whether a is a global unicast address outside private,
// shared and documentation ranges.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a) && !a.IsLinkLocalUnicast() && !a.IsLoopback()
}

func (s *Service) hit(host string, allowed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opts.Now().UTC()
	h := AgentHost{Host: host, Allowed: allowed, Count: 1, Last: now}
	if j := s.running; j != nil {
		h.Task = j.task.ID
		key := host
		if !allowed {
			key = "!" + host
		}
		if prev := j.hosts[key]; prev != nil {
			prev.Count++
			prev.Last = now
		} else {
			hc := h
			hc.Task = ""
			j.hosts[key] = &hc
		}
	}
	if i := slices.IndexFunc(s.hosts, func(o AgentHost) bool { return o.Host == host && o.Allowed == allowed }); i >= 0 {
		h.Count = s.hosts[i].Count + 1
		s.hosts = slices.Delete(s.hosts, i, i+1)
	}
	s.hosts = append([]AgentHost{h}, s.hosts...)
	if len(s.hosts) > maxHosts {
		s.hosts = s.hosts[:maxHosts]
	}
}
