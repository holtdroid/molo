package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
)

type fakeAgent struct {
	files map[string][]byte
	paths string
	chunk int
	pulls atomic.Int32
	runs  atomic.Int32
	asked string
}

func (a *fakeAgent) serve(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/adb/run":
			a.runs.Add(1)
			var in contract.ADBRunRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			a.asked = in.Cmd
			_ = json.NewEncoder(w).Encode(contract.ADBRunResult{Output: a.paths})
		case ADBPath:
			a.pulls.Add(1)
			a.sync(t, w, r)
		default:
			http.NotFound(w, r)
		}
	}))
}

func (a *fakeAgent) sync(t *testing.T, w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(1 << 20)
	c := &adbConn{rw: websocket.NetConn(r.Context(), ws, websocket.MessageBinary)}
	if p, err := c.read(); err != nil || p.cmd != cmdCNXN {
		return
	}
	_ = c.write(packet{cmd: cmdCNXN, arg0: adbVersion, arg1: maxPayload, data: []byte("device::")})
	p, err := c.read()
	if err != nil || p.cmd != cmdOPEN || strings.TrimRight(string(p.data), "\x00") != "sync:" {
		t.Errorf("open %q, %v", p.data, err)
		return
	}
	local, remote := uint32(9), p.arg0
	_ = c.write(packet{cmd: cmdOKAY, arg0: local, arg1: remote})
	p, err = c.read()
	if err != nil || p.cmd != cmdWRTE || string(p.data[:4]) != "RECV" {
		t.Errorf("recv %+v, %v", p, err)
		return
	}
	_ = c.write(packet{cmd: cmdOKAY, arg0: local, arg1: remote})
	var stream bytes.Buffer
	data, ok := a.files[string(p.data[8:])]
	if !ok {
		stream.Write(syncRequest("FAIL", "No such file or directory"))
	} else {
		for len(data) > 0 {
			n := min(len(data), 1000)
			stream.Write(syncRequest("DATA", string(data[:n])))
			data = data[n:]
		}
		stream.Write(syncRequest("DONE", ""))
	}
	b := stream.Bytes()
	for len(b) > 0 {
		n := min(len(b), a.chunk)
		_ = c.write(packet{cmd: cmdWRTE, arg0: local, arg1: remote, data: b[:n]})
		if p, err := c.read(); err != nil || p.cmd != cmdOKAY {
			return
		}
		b = b[n:]
	}
	for {
		if _, err := c.read(); err != nil {
			return
		}
	}
}

