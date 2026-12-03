//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
)

const (
	testPackage = "com.example.moloe2e"
	testAPK     = "testdata/moloe2e.apk"
)

type installedApp struct {
	Package     string `json:"package"`
	Label       string `json:"label"`
	VersionName string `json:"versionName"`
	VersionCode int32  `json:"versionCode"`
}

type listedApp struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
}

func (c *client) install(ctx context.Context, id string, apk []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/devices/"+id+"/apps", bytes.NewReader(apk))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/vnd.android.package-archive")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

func (c *client) apps(ctx context.Context, id string) []listedApp {
	c.t.Helper()
	var list []listedApp
	c.do(ctx, http.MethodGet, "/api/v1/devices/"+id+"/apps", nil, &list)
	return list
}

func (c *client) in(t *testing.T) *client {
	sub := *c
	sub.t = t
	return &sub
}

func hasApp(list []listedApp, pkg string) bool {
	return slices.ContainsFunc(list, func(a listedApp) bool { return a.Package == pkg })
}

// holdStream opens an SSE request through the agent proxy and keeps it open
// until ctx ends; the returned channel gets the reason it ended early.
func (c *client) holdStream(ctx context.Context, id, path string) (<-chan error, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/d/"+id+"/agent"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", resp.Status, raw)
	}
	done := make(chan error, 1)
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
		}
		if ctx.Err() != nil {
			done <- nil
			return
		}
		done <- errors.Join(errors.New("the stream ended"), sc.Err())
	}()
	return done, nil
}

