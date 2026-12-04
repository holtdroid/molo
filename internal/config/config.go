// Package config loads the server's configuration: defaults, an optional
// YAML file, then MOLO_* environment variables.
package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/secrets"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/v2"
)

const EnvPrefix = "MOLO_"

const (
	DatabaseMemory = "memory"
	DatabaseSQLite = "sqlite"

	IntegrationsOn  = "on"
	IntegrationsOff = "off"
)

type Config struct {
	Listen         string        `koanf:"listen"`
	PublicURL      string        `koanf:"publicurl"`
	SessionKey     string        `koanf:"sessionkey"`
	SessionTTL     time.Duration `koanf:"sessionttl"`
	Database       Database      `koanf:"database"`
	Identity       string        `koanf:"identity"`
	Integrations   string        `koanf:"integrations"`
	Hub            Endpoint      `koanf:"hub"`
	Relay          Endpoint      `koanf:"relay"`
	Secrets        Secrets       `koanf:"secrets"`
	Provider       Provider      `koanf:"provider"`
	Devices        Devices       `koanf:"devices"`
	Apps           Apps          `koanf:"apps"`
	TLS            TLS           `koanf:"tls"`
	TrustedProxies []string      `koanf:"trustedproxies"`
	Agent          Agent         `koanf:"agent"`
}

// Agent is how the server reaches the built-in agent: molo-agentd's URL,
// the MCP URL the agent calls back, the egress proxy's listen address, and
// the daemon's secret when the compose profile runs the container by hand.
type Agent struct {
	URL         string `koanf:"url"`
	MCPURL      string `koanf:"mcpurl"`
	ProxyListen string `koanf:"proxylisten"`
	Secret      string `koanf:"secret"`
	Fake        bool   `koanf:"fake"`
}

// ProviderAgent is the molo-agent container molo provider runs; the server
// can only switch it on and off.
type ProviderAgent struct {
	Image    string  `koanf:"image"`
	Name     string  `koanf:"name"`
	Network  string  `koanf:"network"`
	Volume   string  `koanf:"volume"`
	Proxy    string  `koanf:"proxy"`
	MemoryMB int     `koanf:"memorymb"`
	CPUs     float64 `koanf:"cpus"`
	Fake     bool    `koanf:"fake"`
}

type TLS struct {
	Listen   string   `koanf:"listen"`
	Autocert Autocert `koanf:"autocert"`
}

type Autocert struct {
	Domains      []string `koanf:"domains"`
	Email        string   `koanf:"email"`
	CacheDir     string   `koanf:"cachedir"`
	DirectoryURL string   `koanf:"directoryurl"`
}

type Devices struct {
	Android     string        `koanf:"android"`
	Screen      string        `koanf:"screen"`
	IdleTimeout time.Duration `koanf:"idletimeout"`
	MaxImportMB int64         `koanf:"maximportmb"`
	MoloHome    bool          `koanf:"molohome"`
}

type Apps struct {
	MaxUploadMB int64  `koanf:"maxuploadmb"`
	UploadDir   string `koanf:"uploaddir"`
}

// MaxSnapshotImport is devices.maxImportMb in bytes, 16 GiB when unset.
func (c Config) MaxSnapshotImport() int64 {
	return cmp.Or(c.Devices.MaxImportMB, 16384) << 20
}

// MaxUpload is apps.maxUploadMb in bytes, 1 GiB when unset.
func (c Config) MaxUpload() int64 {
	return cmp.Or(c.Apps.MaxUploadMB, 1024) << 20
}

// UploadDir is apps.uploadDir or, unset, uploads/ next to the sqlite file,
// or this process's directory in the system's temporary one with memory.
func (c Config) UploadDir() string {
	switch {
	case c.Apps.UploadDir != "":
		return c.Apps.UploadDir
	case c.Database.Type == DatabaseSQLite:
		return filepath.Join(filepath.Dir(c.Database.Path), "uploads")
	}
	return filepath.Join(os.TempDir(), "molo-uploads-"+strconv.Itoa(os.Getpid()))
}

// StudioDir is the bare studio.git next to the sqlite file; empty with
// memory, where the studio repository lives in memory.
func (c Config) StudioDir() string {
	if c.Database.Type == DatabaseSQLite {
		return filepath.Join(filepath.Dir(c.Database.Path), "studio.git")
	}
	return ""
}

type Secrets struct {
	OpenBao secrets.OpenBaoConfig `koanf:"openbao"`
}

