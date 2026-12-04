package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/config"
)

// AgentImage is the molo-agent image of a Molo version.
func AgentImage(version string) string {
	if version == "" || version == "dev" {
		version = "latest"
	}
	return "ghcr.io/holtdroid/molo-agent:" + strings.TrimPrefix(version, "v")
}

const (
	agentRole  = "molo.role"
	agentHome  = "/home/agent"
	agentUser  = "10001:10001"
	agentPids  = 512
	pullBudget = 10 * time.Minute
)

// DockerAPI is the few Docker Engine calls the agent route makes.
type DockerAPI interface {
	Do(ctx context.Context, method, path string, body any, out any) (int, error)
}

// Agent serves PUT, GET and DELETE /molo/v1/agent: the molo-agent container
// from cfg, never from what the server sends besides the daemon's secret.
type Agent struct {
	Cfg    config.ProviderAgent
	Docker DockerAPI
	Logger *slog.Logger
	mu     sync.Mutex
}

func (a *Agent) Register(mux *http.ServeMux) {
	mux.HandleFunc(agentd.ContainerPath, a.serve)
}

func (a *Agent) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ctx := r.Context()
	var (
		st  agentd.ContainerState
		err error
	)
	switch r.Method {
	case http.MethodGet:
		st, err = a.state(ctx)
	case http.MethodPut:
		var spec agentd.ContainerSpec
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&spec) != nil || len(spec.Secret) < 32 || len(spec.Secret) > 256 || strings.ContainsAny(spec.Secret, "\r\n\x00=") {
			writeJSON(w, http.StatusBadRequest, agentd.ErrorBody{Code: agentd.CodeInvalid, Message: "a secret of 32 to 256 characters"})
			return
		}
		st, err = a.up(ctx, spec.Secret)
	case http.MethodDelete:
		err = a.down(ctx)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		a.Logger.Warn("agent container", "method", r.Method, "err", err)
		writeJSON(w, http.StatusBadGateway, agentd.ErrorBody{Code: agentd.CodeFailed, Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type inspect struct {
	ID     string `json:"Id"`
	Image  string `json:"Image"`
	Config struct {
		Image string `json:"Image"`
	} `json:"Config"`
	State struct {
		Status    string `json:"Status"`
		Running   bool   `json:"Running"`
		OOMKilled bool   `json:"OOMKilled"`
		ExitCode  int    `json:"ExitCode"`
		Error     string `json:"Error"`
		StartedAt string `json:"StartedAt"`
	} `json:"State"`
}

func (a *Agent) state(ctx context.Context) (agentd.ContainerState, error) {
	var in inspect
	code, err := a.Docker.Do(ctx, http.MethodGet, "/containers/"+url.PathEscape(a.Cfg.Name)+"/json", nil, &in)
	if code == http.StatusNotFound {
		return agentd.ContainerState{MemoryMB: a.Cfg.MemoryMB}, nil
	}
	if err != nil {
		return agentd.ContainerState{}, err
	}
	st := agentd.ContainerState{
		Exists: true, Running: in.State.Running, Status: in.State.Status, Image: in.Config.Image, ImageID: in.Image,
		ExitCode: in.State.ExitCode, OOMKilled: in.State.OOMKilled, Error: in.State.Error, MemoryMB: a.Cfg.MemoryMB,
	}
	if t, err := time.Parse(time.RFC3339Nano, in.State.StartedAt); err == nil && t.Year() > 1 {
		st.StartedAt = &t
	}
	return st, nil
}

// Spec is the container's create body: non-root, no capabilities, a
// read-only root, one volume for the CLIs and their sign-ins, only the
// molo-agent network.
func (a *Agent) Spec(secret string) map[string]any {
	env := []string{
		"MOLO_AGENTD_SECRET=" + secret, "MOLO_AGENTD_LISTEN=" + agentd.DefaultListen, "HOME=" + agentHome, "TMPDIR=/tmp",
	}
	if a.Cfg.Proxy != "" {
		env = append(env, "MOLO_AGENTD_PROXY="+a.Cfg.Proxy)
	}
	if a.Cfg.Fake {
		env = append(env, "MOLO_AGENTD_FAKE=1")
	}
	mem := int64(cmp.Or(a.Cfg.MemoryMB, 1024)) << 20
	return map[string]any{
		"Image":  a.Cfg.Image,
		"User":   agentUser,
		"Env":    env,
		"Labels": map[string]string{agentRole: "agent"},
		"HostConfig": map[string]any{
			"NetworkMode":    a.Cfg.Network,
			"CapDrop":        []string{"ALL"},
			"SecurityOpt":    []string{"no-new-privileges"},
			"ReadonlyRootfs": true,
			"Tmpfs":          map[string]string{"/tmp": "rw,nosuid,nodev,size=512m"},
			"Mounts":         []map[string]any{{"Type": "volume", "Source": a.Cfg.Volume, "Target": agentHome}},
			"Memory":         mem,
			"MemorySwap":     mem,
			"NanoCpus":       int64(cmp.Or(a.Cfg.CPUs, 1) * 1e9),
			"PidsLimit":      agentPids,
			"RestartPolicy":  map[string]string{"Name": "unless-stopped"},
		},
		"NetworkingConfig": map[string]any{
			"EndpointsConfig": map[string]any{a.Cfg.Network: map[string]any{"Aliases": []string{"agent"}}},
		},
	}
}

func (a *Agent) up(ctx context.Context, secret string) (agentd.ContainerState, error) {
	if code, err := a.Docker.Do(ctx, http.MethodGet, "/networks/"+url.PathEscape(a.Cfg.Network), nil, nil); err != nil {
		if code == http.StatusNotFound {
			return agentd.ContainerState{}, fmt.Errorf("network %s does not exist: update deploy/compose.yaml, which creates it", a.Cfg.Network)
		}
		return agentd.ContainerState{}, err
	}
	if code, err := a.Docker.Do(ctx, http.MethodGet, "/volumes/"+url.PathEscape(a.Cfg.Volume), nil, nil); code == http.StatusNotFound {
		if _, err := a.Docker.Do(ctx, http.MethodPost, "/volumes/create", map[string]any{"Name": a.Cfg.Volume, "Labels": map[string]string{agentRole: "agent-home"}}, nil); err != nil {
			return agentd.ContainerState{}, err
		}
	} else if err != nil {
		return agentd.ContainerState{}, err
	}
	if code, _ := a.Docker.Do(ctx, http.MethodGet, "/images/"+a.Cfg.Image+"/json", nil, nil); code == http.StatusNotFound {
		pctx, cancel := context.WithTimeout(ctx, pullBudget)
		ref, tag := splitRef(a.Cfg.Image)
		_, err := a.Docker.Do(pctx, http.MethodPost, "/images/create?fromImage="+url.QueryEscape(ref)+"&tag="+url.QueryEscape(tag), nil, nil)
		cancel()
		if err != nil {
			return agentd.ContainerState{}, fmt.Errorf("pulling %s: %w", a.Cfg.Image, err)
		}
	}
	if err := a.down(ctx); err != nil {
		return agentd.ContainerState{}, err
	}
	var created struct {
		ID string `json:"Id"`
	}
	if _, err := a.Docker.Do(ctx, http.MethodPost, "/containers/create?name="+url.QueryEscape(a.Cfg.Name), a.Spec(secret), &created); err != nil {
		return agentd.ContainerState{}, fmt.Errorf("creating the agent container: %w", err)
	}
	if _, err := a.Docker.Do(ctx, http.MethodPost, "/containers/"+created.ID+"/start", nil, nil); err != nil {
		return agentd.ContainerState{}, fmt.Errorf("starting the agent container: %w", err)
	}
	a.Logger.Info("agent container started", "name", a.Cfg.Name, "image", a.Cfg.Image)
	return a.state(ctx)
}

func splitRef(image string) (string, string) {
	if i := strings.LastIndex(image, "@"); i > 0 {
		return image, ""
	}
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		return image[:i], image[i+1:]
	}
	return image, "latest"
}

func (a *Agent) down(ctx context.Context) error {
	code, err := a.Docker.Do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(a.Cfg.Name)+"?force=true", nil, nil)
	if code == http.StatusNotFound {
		return nil
	}
	if err == nil {
		a.Logger.Info("agent container removed", "name", a.Cfg.Name)
	}
	return err
}

// Engine is a minimal Docker Engine client over its Unix socket or TCP.
type Engine struct {
	base string
	hc   *http.Client
}

func NewEngine(host string) (*Engine, error) {
	host = cmp.Or(host, os.Getenv("DOCKER_HOST"), "unix:///var/run/docker.sock")
	u, err := url.Parse(host)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "unix":
		sock := u.Path
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}}
		return &Engine{base: "http://docker", hc: &http.Client{Transport: tr}}, nil
	case "tcp", "http":
		return &Engine{base: "http://" + u.Host, hc: &http.Client{}}, nil
	}
	return nil, fmt.Errorf("docker host %q: unix or tcp", host)
}

func (e *Engine) Do(ctx context.Context, method, path string, body any, out any) (int, error) {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, r)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &m)
		return resp.StatusCode, errors.New(cmp.Or(m.Message, resp.Status))
	}
	if out != nil {
		return resp.StatusCode, json.NewDecoder(resp.Body).Decode(out)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}
