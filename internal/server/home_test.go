package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/home"
)

func TestHome(t *testing.T) {
	h := newHarness(t, nil)
	b := signedInBrowser(t, h)
	d := decode[devices.Device](t, b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Home", "mode": "on-demand"}))
	base := "/api/v1/devices/" + d.ID + "/home"

	rec := b.do(http.MethodGet, base+"/state", nil)
	b.expect(rec, http.StatusConflict)
	rec = b.do(http.MethodGet, base, nil)
	b.expect(rec, http.StatusConflict)
	if got := decode[devices.Device](t, b.do(http.MethodGet, "/api/v1/devices/"+d.ID, nil)); got.State != devices.StateStopped {
		t.Fatalf("reading the home screen woke the device: %s", got.State)
	}

	put := func(body map[string]any, code int) home.LauncherLayout {
		t.Helper()
		rec := b.do(http.MethodPut, base+"/layout", body)
		b.expect(rec, code)
		if code != http.StatusOK {
			return home.LauncherLayout{}
		}
		return decode[home.LauncherLayout](t, rec)
	}
	l := put(map[string]any{"version": 0, "sections": []map[string]any{{"name": " Work ", "packages": []string{"com.example.a", "com.example.a"}}}}, http.StatusOK)
	if l.Version != 1 || l.NewApps != home.NewAppsSection || len(l.Sections) != 1 || l.Sections[0].Name != "Work" || len(l.Sections[0].Packages) != 1 {
		t.Fatalf("saved layout = %+v", l)
	}
	put(map[string]any{"version": 0, "sections": []map[string]any{}}, http.StatusConflict)
	put(map[string]any{"version": 1, "sections": []map[string]any{{"name": "", "packages": []string{}}}}, http.StatusUnprocessableEntity)
	put(map[string]any{"version": 1, "sections": []map[string]any{{"name": "A", "packages": []string{"rm -rf"}}}}, http.StatusUnprocessableEntity)
	put(map[string]any{"version": 1, "sections": []map[string]any{}, "newApps": "top"}, http.StatusUnprocessableEntity)
	l = put(map[string]any{"version": 1, "sections": []map[string]any{}, "newApps": "az"}, http.StatusOK)
	if l.Version != 2 || l.NewApps != home.NewAppsAZ {
		t.Fatalf("second save = %+v", l)
	}
	b.expect(b.do(http.MethodPut, "/api/v1/devices/nope/home/layout", map[string]any{"version": 0, "sections": []map[string]any{}}), http.StatusNotFound)

	b.expect(b.do(http.MethodPost, "/api/v1/devices/"+d.ID+"/wake", nil), http.StatusOK)
	b.waitDevice(d.ID, devices.StateRunning)
	rec = b.do(http.MethodGet, base+"/state", nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "reading the device's tasks") {
		t.Fatalf("state reaches the device = %d %s", rec.Code, rec.Body)
	}
	rec = b.do(http.MethodPost, base+"/tasks/7/close", nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "am stack remove 7") {
		t.Fatalf("close reaches the device = %d %s", rec.Code, rec.Body)
	}
	b.expect(b.do(http.MethodPost, base+"/tasks/0/close", nil), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPost, base+"/apps/com.example;reboot/open", nil), http.StatusUnprocessableEntity)
	rec = b.do(http.MethodPost, base+"/apps/com.example.a/open", nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "monkey") {
		t.Fatalf("open reaches the device = %d %s", rec.Code, rec.Body)
	}

	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, base, nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodPut, base+"/layout", map[string]any{"version": 2, "sections": []map[string]any{}}), http.StatusUnauthorized)

	b.expect(b.do(http.MethodDelete, "/api/v1/devices/"+d.ID, nil), http.StatusNoContent)
	if _, ok, err := h.app.opts.Home.Get(t.Context(), d.ID); err != nil || ok {
		t.Fatalf("layout outlived its device: %v %v", ok, err)
	}
}
