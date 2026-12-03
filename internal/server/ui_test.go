package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestUIHandler(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":           {Data: []byte("<html>panel</html>")},
		"favicon.svg":          {Data: []byte("<svg/>")},
		"assets/index-abc1.js": {Data: []byte("console.log(1)")},
	}
	tests := []struct {
		name, path, body, cache string
		ui                      bool
		status                  int
	}{
		{"root", "/", "panel", "no-cache", true, http.StatusOK},
		{"client route", "/devices/dev_1", "panel", "no-cache", true, http.StatusOK},
		{"index redirects to root", "/index.html", "", "no-cache", true, http.StatusMovedPermanently},
		{"hashed asset", "/assets/index-abc1.js", "console.log", "public, max-age=31536000, immutable", true, http.StatusOK},
		{"public file", "/favicon.svg", "<svg/>", "no-cache", true, http.StatusOK},
		{"assets dir", "/assets/", "panel", "no-cache", true, http.StatusOK},
		{"unknown api", "/api/v1/nope", "", "", true, http.StatusNotFound},
		{"not built", "/", "not built", "", false, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := UIHandler(nil)
			if tt.ui {
				h = UIHandler(ui)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.body) || rec.Header().Get("Cache-Control") != tt.cache {
				t.Fatalf("%d %q cache %q", rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control"))
			}
		})
	}
}
