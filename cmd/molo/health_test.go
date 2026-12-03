package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbe(t *testing.T) {
	tests := []struct {
		name   string
		status int
		ok     bool
	}{
		{"ok", http.StatusOK, true},
		{"redirect to https", http.StatusPermanentRedirect, true},
		{"not found", http.StatusNotFound, false},
		{"bad gateway", http.StatusBadGateway, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.status/100 == 3 {
					http.Redirect(w, r, "https://molo.example.com/", tt.status)
					return
				}
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			if err := probe(t.Context(), srv.URL); (err == nil) != tt.ok {
				t.Fatalf("probe = %v", err)
			}
		})
	}
	if err := probe(t.Context(), "http://127.0.0.1:1"); err == nil {
		t.Fatal("closed port is healthy")
	}
}
