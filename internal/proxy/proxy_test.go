package proxy

import (
	"errors"
	"net/http"
	"testing"
)

func TestAllow(t *testing.T) {
	tests := []struct {
		method, rel string
		ok          bool
	}{
		{http.MethodGet, "/display/scrcpy", true},
		{http.MethodHead, "/v1/state", true},
		{http.MethodGet, "/v1/clipboard", true},
		{http.MethodPost, "/v1/clipboard", true},
		{http.MethodPost, "/v1/device/input", true},
		{http.MethodPost, "/v1/device/actions/home", true},
		{http.MethodPost, "/v1/device/actions/volume-down", true},
		{http.MethodPost, "/v1/device/actions/rotate-left", true},
		{http.MethodPost, "/v1/device/actions/", false},
		{http.MethodPost, "/v1/device/actions/home/x", false},
		{http.MethodPatch, "/v1/device", false},
		{http.MethodPost, "/v1/device/act", false},
		{http.MethodGet, "/v1/device/ui", false},
		{http.MethodGet, "/adb", false},
		{http.MethodPost, "/v1/adb/run", false},
		{http.MethodGet, "/v1/app-data/export", false},
		{http.MethodGet, "/v1/devtools/targets", false},
		{http.MethodGet, "/devtools/x/json/list", false},
		{http.MethodPut, "/v1/scripts", false},
		{http.MethodPost, "/v1/install", false},
		{http.MethodGet, "/webdriver/session", false},
		{http.MethodGet, "/tunnel/reverse/8080", false},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.rel, func(t *testing.T) {
			err := Allow(Panel, tt.method, tt.rel)
			if (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrClosed)) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
