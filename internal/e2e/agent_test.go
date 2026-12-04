//go:build e2e

package e2e

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type agentTask struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Mode   string `json:"mode"`
	Answer string `json:"answer"`
	Code   string `json:"code"`
	Error  string `json:"error"`
	Token  string `json:"token"`
}

type agentEvent struct {
	Type    string `json:"type"`
	Tool    string `json:"tool"`
	Text    string `json:"text"`
	IsError bool   `json:"isError"`
}

type agentBackend struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
}

type builtinToken struct {
	Kind string `json:"kind"`
	Task string `json:"task"`
}

type agentStatus struct {
	Settings  map[string]any `json:"settings"`
	Mode      string         `json:"mode"`
	Container *struct {
		Running  bool   `json:"running"`
		Error    string `json:"error"`
		MemoryMB int    `json:"memoryMb"`
	} `json:"container"`
	Daemon *struct {
		Backends []agentBackend `json:"backends"`
	} `json:"daemon"`
	DaemonError string `json:"daemonError"`
}

func (c *client) agentState(ctx context.Context) agentStatus {
	c.t.Helper()
	var st agentStatus
	c.do(ctx, http.MethodGet, "/api/v1/agent", nil, &st)
	return st
}

func (c *client) agentSet(ctx context.Context, change func(map[string]any)) agentStatus {
	c.t.Helper()
	st := c.agentState(ctx)
	change(st.Settings)
	var out agentStatus
	c.do(ctx, http.MethodPut, "/api/v1/agent", map[string]any{"settings": st.Settings}, &out)
	return out
}

func (c *client) agentAsk(ctx context.Context, body map[string]any) (agentTask, []agentEvent) {
	c.t.Helper()
	var task agentTask
	c.do(ctx, http.MethodPost, "/api/v1/agent/tasks", body, &task)
	deadline := time.Now().Add(c.timeout)
	for {
		var d struct {
			Task   agentTask    `json:"task"`
			Events []agentEvent `json:"events"`
		}
		c.do(ctx, http.MethodGet, "/api/v1/agent/tasks/"+task.ID, nil, &d)
		if d.Task.Status != "queued" && d.Task.Status != "running" {
			return d.Task, d.Events
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("agent task %s still %s", task.ID, d.Task.Status)
		}
		time.Sleep(time.Second)
	}
}