type Provider struct {
	URL    string         `koanf:"url"`
	Listen string         `koanf:"listen"`
	Docker map[string]any `koanf:"docker"`
	Agent  ProviderAgent  `koanf:"agent"`
}

type Database struct {
	Type string `koanf:"type"`
	Path string `koanf:"path"`
}

type Endpoint struct {
	URL string `koanf:"url"`
}

func Defaults() map[string]any {
	return map[string]any{
		"listen":                  ":8080",
		"publicurl":               "http://localhost:8080",
		"sessionttl":              "720h",
		"database.type":           DatabaseMemory,
		"database.path":           "/var/lib/molo/molo.db",
		"integrations":            IntegrationsOn,
		"hub.url":                 "https://hub.molo.example.dev",
		"relay.url":               "https://relay.molo.example.dev",
		"provider.listen":         ":8081",
		"devices.android":         "16",
		"apps.maxuploadmb":        1024,
		"devices.idletimeout":     "15m",
		"devices.maximportmb":     16384,
		"devices.molohome":        true,
		"tls.listen":              ":8443",
		"tls.autocert.cachedir":   "/var/lib/molo/autocert",
		"agent.url":               "http://agent:8090",
		"agent.mcpurl":            "http://server:3128/mcp",
		"provider.agent.name":     "molo-agent",
		"provider.agent.network":  "molo-agent",
		"provider.agent.volume":   "molo-agent-home",
		"provider.agent.proxy":    "server:3128",
		"provider.agent.memorymb": 1024,
		"provider.agent.cpus":     1.0,
	}
}

var listKeys = []string{"trustedproxies", "tls.autocert.domains"}

var envAliases = map[string]string{
	"huburl":   "hub.url",
	"relayurl": "relay.url",
}

// EnvKey maps MOLO_DATABASE__TYPE to database.type: "__" nests, single
// underscores are dropped (MOLO_SESSION_KEY → sessionkey).
func EnvKey(name string) string {
	key := strings.ToLower(strings.TrimPrefix(name, EnvPrefix))
	parts := strings.Split(key, "__")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(p, "_", "")
	}
	key = strings.Join(parts, ".")
	if alias, ok := envAliases[key]; ok {
		return alias
	}
	return key
}

func Load(path string) (Config, error) {
	k := koanf.New(".")
	if err := k.Load(confmap.Provider(Defaults(), "."), nil); err != nil {
		return Config{}, err
	}
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config: %w", err)
		}
		m, err := yaml.Parser().Unmarshal(raw)
		if err != nil {
			return Config{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if err := k.Load(confmap.Provider(lowerKeys(m), "."), nil); err != nil {
			return Config{}, err
		}
	}
	err := k.Load(env.Provider(".", env.Opt{
		Prefix: EnvPrefix,
		TransformFunc: func(key, value string) (string, any) {
			key = EnvKey(key)
			if slices.Contains(listKeys, key) {
				return key, splitList(value)
			}
			return key, value
		},
	}), nil)
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := k.UnmarshalWithConf("", &c, koanf.UnmarshalConf{Tag: "koanf"}); err != nil {
		return Config{}, err
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	var errs []error
	switch c.Database.Type {
	case DatabaseMemory:
	case DatabaseSQLite:
		if c.Database.Path == "" {
			errs = append(errs, errors.New("database.path is required for sqlite"))
		}
		if c.SessionKey == "" {
			errs = append(errs, errors.New("sessionKey (MOLO_SESSION_KEY) is required with database.type sqlite: generate one with `openssl rand -hex 32 > session_key`"))
		}
	default:
		errs = append(errs, fmt.Errorf("database.type must be memory or sqlite, not %q", c.Database.Type))
	}
	if c.Integrations != IntegrationsOn && c.Integrations != IntegrationsOff {
		errs = append(errs, fmt.Errorf("integrations must be on or off, not %q", c.Integrations))
	}
	if u, err := url.Parse(c.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("publicUrl must be an http(s) URL, not %q", c.PublicURL))
	}
	if c.Apps.MaxUploadMB < 0 {
		errs = append(errs, fmt.Errorf("apps.maxUploadMb must be positive, not %d", c.Apps.MaxUploadMB))
	}
	if c.Devices.MaxImportMB < 0 {
		errs = append(errs, fmt.Errorf("devices.maxImportMb must be positive, not %d", c.Devices.MaxImportMB))
	}
	if c.SessionTTL <= 0 {
		errs = append(errs, errors.New("sessionTtl must be positive"))
	}
	if c.Devices.IdleTimeout < 0 || (c.Devices.IdleTimeout > 0 && c.Devices.IdleTimeout < time.Minute) || c.Devices.IdleTimeout > 24*time.Hour {
		errs = append(errs, fmt.Errorf("devices.idleTimeout must be 0 (never) or 1m to 24h, not %s", c.Devices.IdleTimeout))
	}
	if _, err := c.TrustedProxyPrefixes(); err != nil {
		errs = append(errs, err)
	}
	if c.Autocert() {
		errs = append(errs, c.validateAutocert()...)
	}
	for k, v := range map[string]string{"agent.url": c.Agent.URL, "agent.mcpUrl": c.Agent.MCPURL} {
		if u, err := url.Parse(v); v != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
			errs = append(errs, fmt.Errorf("%s must be an http(s) URL, not %q", k, v))
		}
	}
	if m := c.Provider.Agent.MemoryMB; m != 0 && (m < 256 || m > 16384) {
		errs = append(errs, fmt.Errorf("provider.agent.memoryMb must be 256 to 16384, not %d", m))
	}
	return errors.Join(errs...)
}

