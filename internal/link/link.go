// Package link talks to the molo-link sidecar over its unix socket: dial and
// listen for streams to other nodes, push the trusted peers, read status.
package link

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	ALPNHTTP = "molo/http/1"
	maxLine  = 1024
)

type Client struct {
	Socket string
}

type Peer struct {
	ID    string
	Addrs []string
}

type PeerStatus struct {
	ID     string  `json:"id"`
	ALPN   string  `json:"alpn"`
	Path   string  `json:"path"`
	Remote string  `json:"remote,omitempty"`
	RTTMs  float64 `json:"rttMs,omitempty"`
}

type Status struct {
	ID    string       `json:"id"`
	Addrs []string     `json:"addrs"`
	Relay string       `json:"relay,omitempty"`
	Peers []PeerStatus `json:"peers"`
}

type Conn struct {
	net.Conn
	Peer   string
	Target string
}

func token(s string) error {
	if s == "" || len(s) > 255 || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return fmt.Errorf("link: bad token %q", s)
	}
	return nil
}

func (c *Client) open(ctx context.Context, line string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := io.WriteString(conn, line+"\n"); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func readLine(r io.Reader) (string, error) {
	var buf []byte
	b := make([]byte, 1)
	for len(buf) < maxLine {
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(buf), nil
		}
		buf = append(buf, b[0])
	}
	return "", errors.New("link: line too long")
}

func reply(line string) error {
	if line == "OK" {
		return nil
	}
	if msg, ok := strings.CutPrefix(line, "ERR "); ok {
		return fmt.Errorf("link: %s", msg)
	}
	return fmt.Errorf("link: unexpected reply %q", line)
}

func (c *Client) command(ctx context.Context, line string) (string, error) {
	conn, err := c.open(ctx, line)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	raw, err := io.ReadAll(io.LimitReader(conn, 1<<20))
	if err != nil {
		return "", err
	}
	out := strings.TrimSuffix(string(raw), "\n")
	if strings.HasPrefix(out, "ERR ") {
		return "", reply(out)
	}
	return out, nil
}

func (c *Client) Trust(ctx context.Context, peers []Peer) error {
	var b strings.Builder
	b.WriteString("TRUST")
	for _, p := range peers {
		if err := token(p.ID); err != nil {
			return err
		}
		b.WriteString(" " + p.ID)
		for _, a := range p.Addrs {
			if err := token(a); err != nil || strings.Contains(a, ",") {
				return fmt.Errorf("link: bad address %q", a)
			}
			b.WriteString("," + a)
		}
	}
	out, err := c.command(ctx, b.String())
	if err != nil {
		return err
	}
	return reply(out)
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	out, err := c.command(ctx, "STATUS")
	if err != nil {
		return s, err
	}
	err = json.Unmarshal([]byte(out), &s)
	return s, err
}

func (c *Client) Dial(ctx context.Context, peer, alpn, target string) (net.Conn, error) {
	line := "DIAL " + peer + " " + alpn
	for _, t := range []string{peer, alpn} {
		if err := token(t); err != nil {
			return nil, err
		}
	}
	if target != "" {
		if err := token(target); err != nil {
			return nil, err
		}
		line += " " + target
	}
	conn, err := c.open(ctx, line)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	r, err := readLine(conn)
	if !stop() {
		_ = conn.Close()
		return nil, ctx.Err()
	}
	if err == nil {
		err = reply(r)
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// Transport sends HTTP to peer over molo/http/1. Hosts ending in .link reach
// the peer's own listener; any other host:port is passed as the stream target.
func (c *Client) Transport(peer string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			target := addr
			if host, _, err := net.SplitHostPort(addr); err == nil && strings.HasSuffix(host, ".link") {
				target = ""
			}
			return c.Dial(ctx, peer, ALPNHTTP, target)
		},
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
}

type Listener struct {
	ln   net.Listener
	ctl  net.Conn
	path string
}

func (c *Client) Listen(ctx context.Context, alpn, path string) (*Listener, error) {
	if err := token(alpn); err != nil {
		return nil, err
	}
	if err := token(path); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	ctl, err := c.open(ctx, "LISTEN "+alpn+" "+path)
	if err == nil {
		stop := context.AfterFunc(ctx, func() { _ = ctl.SetDeadline(time.Now()) })
		var r string
		r, err = readLine(ctl)
		stop()
		if err == nil {
			err = reply(r)
		}
		if err != nil {
			_ = ctl.Close()
		}
	}
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	l := &Listener{ln: ln, ctl: ctl, path: path}
	go func() {
		_, _ = io.Copy(io.Discard, ctl)
		_ = ln.Close()
	}()
	return l, nil
}

func (l *Listener) Accept() (net.Conn, error) {
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return nil, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		header, err := readLine(conn)
		_ = conn.SetReadDeadline(time.Time{})
		peer, target, ok := strings.Cut(header, " ")
		if err != nil || !ok || token(peer) != nil || token(target) != nil {
			_ = conn.Close()
			continue
		}
		if target == "-" {
			target = ""
		}
		return &Conn{Conn: conn, Peer: peer, Target: target}, nil
	}
}

func (l *Listener) Close() error {
	_ = l.ctl.Close()
	err := l.ln.Close()
	_ = os.Remove(l.path)
	return err
}

func (l *Listener) Addr() net.Addr { return l.ln.Addr() }
