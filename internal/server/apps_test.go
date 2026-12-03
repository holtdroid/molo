package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/devices"
)

func multipartBody(t *testing.T, data []byte) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("note", "x")
	f, err := w.CreateFormFile("file", "app.apk")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(data)
	_ = w.Close()
	return w.FormDataContentType(), buf.Bytes()
}

func TestApps(t *testing.T) {
	uploads := t.TempDir()
	h := newHarness(t, func(c *config.Config) { c.Apps = config.Apps{MaxUploadMB: 1, UploadDir: uploads} })
	b := signedInBrowser(t, h)
	build, err := os.ReadFile("../apps/testdata/vectoricon.apk")
	if err != nil {
		t.Fatal(err)
	}
	lazy := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Lazy", "mode": "on-demand"}))
	rec := b.do(http.MethodGet, "/api/v1/devices/"+lazy.ID+"/apps", nil)
	b.expect(rec, http.StatusOK)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("apps = %s", rec.Body)
	}
	if d := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+lazy.ID, nil)); d.State != devices.StateRunning {
		t.Fatalf("listing apps didn't wake the device: %s", d.State)
	}

	base := "/api/v1/devices/" + lazy.ID + "/apps"
	form, formBody := multipartBody(t, build)
	tests := []struct {
		name        string
		method      string
		path        string
		contentType string
		body        []byte
		anonymous   bool
		status      int
		detail      string
	}{
		{"stop", http.MethodPost, base + "/com.example.app/stop", "", nil, false, http.StatusNoContent, ""},
		{"launch reaches the device", http.MethodPost, base + "/com.example.app/launch", "", nil, false, http.StatusUnprocessableEntity, "monkey exit 127"},
		{"uninstall reaches the device", http.MethodDelete, base + "/com.example.app", "", nil, false, http.StatusUnprocessableEntity, "unknown command"},
		{"bad package", http.MethodDelete, base + "/com.example;reboot", "", nil, false, http.StatusUnprocessableEntity, "not a package name"},
		{"one segment package", http.MethodPost, base + "/settings/stop", "", nil, false, http.StatusUnprocessableEntity, "not a package name"},
		{"install reaches the device", http.MethodPost, base, apkType, build, false, http.StatusUnprocessableEntity, `installing: pm: unknown command \"install\"`},
		{"multipart install", http.MethodPost, base, form, formBody, false, http.StatusUnprocessableEntity, "installing: pm: unknown command"},
		{"not a build", http.MethodPost, base, apkType, []byte("PK\x03\x04 nope"), false, http.StatusUnprocessableEntity, "isn't an app build"},
		{"empty", http.MethodPost, base, apkType, nil, false, http.StatusUnprocessableEntity, "empty"},
		{"too large", http.MethodPost, base, apkType, bytes.Repeat([]byte{1}, 3<<19), false, http.StatusRequestEntityTooLarge, "limit is 1 MiB"},
		{"form without a file", http.MethodPost, base, "multipart/form-data; boundary=x", []byte("--x--\r\n"), false, http.StatusUnprocessableEntity, "no file"},
		{"signed out", http.MethodPost, base, apkType, build, true, http.StatusUnauthorized, ""},
		{"signed out list", http.MethodGet, base, "", nil, true, http.StatusUnauthorized, ""},
		{"unknown device", http.MethodPost, "/api/v1/devices/nope/apps", apkType, build, false, http.StatusNotFound, ""},
		{"unknown device list", http.MethodGet, "/api/v1/devices/nope/apps", "", nil, false, http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(tt.body))
			if tt.contentType != "" {
				r.Header.Set("Content-Type", tt.contentType)
			}
			if !tt.anonymous {
				for _, c := range b.cookies {
					r.AddCookie(c)
				}
			}
			rec := httptest.NewRecorder()
			h.app.Handler().ServeHTTP(rec, r)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.detail) {
				t.Fatalf("%s %s = %d %s, want %d %q", tt.method, tt.path, rec.Code, rec.Body, tt.status, tt.detail)
			}
			if rec.Code >= 400 && !json.Valid(rec.Body.Bytes()) {
				t.Fatalf("error body isn't JSON: %s", rec.Body)
			}
		})
	}
	t.Run("chunked form over the limit", func(t *testing.T) {
		preamble := bytes.Repeat([]byte("x\r\n"), 1<<20)
		r := httptest.NewRequest(http.MethodPost, base, bytes.NewReader(append(preamble, "--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.apk\"\r\n\r\nPK\r\n--x--\r\n"...)))
		r.ContentLength = -1
		r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
		for _, c := range b.cookies {
			r.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.app.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("= %d %s", rec.Code, rec.Body)
		}
	})
	left, _ := filepath.Glob(filepath.Join(uploads, "*"))
	if len(left) != 0 {
		t.Fatalf("uploads left behind: %v", left)
	}
}

func TestInstallOneAtATime(t *testing.T) {
	h := newHarness(t, nil)
	s := h.app.Server
	if !s.claimInstall("d1") || s.claimInstall("d1") || !s.claimInstall("d2") {
		t.Fatal("claims")
	}
	s.releaseInstall("d1")
	if !s.claimInstall("d1") {
		t.Fatal("released claim")
	}
}
