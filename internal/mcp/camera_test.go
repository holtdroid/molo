package mcp_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/tokens"
)

func tinyPNG(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestCameraStep(t *testing.T) {
	e := newEnv(t)
	d := e.device(devices.ModeOnDemand)
	cs := e.connect(e.token(tokens.PresetAssistant))
	img := tinyPNG(t)
	tests := []struct {
		name   string
		camera any
		put    string
		err    string
	}{
		{"code", map[string]any{"code": map[string]any{"format": "qr", "text": "COUPON-42"}}, "/v1/camera/file qr.png image/png", ""},
		{"image", map[string]any{"image": img, "name": "coupon.png"}, "/v1/camera/file coupon.png image/png", ""},
		{"data url", map[string]any{"image": "data:image/png;base64," + img}, "/v1/camera/file image.png image/png", ""},
		{"off", "off", "/v1/camera  application/json", ""},
		{"black", "black", "/v1/camera  application/json", ""},
		{"not an image", map[string]any{"image": base64.StdEncoding.EncodeToString([]byte("hello, plain text"))}, "", "PNG, JPEG"},
		{"not base64", map[string]any{"image": "%%%"}, "", "not base64"},
		{"too large", map[string]any{"image": strings.Repeat("A", mcp.MaxCameraImage*4/3+16)}, "", "at most"},
		{"both", map[string]any{"image": img, "code": map[string]any{"text": "x"}}, "", "one of"},
		{"bad code", map[string]any{"code": map[string]any{"format": "ean13", "text": "12"}}, "", "digits"},
		{"unknown", "on", "", `camera is "off"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e.agent.mu.Lock()
			e.agent.puts = nil
			e.agent.mu.Unlock()
			text, isErr, _ := call(t, cs, "molo_do", map[string]any{"device": d.ID, "observe": "none", "steps": []any{map[string]any{"camera": tt.camera}}})
			if tt.err != "" {
				if !isErr || !strings.Contains(text, tt.err) {
					t.Fatalf("got %s, want %q", text, tt.err)
				}
				return
			}
			if isErr || !strings.Contains(text, `"ok":true`) {
				t.Fatalf("molo_do: %s", text)
			}
			e.agent.mu.Lock()
			defer e.agent.mu.Unlock()
			if len(e.agent.puts) != 1 || !strings.HasPrefix(e.agent.puts[0], tt.put) {
				t.Fatalf("agent calls %q, want %q", e.agent.puts, tt.put)
			}
		})
	}
}
