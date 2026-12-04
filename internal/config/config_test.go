package config

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestEnvKey(t *testing.T) {
	tests := []struct{ in, want string }{
		{"MOLO_IDENTITY", "identity"},
		{"MOLO_INTEGRATIONS", "integrations"},
		{"MOLO_SESSION_KEY", "sessionkey"},
		{"MOLO_PUBLIC_URL", "publicurl"},
		{"MOLO_DATABASE__TYPE", "database.type"},
		{"MOLO_HUB_URL", "hub.url"},
		{"MOLO_RELAY_URL", "relay.url"},
		{"MOLO_HUB__URL", "hub.url"},
	}
	for _, tt := range tests {
		if got := EnvKey(tt.in); got != tt.want {
			t.Errorf("EnvKey(%s) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "molo.yaml")
	if err := os.WriteFile(file, []byte("publicUrl: https://molo.example.dev\nDatabase:\n  type: sqlite\n  path: /data/molo.db\nsessionKey: file:/run/secrets/key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		file  string
		env   map[string]string
		check func(*testing.T, Config)
		ok    bool
	}{
		{"defaults", "", nil, func(t *testing.T, c Config) {
			if c.Database.Type != DatabaseMemory || c.Integrations != IntegrationsOn || c.Listen != ":8080" || c.SessionTTL != 720*time.Hour ||
				c.Devices.Android != "16" || c.Devices.Screen != "" || c.Devices.IdleTimeout != 15*time.Minute || c.MaxUpload() != 1<<30 || c.MaxSnapshotImport() != 16<<30 || c.UploadDir() != filepath.Join(os.TempDir(), "molo-uploads-"+strconv.Itoa(os.Getpid())) {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"file", file, nil, func(t *testing.T, c Config) {
			if c.Database.Type != DatabaseSQLite || c.Database.Path != "/data/molo.db" || c.PublicURL != "https://molo.example.dev" ||
				c.UploadDir() != "/data/uploads" {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"env wins", file, map[string]string{
			"MOLO_IDENTITY": "file:/run/secrets/molo-id", "MOLO_INTEGRATIONS": "off", "MOLO_HUB_URL": "http://hub.test",
			"MOLO_DATABASE__PATH": "/x.db", "MOLO_SESSION_TTL": "1h",
		}, func(t *testing.T, c Config) {
			if c.Identity != "file:/run/secrets/molo-id" || !c.IntegrationsOff() || c.Hub.URL != "http://hub.test" || c.Database.Path != "/x.db" || c.SessionTTL != time.Hour {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"sqlite needs session key", "", map[string]string{"MOLO_DATABASE__TYPE": "sqlite"}, nil, false},
		{"bad database", "", map[string]string{"MOLO_DATABASE__TYPE": "postgres"}, nil, false},
		{"apps", "", map[string]string{"MOLO_APPS__MAX_UPLOAD_MB": "64", "MOLO_APPS__UPLOAD_DIR": "/srv/uploads"}, func(t *testing.T, c Config) {
			if c.MaxUpload() != 64<<20 || c.UploadDir() != "/srv/uploads" {
				t.Fatalf("%+v", c.Apps)
			}
		}, true},
		{"bad upload limit", "", map[string]string{"MOLO_APPS__MAX_UPLOAD_MB": "-1"}, nil, false},
		{"snapshot import limit", "", map[string]string{"MOLO_DEVICES__MAX_IMPORT_MB": "64"}, func(t *testing.T, c Config) {
			if c.MaxSnapshotImport() != 64<<20 {
				t.Fatalf("%+v", c.Devices)
			}
		}, true},
		{"bad snapshot import limit", "", map[string]string{"MOLO_DEVICES__MAX_IMPORT_MB": "-1"}, nil, false},
		{"bad integrations", "", map[string]string{"MOLO_INTEGRATIONS": "maybe"}, nil, false},
		{"bad public url", "", map[string]string{"MOLO_PUBLIC_URL": "molo.example.dev"}, nil, false},
		{"idle timeout off", "", map[string]string{"MOLO_DEVICES__IDLE_TIMEOUT": "0"}, func(t *testing.T, c Config) {
			if c.Devices.IdleTimeout != 0 {
				t.Fatalf("%+v", c.Devices)
			}
		}, true},
		{"idle timeout too short", "", map[string]string{"MOLO_DEVICES__IDLE_TIMEOUT": "10s"}, nil, false},
		{"provider", "", map[string]string{
			"MOLO_PROVIDER__URL": "http://provider:8081", "MOLO_PROVIDER__DOCKER__SLOTS": "3",
			"MOLO_SECRETS__OPENBAO__ADDRESS": "http://bao.example.dev", "MOLO_DEVICES__ANDROID": "15", "MOLO_DEVICES__SCREEN": "hd",
		}, func(t *testing.T, c Config) {
			p := c.Provider
			if p.URL != "http://provider:8081" || p.Listen != ":8081" || p.Docker["slots"] != "3" ||
				c.Secrets.OpenBao.Address != "http://bao.example.dev" || c.Devices.Android != "15" || c.Devices.Screen != "hd" {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"missing file", filepath.Join(dir, "nope.yaml"), nil, nil, false},
		{"autocert", "", map[string]string{
			"MOLO_PUBLIC_URL": "https://molo.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com, www.example.com",
			"MOLO_TLS__AUTOCERT__EMAIL": "owner@example.com",
		}, func(t *testing.T, c Config) {
			a := c.TLS.Autocert
			if !c.Autocert() || len(a.Domains) != 2 || a.Domains[1] != "www.example.com" || a.Email != "owner@example.com" ||
				a.CacheDir != "/var/lib/molo/autocert" || c.TLS.Listen != ":8443" {
				t.Fatalf("%+v", c.TLS)
			}
		}, true},
		{"autocert off by default", "", nil, func(t *testing.T, c Config) {
			if c.Autocert() || len(c.TrustedProxies) != 0 {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"autocert needs https public url", "", map[string]string{
			"MOLO_PUBLIC_URL": "http://molo.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com",
		}, nil, false},
		{"autocert public url outside domains", "", map[string]string{
			"MOLO_PUBLIC_URL": "https://other.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com",
		}, nil, false},
		{"autocert bad domain", "", map[string]string{
			"MOLO_PUBLIC_URL": "https://molo.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com,*.example.com",
		}, nil, false},
		{"autocert same listen", "", map[string]string{
			"MOLO_PUBLIC_URL": "https://molo.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com", "MOLO_TLS__LISTEN": ":8080",
		}, nil, false},
		{"autocert http directory", "", map[string]string{
			"MOLO_PUBLIC_URL": "https://molo.example.com", "MOLO_TLS__AUTOCERT__DOMAINS": "molo.example.com",
			"MOLO_TLS__AUTOCERT__DIRECTORY_URL": "http://acme.example.com/dir",
		}, nil, false},
		{"trusted proxies", "", map[string]string{"MOLO_TRUSTED_PROXIES": "172.16.0.0/12, 10.0.0.1,fd00::/8"}, func(t *testing.T, c Config) {
			p, err := c.TrustedProxyPrefixes()
			if err != nil || len(p) != 3 || p[1].String() != "10.0.0.1/32" || p[2].String() != "fd00::/8" {
				t.Fatalf("%v %v", p, err)
			}
		}, true},
		{"bad trusted proxy", "", map[string]string{"MOLO_TRUSTED_PROXIES": "proxy.example.com"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			c, err := Load(tt.file)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if tt.check != nil {
				tt.check(t, c)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "phrase")
	if err := os.WriteFile(file, []byte("  from file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOLO_TEST_SECRET", "from env")
	t.Setenv("MOLO_TEST_EMPTY", "")
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"literal words", "literal words", true},
		{"env:MOLO_TEST_SECRET", "from env", true},
		{"env:MOLO_TEST_MISSING", "", false},
		{"env:MOLO_TEST_EMPTY", "", false},
		{"file:" + file, "from file", true},
		{"file:" + filepath.Join(dir, "missing"), "", false},
		{"file:" + empty, "", false},
		{"openbao:secret/molo#identity", "", false},
	}
	reg := Config{}.Registry()
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := Resolve(t.Context(), reg, tt.in)
			if (err == nil) != tt.ok || got != tt.want {
				t.Fatalf("Resolve = %q, %v", got, err)
			}
		})
	}
}

func TestValidDomain(t *testing.T) {
	tests := []struct {
		in string
		ok bool
	}{
		{"molo.example.com", true},
		{"a-b.example.com", true},
		{"localhost", false},
		{"Molo.example.com", false},
		{"molo.example.com:443", false},
		{"https://molo.example.com", false},
		{"*.example.com", false},
		{"-a.example.com", false},
		{"a..example.com", false},
		{"192.0.2.1", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := validDomain(tt.in); got != tt.ok {
			t.Errorf("validDomain(%q) = %v", tt.in, got)
		}
	}
}
