package config

import (
	"os"
	"path/filepath"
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
			if c.Database.Type != DatabaseMemory || c.Integrations != IntegrationsOn || c.Listen != ":8080" || c.SessionTTL != 720*time.Hour {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"file", file, nil, func(t *testing.T, c Config) {
			if c.Database.Type != DatabaseSQLite || c.Database.Path != "/data/molo.db" || c.PublicURL != "https://molo.example.dev" {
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
		{"bad integrations", "", map[string]string{"MOLO_INTEGRATIONS": "maybe"}, nil, false},
		{"bad public url", "", map[string]string{"MOLO_PUBLIC_URL": "molo.example.dev"}, nil, false},
		{"provider needs an artifact", "", map[string]string{"MOLO_PROVIDER__URL": "http://provider:8081"}, nil, false},
		{"provider", "", map[string]string{
			"MOLO_PROVIDER__URL": "http://provider:8081", "MOLO_PROVIDER__ARTIFACT_URL": "http://apks.example.dev/a.apk",
			"MOLO_PROVIDER__PACKAGE": "dev.example.app", "MOLO_PROVIDER__DOCKER__SLOTS": "3",
			"MOLO_SECRETS__OPENBAO__ADDRESS": "http://bao.example.dev",
		}, func(t *testing.T, c Config) {
			p := c.Provider
			if p.URL != "http://provider:8081" || p.ArtifactURL != "http://apks.example.dev/a.apk" || p.Package != "dev.example.app" ||
				p.Listen != ":8081" || p.Docker["slots"] != "3" || c.Secrets.OpenBao.Address != "http://bao.example.dev" {
				t.Fatalf("%+v", c)
			}
		}, true},
		{"missing file", filepath.Join(dir, "nope.yaml"), nil, nil, false},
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
