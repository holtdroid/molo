package server

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
)

func (b *browser) upload(path, contentType string, body []byte) *httptest.ResponseRecorder {
	b.h.t.Helper()
	r := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
	r.RemoteAddr = b.ip + ":4000"
	r.Header.Set("Content-Type", contentType)
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.h.app.Handler().ServeHTTP(rec, r)
	return rec
}

func TestCamera(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel", "mode": "on-demand"}))
	base := "/api/v1/devices/" + d.ID + "/camera"
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewGray(image.Rect(0, 0, 4, 4)))

	h.browser().expect(h.browser().do(http.MethodGet, base, nil), http.StatusUnauthorized)
	h.browser().expect(h.browser().upload(base+"/file", "image/png", img.Bytes()), http.StatusUnauthorized)

	rec := b.do(http.MethodGet, base, nil)
	b.expect(rec, http.StatusOK)
	if c := decode[contract.Camera](t, rec); !c.Available || c.Source != contract.CameraBars {
		t.Fatalf("camera = %s", rec.Body)
	}
	tests := []struct {
		name   string
		rec    func() *httptest.ResponseRecorder
		status int
		source contract.CameraSource
		file   string
	}{
		{"black", func() *httptest.ResponseRecorder {
			return b.do(http.MethodPut, base, map[string]any{"source": "black"})
		}, http.StatusOK, contract.CameraBlack, ""},
		{"file source refused", func() *httptest.ResponseRecorder { return b.do(http.MethodPut, base, map[string]any{"source": "file"}) }, http.StatusUnprocessableEntity, "", ""},
		{"upload", func() *httptest.ResponseRecorder { return b.upload(base+"/file?file=qr.png", "image/png", img.Bytes()) }, http.StatusOK, contract.CameraFile, "qr.png"},
		{"long name", func() *httptest.ResponseRecorder {
			return b.upload(base+"/file?file="+url.QueryEscape("a"+strings.Repeat("ж", 150)), "image/png", img.Bytes())
		}, http.StatusOK, contract.CameraFile, "a" + strings.Repeat("ж", 99)},
		{"not media", func() *httptest.ResponseRecorder { return b.upload(base+"/file", "text/plain", []byte("hello")) }, http.StatusUnsupportedMediaType, "", ""},
		{"no device", func() *httptest.ResponseRecorder {
			return b.upload("/api/v1/devices/nope/camera/file", "image/png", img.Bytes())
		}, http.StatusNotFound, "", ""},
		{"bars", func() *httptest.ResponseRecorder { return b.do(http.MethodPut, base, map[string]any{"source": "bars"}) }, http.StatusOK, contract.CameraBars, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := tt.rec()
			if rec.Code != tt.status {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if tt.status != http.StatusOK {
				return
			}
			c := decode[contract.Camera](t, rec)
			if c.Source != tt.source || c.File != tt.file || tt.source == contract.CameraFile && !strings.HasPrefix(c.MediaID, "upload-") {
				t.Fatalf("camera = %s", rec.Body)
			}
		})
	}
}