func (c Config) Autocert() bool { return len(c.TLS.Autocert.Domains) > 0 }

func (c Config) validateAutocert() []error {
	var errs []error
	for _, d := range c.TLS.Autocert.Domains {
		if !validDomain(d) {
			errs = append(errs, fmt.Errorf("tls.autocert.domains: %q is not a domain name (no scheme, port or wildcard)", d))
		}
	}
	u, err := url.Parse(c.PublicURL)
	if err == nil && (u.Scheme != "https" || !slices.Contains(c.TLS.Autocert.Domains, strings.ToLower(u.Hostname()))) {
		errs = append(errs, fmt.Errorf("publicUrl must be https://<one of tls.autocert.domains> with autocert, not %q", c.PublicURL))
	}
	if c.TLS.Autocert.CacheDir == "" {
		errs = append(errs, errors.New("tls.autocert.cacheDir is required with autocert"))
	}
	if c.TLS.Listen == "" || c.TLS.Listen == c.Listen {
		errs = append(errs, errors.New("tls.listen must be set and differ from listen with autocert"))
	}
	if d := c.TLS.Autocert.DirectoryURL; d != "" {
		if u, err := url.Parse(d); err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, fmt.Errorf("tls.autocert.directoryUrl must be an https URL, not %q", d))
		}
	}
	return errs
}

func validDomain(d string) bool {
	if d == "" || len(d) > 253 || d != strings.ToLower(d) || !strings.Contains(d, ".") {
		return false
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return false
	}
	for label := range strings.SplitSeq(d, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

// TrustedProxyPrefixes parses trustedProxies; a bare address is its own /32
// or /128.
func (c Config) TrustedProxyPrefixes() ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(c.TrustedProxies))
	for _, s := range c.TrustedProxies {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("trustedProxies: %q is not a CIDR or an IP address", s)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func splitList(v string) []string {
	var out []string
	for s := range strings.SplitSeq(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Registry resolves env:, file: and, with secrets.openbao.address set,
// openbao: references.
func (c Config) Registry() *secrets.Registry {
	reg := secrets.NewRegistry()
	if c.Secrets.OpenBao.Address != "" {
		reg.Register("openbao", secrets.NewOpenBao(c.Secrets.OpenBao, reg, nil))
	}
	return reg
}

// Resolve returns a reference's value, or v itself when it is not one.
// Errors never carry the value.
func Resolve(ctx context.Context, reg *secrets.Registry, v string) (string, error) {
	if !secrets.IsRef(v) {
		return v, nil
	}
	if reg == nil {
		reg = secrets.NewRegistry()
	}
	val, err := reg.Resolve(ctx, secrets.Ref(v))
	if err != nil {
		return "", err
	}
	val = strings.TrimSpace(val)
	if val == "" {
		return "", fmt.Errorf("%s secret is empty", secrets.Ref(v).Scheme())
	}
	return val, nil
}

func (c Config) IntegrationsOff() bool { return c.Integrations == IntegrationsOff }

func lowerKeys(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			v = lowerKeys(sub)
		}
		out[strings.ToLower(k)] = v
	}
	return out
}
