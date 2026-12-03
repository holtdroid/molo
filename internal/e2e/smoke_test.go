//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"
)

type device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Mode      string    `json:"mode"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func (c *client) do(ctx context.Context, method, path string, body, out any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		c.t.Fatalf("%s %s: %s %s", method, path, resp.Status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
}

func (c *client) waitState(ctx context.Context, id, want string, timeout time.Duration) device {
	c.t.Helper()
	deadline := time.Now().Add(timeout)
	var d device
	for {
		c.do(ctx, http.MethodGet, "/api/v1/devices/"+id, nil, &d)
		if d.State == want {
			return d
		}
		if d.State == "failed" {
			c.t.Fatalf("device %s failed while waiting for %s", id, want)
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("device %s is %s after %s, want %s", id, d.State, timeout, want)
		}
		time.Sleep(3 * time.Second)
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
		return "", fmt.Errorf("got %s instead of an event stream: no agent proxy on this server", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
			if !json.Valid([]byte(strings.TrimSpace(data))) {
				return "", fmt.Errorf("status event is not JSON: %s", data)
			}
			return strings.TrimSpace(data), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no status event")
}

func TestSmoke(t *testing.T) {
	base := cmp.Or(os.Getenv("MOLO_E2E_URL"), "http://127.0.0.1:18080")
	password := cmp.Or(os.Getenv("MOLO_E2E_PASSWORD"), "molo-e2e-password")
	timeout := 5 * time.Minute
	if v, err := time.ParseDuration(os.Getenv("MOLO_E2E_TIMEOUT")); err == nil {
		timeout = v
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, base: strings.TrimSuffix(base, "/"), http: &http.Client{Jar: jar}}
	ctx := t.Context()

	var srv map[string]any
	c.do(ctx, http.MethodGet, "/api/v1/server", nil, &srv)
	t.Logf("server: %v", srv)

	var auth struct {
		SetupRequired bool `json:"setupRequired"`
	}
	c.do(ctx, http.MethodGet, "/api/v1/auth", nil, &auth)
	if auth.SetupRequired {
		token := os.Getenv("MOLO_E2E_SETUP_TOKEN")
		if token == "" {
			t.Fatal("the server needs setup: set MOLO_E2E_SETUP_TOKEN to the token from the setup link")
		}
		c.do(ctx, http.MethodPost, "/api/v1/auth/setup", map[string]string{"token": token, "password": password}, nil)
	} else {
		c.do(ctx, http.MethodPost, "/api/v1/auth/login", map[string]string{"password": password}, nil)
	}

	var created device
	c.do(ctx, http.MethodPost, "/api/v1/devices", map[string]string{"name": "e2e-" + time.Now().UTC().Format("150405"), "mode": "on-demand"}, &created)
	t.Logf("created %s (%s)", created.ID, created.State)
	t.Cleanup(func() {
		c.do(context.Background(), http.MethodDelete, "/api/v1/devices/"+created.ID, nil, nil)
	})

	c.do(ctx, http.MethodPost, "/api/v1/devices/"+created.ID+"/wake", nil, nil)
	start := time.Now()
	c.waitState(ctx, created.ID, "running", timeout)
	t.Logf("running after %s", time.Since(start).Round(time.Second))

	if os.Getenv("MOLO_E2E_SKIP_AGENT") != "" {
		t.Log("agent status skipped: MOLO_E2E_SKIP_AGENT")
	} else if status, err := c.agentStatus(ctx, created.ID); err != nil {
		t.Errorf("agent status through /d/%s/agent/v1/status: %v", created.ID, err)
	} else {
		t.Logf("agent status: %.200s", status)
	}

	c.do(ctx, http.MethodPost, "/api/v1/devices/"+created.ID+"/sleep", nil, nil)
	c.waitState(ctx, created.ID, "stopped", timeout)
	t.Log("stopped")

	c.do(ctx, http.MethodPost, "/api/v1/devices/"+created.ID+"/wake", nil, nil)
	start = time.Now()
	again := c.waitState(ctx, created.ID, "running", timeout)
	t.Logf("running again after %s", time.Since(start).Round(time.Second))
	if again.ID != created.ID || again.Name != created.Name || !again.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("after a restart got %+v, want the same device as %+v", again, created)
	}
	var list []device
	c.do(ctx, http.MethodGet, "/api/v1/devices", nil, &list)
	n := 0
	for _, d := range list {
		if d.ID == created.ID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("device %s listed %d times: %+v", created.ID, n, list)
	}
}