func TestBuiltinAgent(t *testing.T) {
	c := newClient(t)
	ctx := t.Context()
	name := cmp.Or(os.Getenv("MOLO_E2E_AGENT_CONTAINER"), "molo-e2e-agent")
	backend := cmp.Or(os.Getenv("MOLO_E2E_AGENT_BACKEND"), "fake")

	st := c.agentSet(ctx, func(s map[string]any) {
		s["enabled"] = true
		s["backend"] = backend
	})
	if st.Mode != "provider" {
		t.Fatalf("agent mode %q: the e2e stack runs it through molo provider", st.Mode)
	}
	t.Cleanup(func() {
		c.agentSet(context.Background(), func(s map[string]any) { s["enabled"] = false })
		if len(c.docker) > 0 {
			if out, _ := c.dockerCmd(context.Background(), "ps", "-aq", "--filter", "name=^"+name+"$"); out != "" {
				t.Errorf("agent container %s still exists after switching it off", name)
			}
		}
	})

	deadline := time.Now().Add(c.timeout)
	for {
		st = c.agentState(ctx)
		if st.Daemon != nil && slices.ContainsFunc(st.Daemon.Backends, func(b agentBackend) bool {
			return b.Name == backend && b.Installed
		}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("molo-agentd didn't answer: container %+v, daemon error %q", st.Container, st.DaemonError)
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("molo-agentd up, container %+v", st.Container)

	marker := "ping " + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Run("answer", func(t *testing.T) {
		task, events := c.agentAsk(ctx, map[string]any{"prompt": marker + " from molo e2e"})
		if task.Status != "ok" || task.Mode != "answer" || !strings.Contains(task.Answer, "ping") {
			t.Fatalf("answer task: %+v", task)
		}
		if !slices.ContainsFunc(events, func(e agentEvent) bool { return e.Type == "result" || e.Type == "text" }) {
			t.Fatalf("answer events: %+v", events)
		}
	})

	t.Run("act through MCP", func(t *testing.T) {
		d := c.create(ctx, "on-demand")
		task, events := c.agentAsk(ctx, map[string]any{"prompt": "look at the devices", "device": d.ID})
		if task.Status != "ok" || task.Mode != "act" {
			t.Fatalf("act task: %+v\n%+v", task, events)
		}
		if backend == "fake" && !strings.Contains(task.Answer, d.ID) {
			t.Fatalf("the fake agent's molo_look devices didn't list %s: %q", d.ID, task.Answer)
		}
		call := slices.IndexFunc(events, func(e agentEvent) bool { return e.Type == "tool_call" && strings.HasPrefix(e.Tool, "molo_") })
		result := slices.IndexFunc(events, func(e agentEvent) bool { return e.Type == "tool_result" && !e.IsError })
		if call < 0 || result < 0 {
			t.Fatalf("act events have no MCP call and result: %+v", events)
		}
		var toks []builtinToken
		c.do(ctx, http.MethodGet, "/api/v1/mcp/tokens", nil, &toks)
		if slices.ContainsFunc(toks, func(tk builtinToken) bool {
			return tk.Task == task.ID
		}) {
			t.Fatalf("the task's builtin token outlived it")
		}
	})

	t.Run("history", func(t *testing.T) {
		var page struct {
			Tasks []agentTask `json:"tasks"`
		}
		c.do(ctx, http.MethodGet, "/api/v1/agent/tasks?q="+url.QueryEscape(marker), nil, &page)
		if len(page.Tasks) != 1 {
			t.Fatalf("history search: %+v", page.Tasks)
		}
		c.do(ctx, http.MethodGet, "/api/v1/agent/tasks?q=molo_look", nil, &page)
		if len(page.Tasks) == 0 {
			t.Fatal("history search over tool calls found nothing")
		}
	})

	if len(c.docker) == 0 {
		t.Log("MOLO_E2E_DOCKER unset: container checks skipped")
		return
	}

	t.Run("container", func(t *testing.T) {
		out, err := c.dockerCmd(ctx, "inspect", "--format",
			`{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.CapDrop}} {{.HostConfig.SecurityOpt}} {{.HostConfig.PidsLimit}} {{.Config.User}} {{range $k, $v := .NetworkSettings.Networks}}{{$k}},{{end}} {{range .Mounts}}{{.Source}},{{end}}`, name)
		if err != nil {
			t.Fatal(err)
		}
		f := strings.Fields(out)
		if len(f) < 7 || f[0] != "true" || f[1] != "[ALL]" || !strings.Contains(f[2], "no-new-privileges") || f[3] == "0" || f[4] != "10001:10001" ||
			strings.Trim(f[5], ",") != name || strings.Contains(out, "docker.sock") {
			t.Fatalf("agent container hardening: %s", out)
		}
		if _, err := c.dockerCmd(ctx, "exec", name, "curl", "-sS", "-m", "8", "-o", "/dev/null", "https://example.com"); err == nil {
			t.Fatal("the agent container reached the internet without the proxy")
		}
		code, _ := c.dockerCmd(ctx, "exec", name, "sh", "-c", `curl -s -m 8 -o /dev/null -w '%{http_connect}' -x http://server:3128 https://example.com; true`)
		if code != "407" {
			t.Fatalf("the egress proxy without credentials answered %q, want 407", code)
		}
		mem, err := c.dockerCmd(ctx, "stats", "--no-stream", "--format", "{{.MemUsage}}", name)
		if err == nil {
			t.Logf("agent container memory idle after tasks: %s", mem)
		}
	})

	if backend != "fake" {
		task, events := c.agentAsk(ctx, map[string]any{"prompt": "Reply with the single word pong."})
		t.Logf("%s answered %+v (%d events)", backend, task, len(events))
		if task.Status != "ok" {
			t.Fatalf("%s task: %+v", backend, task)
		}
	}
}
