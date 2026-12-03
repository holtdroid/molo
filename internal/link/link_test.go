package link

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type targetKey struct{}

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ml")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func serveHTTP(t *testing.T, ln net.Listener, h http.Handler) {
	t.Helper()
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if lc, ok := c.(*Conn); ok {
				return context.WithValue(ctx, targetKey{}, lc.Peer+" "+lc.Target)
			}
			return ctx
		},
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
}

func echoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, _ := r.Context().Value(targetKey{}).(string)
		_, _ = io.WriteString(w, r.Method+" "+r.Host+r.URL.Path+" "+v)
	})
}

type fakeSidecar struct {
	mu        sync.Mutex
	id        string
	trusted   []string
	listeners map[string]string
}

func startFake(t *testing.T) *Client {
	t.Helper()
	dir := shortDir(t)
	sock := filepath.Join(dir, "link.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &fakeSidecar{id: "self", listeners: map[string]string{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.handle(c)
		}
	}()
	return &Client{Socket: sock}
}

func (f *fakeSidecar) handle(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	line, err := r.ReadString('\n')
	if err != nil {
		return
	}
	w := strings.Fields(line)
	f.mu.Lock()
	switch {
	case w[0] == "TRUST":
		f.trusted = w[1:]
		f.mu.Unlock()
		_, _ = io.WriteString(c, "OK\n")
	case w[0] == "STATUS":
		peers := []PeerStatus{}
		for _, p := range f.trusted {
			peers = append(peers, PeerStatus{ID: strings.Split(p, ",")[0], Path: "direct"})
		}
		raw, _ := json.Marshal(Status{ID: f.id, Peers: peers})
		f.mu.Unlock()
		_, _ = c.Write(append(raw, '\n'))
	case w[0] == "LISTEN" && len(w) == 3:
		f.listeners[w[1]] = w[2]
		f.mu.Unlock()
		_, _ = io.WriteString(c, "OK\n")
		_, _ = io.Copy(io.Discard, r)
	case w[0] == "DIAL" && len(w) >= 3:
		path, ok := f.listeners[w[2]]
		f.mu.Unlock()
		target := "-"
		if len(w) == 4 {
			target = w[3]
		}
		if !ok || w[1] != f.id {
			_, _ = io.WriteString(c, "ERR untrusted peer\n")
			return
		}
		up, err := net.Dial("unix", path)
		if err != nil {
			_, _ = io.WriteString(c, "ERR "+err.Error()+"\n")
			return
		}
		defer func() { _ = up.Close() }()
		_, _ = io.WriteString(up, f.id+" "+target+"\n")
		_, _ = io.WriteString(c, "OK\n")
		go func() { _, _ = io.Copy(up, r) }()
		_, _ = io.Copy(c, up)
	default:
		f.mu.Unlock()
		_, _ = io.WriteString(c, "ERR unknown command\n")
	}
}

func TestClientOverFakeSidecar(t *testing.T) {
	ctx := t.Context()
	c := startFake(t)
	if err := c.Trust(ctx, []Peer{{ID: "peer1", Addrs: []string{"127.0.0.1:1"}}}); err != nil {
		t.Fatal(err)
	}
	st, err := c.Status(ctx)
	if err != nil || st.ID != "self" || len(st.Peers) != 1 || st.Peers[0].ID != "peer1" {
		t.Fatalf("status %+v, %v", st, err)
	}

	ln, err := c.Listen(ctx, ALPNHTTP, filepath.Join(shortDir(t), "http.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	serveHTTP(t, ln, echoHandler())

	hc := &http.Client{Transport: c.Transport("self"), Timeout: 5 * time.Second}
	for _, tt := range []struct{ url, want string }{
		{"http://node-self.link/v1/capacity", "GET node-self.link/v1/capacity self "},
		{"http://10.1.2.3:9000/agent", "GET 10.1.2.3:9000/agent self 10.1.2.3:9000"},
	} {
		resp, err := hc.Get(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != tt.want {
			t.Fatalf("%s: %q, want %q", tt.url, body, tt.want)
		}
	}

	if _, err := c.Dial(ctx, "other", ALPNHTTP, ""); err == nil || err.Error() != "link: untrusted peer" {
		t.Fatalf("dial other: %v", err)
	}
}

func TestBadTokensNeverReachTheSocket(t *testing.T) {
	c := &Client{Socket: "/nonexistent/link.sock"}
	ctx := t.Context()
	for _, err := range []error{
		c.Trust(ctx, []Peer{{ID: "a b"}}),
		c.Trust(ctx, []Peer{{ID: "a", Addrs: []string{"x,y"}}}),
		func() error { _, err := c.Dial(ctx, "a\nSTATUS", ALPNHTTP, ""); return err }(),
		func() error { _, err := c.Dial(ctx, "a", ALPNHTTP, "t t"); return err }(),
	} {
		if err == nil || !strings.HasPrefix(err.Error(), "link: bad") {
			t.Fatalf("err = %v", err)
		}
	}
}

func TestDialHonoursContext(t *testing.T) {
	dir := shortDir(t)
	sock := filepath.Join(dir, "link.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = (&Client{Socket: sock}).Dial(ctx, "peer", ALPNHTTP, "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}
