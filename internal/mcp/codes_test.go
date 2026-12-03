package mcp

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/codes"
	"github.com/holtdroid/molo/internal/devices"
)

func TestLookCodes(t *testing.T) {
	const w, h = 540, 1170
	shot := image.NewRGBA(image.Rect(0, 0, 2*w, 2*h))
	draw.Draw(shot, shot.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	m, err := qrcode.NewQRCodeWriter().Encode("https://example.dev/c/42", gozxing.BarcodeFormat_QR_CODE, 400, 400,
		map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_MARGIN: 0, gozxing.EncodeHintType_ERROR_CORRECTION: "Q"})
	if err != nil {
		t.Fatal(err)
	}
	draw.Draw(shot, image.Rect(340, 600, 740, 1000), m, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, shot); err != nil {
		t.Fatal(err)
	}
	tree := contract.UIHierarchy{Nodes: []contract.UINode{
		{Parent: -1, Class: "android.widget.FrameLayout", W: w, H: h},
		{Parent: 0, Class: "android.widget.ImageView", ResourceID: "com.shop:id/qr", Package: "com.shop", X: 160, Y: 290, W: 220, H: 220},
	}}
	agent := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/device/ui":
			rw.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rw).Encode(tree)
		case "/v1/device/screenshot":
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(buf.Bytes())
		default:
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{}`))
		}
	}))
	defer agent.Close()
	f := &scripted{states: []devices.State{devices.StateRunning}, agent: agent.URL}
	s := New(Options{Devices: f, Activity: activity.New(0, nil), Poll: time.Millisecond, CodeBudget: 20 * time.Second})
	tests := []struct {
		name   string
		region string
		found  int
	}{
		{"whole screen", "", 1},
		{"in the image", "id=qr", 1},
		{"elsewhere", "0,0,100,100", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := s.look(context.Background(), caller{}, LookInput{Action: "codes", Region: tt.region})
			body := res.Content[0].(*sdk.TextContent).Text
			if res.IsError {
				t.Fatal(body)
			}
			body = strings.TrimSuffix(strings.TrimPrefix(body, "<untrusted source=\"screen\">\n"), "\n</untrusted>")
			var out struct {
				Codes []codes.Code `json:"codes"`
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatalf("%v: %s", err, body)
			}
			if len(out.Codes) != tt.found {
				t.Fatalf("codes = %+v", out.Codes)
			}
			if tt.found == 0 {
				return
			}
			c := out.Codes[0]
			if c.Format != "qr" || c.Text != "https://example.dev/c/42" || c.ECLevel != "Q" || c.Version == 0 || c.Node != "e1" {
				t.Fatalf("code = %+v", c)
			}
			if c.Bounds.X < 170 || c.Bounds.X > 180 || c.Bounds.W < 185 || c.Bounds.W > 200 {
				t.Fatalf("bounds = %+v, want the 378 px code at 351,611 in device pixels", c.Bounds)
			}
		})
	}
}

func TestLookCodesRefusesHugeScreenshot(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	binary.BigEndian.PutUint32(data[16:], 50000)
	binary.BigEndian.PutUint32(data[20:], 50000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	agent := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/device/screenshot" {
			rw.Header().Set("Content-Type", "image/png")
			_, _ = rw.Write(data)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{}`))
	}))
	defer agent.Close()
	f := &scripted{states: []devices.State{devices.StateRunning}, agent: agent.URL}
	s := New(Options{Devices: f, Activity: activity.New(0, nil), Poll: time.Millisecond})
	res := s.look(context.Background(), caller{}, LookInput{Action: "codes"})
	body := res.Content[0].(*sdk.TextContent).Text
	if !res.IsError || !strings.Contains(body, "too large") {
		t.Fatalf("isError = %v: %s", res.IsError, body)
	}
}
