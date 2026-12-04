package provider

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDockerConfig(t *testing.T) {
	tests := []struct {
		name  string
		raw   map[string]any
		check func(*testing.T, string, int, string)
		ok    bool
	}{
		{"defaults", nil, func(t *testing.T, image string, slots int, state string) {
			if image != SessionImage || slots != 2 || state != "" {
				t.Fatalf("image %s, slots %d, state %q", image, slots, state)
			}
		}, true},
		{"env strings", map[string]any{"slots": "3", "statefile": "/var/lib/molo/provider.json", "ImagePullPolicy": "Always"}, func(t *testing.T, _ string, slots int, state string) {
			if slots != 3 || state != "/var/lib/molo/provider.json" {
				t.Fatalf("slots %d, state %q", slots, state)
			}
		}, true},
		{"own redroid args", map[string]any{"redroid": map[string]any{"args": []string{"ro.config.low_ram=true", BarsArg}}}, nil, true},
		{"unknown key", map[string]any{"slotz": 3}, nil, false},
		{"invalid", map[string]any{"slots": 0}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := DockerConfig(":8081", tt.raw)
			if tt.ok {
				if s, err := cfg.Redroid.Screen(""); err != nil || s != Screen {
					t.Fatalf("default screen %+v, %v", s, err)
				}
				if _, err := cfg.Redroid.Screen("classic"); err != nil {
					t.Fatalf("holtdroid's screens are gone: %v", err)
				}
				if n := strings.Count(strings.Join(cfg.Redroid.Args, " "), BarsArg); n != 1 {
					t.Fatalf("redroid args %v carry %s %d times", cfg.Redroid.Args, BarsArg, n)
				}
			}
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if cfg.Listen != ":8081" && tt.ok {
				t.Fatalf("listen = %q", cfg.Listen)
			}
			if tt.check != nil {
				tt.check(t, cfg.Image, cfg.Slots, cfg.StateFile)
			}
		})
	}
}

func TestSessionImageMatchesGoMod(t *testing.T) {
	raw, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`github\.com/holtdroid/holtdroid v\S+-([0-9a-f]{12})\b`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("go.mod pins no holtdroid pseudo-version")
	}
	_, tag, _ := strings.Cut(SessionImage, ":")
	if !strings.HasPrefix(tag, string(m[1])) {
		t.Fatalf("session image %s is not holtdroid %s from go.mod", SessionImage, m[1])
	}
}