func TestPull(t *testing.T) {
	build, err := os.ReadFile("testdata/vectoricon.apk")
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeAgent{files: map[string][]byte{"/data/app/x/base.apk": build}, chunk: 333}
	srv := a.serve(t)
	defer srv.Close()
	ctx := context.Background()
	var out bytes.Buffer
	n, err := Pull(ctx, srv.URL, nil, "/data/app/x/base.apk", 1<<30, &out)
	if err != nil || n != int64(len(build)) || !bytes.Equal(out.Bytes(), build) {
		t.Fatalf("pull = %d, %v", n, err)
	}
	if _, err := Pull(ctx, srv.URL, nil, "/data/app/x/base.apk", 100, &bytes.Buffer{}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	if _, err := Pull(ctx, srv.URL, nil, "/nope", 1<<30, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "No such file") {
		t.Fatalf("missing: %v", err)
	}
	if _, err := Pull(ctx, srv.URL, nil, "", 1, &bytes.Buffer{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty path: %v", err)
	}
}

func TestPathOf(t *testing.T) {
	tests := []struct {
		out, want, err string
	}{
		{"package:/data/app/~~a/com.x-1/split_config.arm64.apk\npackage:/data/app/~~a/com.x-1/base.apk\n", "/data/app/~~a/com.x-1/base.apk", ""},
		{"package:/system/app/X/X.apk\n", "/system/app/X/X.apk", ""},
		{"", "", "not installed"},
	}
	for _, tt := range tests {
		got, err := PathOf(context.Background(), fixed{res: contract.ADBRunResult{Output: tt.out}}, "com.example.x")
		if got != tt.want || (tt.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.err)) {
			t.Fatalf("%q: %q, %v", tt.out, got, err)
		}
	}
	if _, err := PathOf(context.Background(), fixed{}, "com.x; rm -rf /"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("injection: %v", err)
	}
}

type fixed struct{ res contract.ADBRunResult }

func (f fixed) ADBRun(context.Context, contract.ADBRunRequest) (contract.ADBRunResult, error) {
	return f.res, nil
}

type iconDevices struct {
	url  string
	list []devices.Device
}

func (d iconDevices) List(context.Context) ([]devices.Device, error) { return d.list, nil }
func (d iconDevices) AgentURL(_ context.Context, id string) (string, error) {
	if id != "d1" {
		return "", devices.ErrNotRunning
	}
	return d.url, nil
}

func TestIcons(t *testing.T) {
	build, err := os.ReadFile("testdata/vectoricon.apk")
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeAgent{files: map[string][]byte{"/data/app/v/base.apk": build}, paths: "package:/data/app/v/base.apk\n", chunk: 64 << 10}
	srv := a.serve(t)
	defer srv.Close()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	icons := &Icons{
		Devices: iconDevices{url: srv.URL, list: []devices.Device{
			{ID: "d0", State: devices.StateRunning, Asleep: true}, {ID: "d2", State: devices.StateStopped}, {ID: "d1", State: devices.StateRunning},
		}},
		DB: d, TempDir: t.TempDir(), Now: func() time.Time { return now },
	}
	ctx := context.Background()
	png, err := icons.AppIcon(ctx, "com.example.vectoricon")
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) || a.asked != "pm path com.example.vectoricon" {
		t.Fatalf("icon: %v, asked %q", err, a.asked)
	}
	if again, err := icons.AppIcon(ctx, "com.example.vectoricon"); err != nil || !bytes.Equal(again, png) || a.pulls.Load() != 1 {
		t.Fatalf("cached: %v, pulls %d", err, a.pulls.Load())
	}
	if _, err := icons.AppIcon(ctx, "com.example.other"); !errors.Is(err, ErrNoIcon) {
		t.Fatalf("other app: %v", err)
	}
	runs := a.runs.Load()
	if _, err := icons.AppIcon(ctx, "com.example.other"); !errors.Is(err, ErrNoIcon) || a.runs.Load() != runs {
		t.Fatalf("miss not remembered: %v, runs %d → %d", err, runs, a.runs.Load())
	}
	now = now.Add(8 * 24 * time.Hour)
	a.files = map[string][]byte{}
	if stale, err := icons.AppIcon(ctx, "com.example.vectoricon"); err != nil || !bytes.Equal(stale, png) || a.pulls.Load() != 3 {
		t.Fatalf("stale: %v, pulls %d", err, a.pulls.Load())
	}
	if _, err := icons.AppIcon(ctx, "not a package"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad package: %v", err)
	}
}

func TestIconsRendered(t *testing.T) {
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	asked := ""
	icons := &Icons{
		Devices: iconDevices{url: "http://agent.example.dev", list: []devices.Device{{ID: "d1", State: devices.StateRunning}}},
		DB:      d, TempDir: t.TempDir(),
		Rendered: func(_ context.Context, _ Runner, pkg string) ([]byte, string, error) {
			asked = pkg
			return []byte("\x89PNG drawn"), "Clock", nil
		},
	}
	ctx := context.Background()
	png, err := icons.AppIcon(ctx, "com.android.deskclock")
	if err != nil || string(png) != "\x89PNG drawn" || asked != "com.android.deskclock" {
		t.Fatalf("rendered icon = %q, %v, asked %q", png, err, asked)
	}
	if labels, err := icons.Labels(ctx); err != nil || labels["com.android.deskclock"] != "Clock" {
		t.Fatalf("labels = %v, %v", labels, err)
	}
}
