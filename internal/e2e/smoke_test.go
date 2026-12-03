//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Mode      string    `json:"mode"`
	State     string    `json:"state"`
	Reason    string    `json:"reason"`
	AgentPath string    `json:"agentPath"`
	CreatedAt time.Time `json:"createdAt"`
	Asleep    bool      `json:"asleep"`
}

type client struct {
	t        *testing.T
	base     string
	http     *http.Client
	password string
	timeout  time.Duration
	docker   []string
}

func (c *client) call(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

func (c *client) do(ctx context.Context, method, path string, body, out any) {
	c.t.Helper()
	code, raw, err := c.call(ctx, method, path, body)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	if code >= 300 {
		c.t.Fatalf("%s %s: %d %s", method, path, code, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
}

func (c *client) signIn(ctx context.Context) {
	c.t.Helper()
	var auth struct {
		SetupRequired bool `json:"setupRequired"`
	}
	c.do(ctx, http.MethodGet, "/api/v1/auth", nil, &auth)
	if auth.SetupRequired {
		token := os.Getenv("MOLO_E2E_SETUP_TOKEN")
		if token == "" {
			c.t.Fatal("the server needs setup: set MOLO_E2E_SETUP_TOKEN to the token from the setup link")
		}
		c.do(ctx, http.MethodPost, "/api/v1/auth/setup", map[string]string{"token": token, "password": c.password}, nil)
		return
	}
	c.do(ctx, http.MethodPost, "/api/v1/auth/login", map[string]string{"password": c.password}, nil)
}

func (c *client) create(ctx context.Context, mode string) device {
	c.t.Helper()
	var d device
	c.do(ctx, http.MethodPost, "/api/v1/devices", map[string]string{"name": "e2e-" + mode + "-" + time.Now().UTC().Format("150405"), "mode": mode}, &d)
	c.t.Logf("created %s %s (%s)", mode, d.ID, d.State)
	c.t.Cleanup(func() {
		code, raw, err := c.call(context.Background(), http.MethodDelete, "/api/v1/devices/"+d.ID, nil)
		if err != nil || code >= 300 && code != http.StatusNotFound {
			c.t.Errorf("delete %s: %d %s %v", d.ID, code, raw, err)
		}
	})
	return d
}

func (c *client) power(ctx context.Context, id, op string, want ...string) device {
	c.t.Helper()
	var d device
	c.do(ctx, http.MethodPost, "/api/v1/devices/"+id+"/"+op, nil, &d)
	if !slices.Contains(want, d.State) {
		c.t.Fatalf("%s %s answered %s, want one of %v", op, id, d.State, want)
	}
	return d
}

func (c *client) get(ctx context.Context, id string) device {
	c.t.Helper()
	var d device
	c.do(ctx, http.MethodGet, "/api/v1/devices/"+id, nil, &d)
	return d
}

func (c *client) waitState(ctx context.Context, id, want string) (device, time.Duration) {
	c.t.Helper()
	start := time.Now()
	var (
		d    device
		code int
		raw  []byte
		err  error
	)
	for {
		code, raw, err = c.call(ctx, http.MethodGet, "/api/v1/devices/"+id, nil)
		if err == nil && code == http.StatusOK {
			if err := json.Unmarshal(raw, &d); err != nil {
				c.t.Fatalf("device %s: %v: %s", id, err, raw)
			}
			if d.State == want {
				return d, time.Since(start).Round(100 * time.Millisecond)
			}
			if d.State == "failed" {
				c.t.Fatalf("device %s failed while waiting for %s: %s", id, want, d.Reason)
			}
		}
		if time.Since(start) > c.timeout {
			c.t.Fatalf("device %s is %q after %s, want %s (last: %d %s %v)", id, d.State, c.timeout, want, code, raw, err)
		}
		time.Sleep(time.Second)
	}
}

func (c *client) agentStatus(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/d/"+id+"/agent/v1/status", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("%s: %s", resp.Status, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		return "", fmt.Errorf("got %s instead of an event stream", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			data = strings.TrimSpace(data)
			if !json.Valid([]byte(data)) {
				return "", fmt.Errorf("status event is not JSON: %.200s", data)
			}
			return data, nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no status event")
}

func (c *client) screen(ctx context.Context, id string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ws, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(c.base, "http")+"/d/"+id+"/agent/display/scrcpy", &websocket.DialOptions{HTTPClient: c.http})
	if err != nil {
		if resp != nil {
			return 0, fmt.Errorf("%s: %w", resp.Status, err)
		}
		return 0, err
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(16 << 20)
	typ, data, err := ws.Read(ctx)
	if err != nil {
		return 0, err
	}
	if typ != websocket.MessageBinary || len(data) == 0 {
		return 0, fmt.Errorf("first message is %v with %d bytes, want binary scrcpy data", typ, len(data))
	}
	return len(data), nil
}

func (c *client) dockerCmd(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.docker[0], append(slices.Clone(c.docker[1:]), args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", strings.Join(c.docker, " "), strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func (c *client) android(ctx context.Context, id, script string) string {
	c.t.Helper()
	ids, err := c.dockerCmd(ctx, "ps", "-q", "--filter", "label=holtdroid.device="+id, "--filter", "label=holtdroid.role=android")
	if err != nil {
		c.t.Fatal(err)
	}
	if ids == "" || strings.Contains(ids, "\n") {
		c.t.Fatalf("want one android container of device %s, got %q", id, ids)
	}
	out, err := c.dockerCmd(ctx, "exec", ids, "sh", "-c", script)
	if err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c *client) waitServer(ctx context.Context) {
	c.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if code, _, err := c.call(ctx, http.MethodGet, "/api/v1/server", nil); err == nil && code == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatal("the server didn't come back after a restart")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func newClient(t *testing.T) *client {
	t.Helper()
	base := cmp.Or(os.Getenv("MOLO_E2E_URL"), "http://127.0.0.1:18080")
	timeout := 5 * time.Minute
	if v, err := time.ParseDuration(os.Getenv("MOLO_E2E_TIMEOUT")); err == nil {
		timeout = v
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{
		t:        t,
		base:     strings.TrimSuffix(base, "/"),
		http:     &http.Client{Jar: jar},
		password: cmp.Or(os.Getenv("MOLO_E2E_PASSWORD"), "molo-e2e-password"),
		timeout:  timeout,
		docker:   strings.Fields(os.Getenv("MOLO_E2E_DOCKER")),
	}
	var srv map[string]any
	c.do(t.Context(), http.MethodGet, "/api/v1/server", nil, &srv)
	t.Logf("server: %v", srv)
	c.signIn(t.Context())
	return c
}

func TestSmoke(t *testing.T) {
	c := newClient(t)
	ctx := t.Context()

	d := c.create(ctx, "on-demand")
	if d.State != "stopped" || d.AgentPath != "/d/"+d.ID+"/agent" {
		t.Fatalf("new on-demand device: %+v", d)
	}
	c.power(ctx, d.ID, "wake", "starting")
	_, took := c.waitState(ctx, d.ID, "running")
	t.Logf("running after %s", took)

	t.Run("agent", func(t *testing.T) {
		if status, err := c.agentStatus(ctx, d.ID); err != nil {
			t.Errorf("SSE /v1/status: %v", err)
		} else {
			t.Logf("status: %.200s", status)
		}
		if n, err := c.screen(ctx, d.ID); err != nil {
			t.Errorf("WebSocket /display/scrcpy: %v", err)
		} else {
			t.Logf("scrcpy: first message %d bytes", n)
		}
		for _, p := range []struct{ method, path string }{
			{http.MethodPost, "/v1/adb/run"},
			{http.MethodGet, "/v1/adb/run"},
			{http.MethodGet, "/v1/devtools/targets"},
		} {
			code, raw, err := c.call(ctx, p.method, "/d/"+d.ID+"/agent"+p.path, nil)
			if err != nil || code != http.StatusForbidden {
				t.Errorf("%s %s: %d %.200s %v, want 403", p.method, p.path, code, raw, err)
			}
		}
	})

	marker := ""
	if len(c.docker) == 0 {
		t.Log("persistence skipped: set MOLO_E2E_DOCKER to a docker command for the devices' host")
	} else {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		marker = hex.EncodeToString(b)
		c.android(ctx, d.ID, "echo "+marker+" > /data/local/tmp/molo-e2e-marker && sync")
	}

	c.power(ctx, d.ID, "sleep", "stopped", "stopping")
	c.waitState(ctx, d.ID, "stopped")
	t.Log("stopped")

	c.power(ctx, d.ID, "wake", "starting")
	again, took := c.waitState(ctx, d.ID, "running")
	t.Logf("running again after %s", took)
	if again.ID != d.ID || again.Name != d.Name || !again.CreatedAt.Equal(d.CreatedAt) {
		t.Fatalf("after sleep and wake got %+v, want the same device as %+v", again, d)
	}
	var list []device
	c.do(ctx, http.MethodGet, "/api/v1/devices", nil, &list)
	if n := len(slices.DeleteFunc(list, func(x device) bool { return x.ID != d.ID })); n != 1 {
		t.Fatalf("device %s listed %d times", d.ID, n)
	}
	if marker != "" {
		if got := c.android(ctx, d.ID, "cat /data/local/tmp/molo-e2e-marker"); got != marker {
			t.Fatalf("/data marker after sleep and wake = %q, want %q", got, marker)
		}
		t.Log("/data survived sleep and wake")
		c.snapshotRoundTrip(ctx, d.ID, marker)
	}
	c.do(ctx, http.MethodDelete, "/api/v1/devices/"+d.ID, nil, nil)
	if code, _, _ := c.call(ctx, http.MethodGet, "/api/v1/devices/"+d.ID, nil); code != http.StatusNotFound {
		t.Fatalf("deleted device answers %d, want 404", code)
	}

	a := c.create(ctx, "always-on")
	if a.State != "starting" && a.State != "running" {
		t.Fatalf("new always-on device is %s, want starting", a.State)
	}
	_, took = c.waitState(ctx, a.ID, "running")
	t.Logf("always-on running after %s", took)
	if len(c.docker) == 0 {
		t.Log("reconcile skipped: set MOLO_E2E_DOCKER")
		return
	}
	c.power(ctx, a.ID, "sleep", "stopped", "stopping")
	c.waitState(ctx, a.ID, "stopped")
	server := cmp.Or(os.Getenv("MOLO_E2E_SERVER_CONTAINER"), "molo-e2e-server-1")
	if _, err := c.dockerCmd(ctx, "restart", server); err != nil {
		t.Fatal(err)
	}
	restarted := time.Now()
	c.waitServer(ctx)
	t.Logf("server back after %s", time.Since(restarted).Round(100*time.Millisecond))
	if code, _, _ := c.call(ctx, http.MethodGet, "/api/v1/devices", nil); code == http.StatusUnauthorized {
		c.signIn(ctx)
	}
	time.Sleep(5 * time.Second)
	if got := c.get(ctx, a.ID); got.State != "stopped" || !got.Asleep {
		t.Fatalf("always-on device the owner put to sleep is %s (asleep %v) after a server restart, want stopped and asleep", got.State, got.Asleep)
	}
	t.Log("always-on device the owner put to sleep stays asleep after a server restart")
	c.power(ctx, a.ID, "wake", "starting", "running")
	c.waitState(ctx, a.ID, "running")
	ids, err := c.dockerCmd(ctx, "ps", "-q", "--filter", "label=holtdroid.device="+a.ID, "--filter", "label=holtdroid.role=android")
	if err != nil || ids == "" {
		t.Fatalf("android container of %s: %q %v", a.ID, ids, err)
	}
	if _, err := c.dockerCmd(ctx, "kill", ids); err != nil {
		t.Fatal(err)
	}
	killed := time.Now()
	for d := c.get(ctx, a.ID); d.State != "running"; d = c.get(ctx, a.ID) {
		if time.Since(killed) > c.timeout {
			t.Fatalf("always-on device is %s (%s) %s after its android container was killed, want running", d.State, d.Reason, c.timeout)
		}
		time.Sleep(time.Second)
	}
	t.Logf("always-on running again %s after its android container was killed", time.Since(killed).Round(100*time.Millisecond))
}

func (c *client) snapshotRoundTrip(ctx context.Context, id, marker string) {
	c.t.Helper()
	const after = "/data/local/tmp/molo-e2e-after-snapshot"
	base := "/api/v1/devices/" + id + "/snapshots"
	if code, raw, _ := c.call(ctx, http.MethodPost, base, map[string]any{"label": "e2e"}); code != http.StatusConflict {
		c.t.Fatalf("snapshot of a running device answered %d %s, want 409", code, raw)
	}
	c.power(ctx, id, "sleep", "stopped", "stopping")
	c.waitState(ctx, id, "stopped")
	var snap struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	started := time.Now()
	c.do(ctx, http.MethodPost, base, map[string]any{"label": "e2e"}, &snap)
	c.t.Logf("snapshot %s after %s", snap.ID, time.Since(started).Round(100*time.Millisecond))
	if snap.ID == "" || snap.Label != "e2e" {
		c.t.Fatalf("snapshot = %+v", snap)
	}
	c.power(ctx, id, "wake", "starting")
	c.waitState(ctx, id, "running")
	c.android(ctx, id, "echo changed > "+after+" && sync")
	c.power(ctx, id, "sleep", "stopped", "stopping")
	c.waitState(ctx, id, "stopped")
	c.signIn(ctx)
	started = time.Now()
	c.do(ctx, http.MethodPost, base+"/"+snap.ID+"/restore", nil, nil)
	c.t.Logf("restored after %s", time.Since(started).Round(100*time.Millisecond))
	c.power(ctx, id, "wake", "starting")
	c.waitState(ctx, id, "running")
	if got := c.android(ctx, id, "cat /data/local/tmp/molo-e2e-marker; test -e "+after+" && echo present || echo gone"); got != marker+"\ngone" {
		c.t.Fatalf("/data after the restore = %q, want the marker and no %s", got, after)
	}
	c.do(ctx, http.MethodDelete, base+"/"+snap.ID, nil, nil)
	c.t.Log("/data came back from the snapshot")
}