func TestAppsAndIdle(t *testing.T) {
	c := newClient(t)
	ctx := t.Context()
	apk, err := os.ReadFile(testAPK)
	if err != nil {
		t.Fatal(err)
	}

	d := c.create(ctx, "on-demand")
	c.power(ctx, d.ID, "wake", "starting")
	_, took := c.waitState(ctx, d.ID, "running")
	t.Logf("running after %s", took)

	t.Run("apps", func(t *testing.T) {
		c := c.in(t)
		if hasApp(c.apps(ctx, d.ID), testPackage) {
			t.Fatalf("%s is listed before it was installed", testPackage)
		}
		for i := range 2 {
			start := time.Now()
			code, raw, err := c.install(ctx, d.ID, apk)
			if err != nil || code != http.StatusCreated {
				t.Fatalf("install #%d: %d %.500s %v", i+1, code, raw, err)
			}
			var got installedApp
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("install #%d: %v: %.500s", i+1, err, raw)
			}
			if got.Package != testPackage || got.VersionCode != 1 || got.Label != "Molo e2e" {
				t.Fatalf("install #%d answered %+v", i+1, got)
			}
			t.Logf("install #%d: 201 in %s", i+1, time.Since(start).Round(10*time.Millisecond))
		}
		list := c.apps(ctx, d.ID)
		i := slices.IndexFunc(list, func(a listedApp) bool { return a.Package == testPackage })
		if i < 0 || list[i].VersionCode != 1 {
			t.Fatalf("apps after install: %+v, want %s with versionCode 1", list, testPackage)
		}
		for _, op := range []struct{ method, path string }{
			{http.MethodPost, "/launch"},
			{http.MethodPost, "/stop"},
			{http.MethodPost, "/launch"},
		} {
			code, raw, err := c.call(ctx, op.method, "/api/v1/devices/"+d.ID+"/apps/"+testPackage+op.path, nil)
			if err != nil || code != http.StatusNoContent {
				t.Fatalf("%s %s: %d %.500s %v", op.method, op.path, code, raw, err)
			}
		}
		if len(c.docker) > 0 {
			deadline := time.Now().Add(10 * time.Second)
			for {
				out := c.android(ctx, d.ID, "dumpsys activity activities | grep -c 'topResumedActivity=.*"+testPackage+"' || true")
				if out != "0" {
					t.Log("launched: the app's activity is on top")
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the app's activity isn't on top 10 s after launch")
				}
				time.Sleep(500 * time.Millisecond)
			}
		}
		c.do(ctx, http.MethodDelete, "/api/v1/devices/"+d.ID+"/apps/"+testPackage, nil, nil)
		if hasApp(c.apps(ctx, d.ID), testPackage) {
			t.Fatalf("%s is still listed after uninstall", testPackage)
		}
		code, raw, _ := c.call(ctx, http.MethodDelete, "/api/v1/devices/"+d.ID+"/apps/"+testPackage, nil)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("uninstalling a removed app: %d %.300s, want 422", code, raw)
		}
	})

	t.Run("idle", func(t *testing.T) {
		c := c.in(t)
		var patched struct {
			IdleTimeout int64 `json:"idleTimeout"`
		}
		c.do(ctx, http.MethodPatch, "/api/v1/devices/"+d.ID, map[string]int64{"idleTimeout": 60}, &patched)
		if patched.IdleTimeout != 60 {
			t.Fatalf("PATCH idleTimeout answered %d, want 60", patched.IdleTimeout)
		}
		code, raw, _ := c.call(ctx, http.MethodPatch, "/api/v1/devices/"+d.ID, map[string]int64{"idleTimeout": 30})
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("PATCH idleTimeout 30: %d %.300s, want 422", code, raw)
		}

		held := 100 * time.Second
		hctx, release := context.WithCancel(ctx)
		ended, err := c.holdStream(hctx, d.ID, "/v1/status")
		if err != nil {
			release()
			t.Fatalf("SSE /v1/status: %v", err)
		}
		opened := time.Now()
		for time.Since(opened) < held {
			select {
			case err := <-ended:
				release()
				t.Fatalf("SSE through the proxy ended after %s: %v", time.Since(opened).Round(time.Second), err)
			case <-time.After(5 * time.Second):
			}
			if s := c.get(ctx, d.ID).State; s != "running" {
				release()
				t.Fatalf("device is %s %s into an open SSE stream, want running", s, time.Since(opened).Round(time.Second))
			}
		}
		release()
		<-ended
		closed := time.Now()
		t.Logf("an open SSE stream kept the device running for %s with a 60 s idle timeout", held)

		deadline := closed.Add(150 * time.Second)
		for {
			got := c.get(ctx, d.ID)
			if got.State == "stopped" {
				if got.Asleep {
					t.Fatal("idle sleep marked the device asleep, which is the owner's intent")
				}
				after := time.Since(closed).Round(time.Second)
				if after < 55*time.Second {
					t.Fatalf("device went to sleep %s after its last connection closed, before the 60 s timeout", after)
				}
				t.Logf("idle sleep: stopped %s after the stream closed", after)
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("device is still %s %s after its last connection closed, want stopped", got.State, time.Since(closed).Round(time.Second))
			}
			time.Sleep(2 * time.Second)
		}
		events, err := c.activity(ctx, d.ID, func(ev []map[string]any) bool {
			return slices.ContainsFunc(ev, func(e map[string]any) bool { return e["action"] == "idle-sleep" })
		})
		if err != nil {
			raw, _ := json.Marshal(events)
			t.Errorf("no idle-sleep event in the device's activity: %v: %.1000s", err, raw)
		}
	})

	t.Run("install wakes", func(t *testing.T) {
		c := c.in(t)
		if s := c.get(ctx, d.ID).State; s != "stopped" {
			t.Skipf("device is %s, want stopped", s)
		}
		start := time.Now()
		code, raw, err := c.install(ctx, d.ID, apk)
		if err != nil || code != http.StatusCreated {
			t.Fatalf("install on a sleeping device: %d %.500s %v", code, raw, err)
		}
		t.Logf("install on a sleeping device: 201 in %s", time.Since(start).Round(100*time.Millisecond))
		if !hasApp(c.apps(ctx, d.ID), testPackage) {
			t.Fatalf("%s isn't listed after installing on a sleeping device", testPackage)
		}
		c.do(ctx, http.MethodDelete, "/api/v1/devices/"+d.ID+"/apps/"+testPackage, nil, nil)
	})
}
