package main

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/holtdroid/molo/internal/agentd"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestSecret(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte(testSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, env, file string
		ok              bool
	}{
		{"env", testSecret, "", true},
		{"file", "", file, true},
		{"short", "short", "", false},
		{"none", "", "", false},
		{"missing file", "", file + ".nope", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MOLO_AGENTD_SECRET", tc.env)
			t.Setenv("MOLO_AGENTD_SECRET_FILE", tc.file)
			got, err := secret()
			if (err == nil) != tc.ok || (tc.ok && got != testSecret) {
				t.Fatalf("secret() = %q, %v", got, err)
			}
			if _, set := os.LookupEnv("MOLO_AGENTD_SECRET"); set && tc.ok {
				t.Fatal("the secret stays in the environment")
			}
		})
	}
}

func TestHealth(t *testing.T) {
	d, err := agentd.New(agentd.Config{Secret: testSecret, BinDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: d.Handler()}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	t.Setenv("MOLO_AGENTD_LISTEN", ":"+port)
	t.Setenv("MOLO_AGENTD_SECRET", testSecret)
	if err := health(t.Context()); err != nil {
		t.Fatalf("health: %v", err)
	}
	t.Setenv("MOLO_AGENTD_SECRET", testSecret+"x")
	if err := health(t.Context()); err == nil {
		t.Fatal("health passed with a wrong secret")
	}
}
