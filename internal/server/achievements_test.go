package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/config"
	"github.com/holtdroid/molo/internal/hub"
	"github.com/holtdroid/molo/internal/hub/hubtest"
)

func envIdentity(c *config.Config) { c.Identity = phraseA }

func (b *browser) later(d time.Duration) {
	b.h.t.Helper()
	b.h.now = b.h.now.Add(d)
	b.expect(b.do(http.MethodPost, "/api/v1/auth/login", map[string]any{"password": "long enough password"}), http.StatusNoContent)
}

func TestAchievementsStates(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*config.Config)
		pause   bool
		want    string
		support string
		reason  string
	}{
		{"memory without identity", nil, false, AchievementsNeedsPersistence, SupportAbstract, "no-identity"},
		{"integrations off", func(c *config.Config) { envIdentity(c); c.Integrations = config.IntegrationsOff }, false, AchievementsOff, SupportAbstract, "integrations-off"},
		{"paused", envIdentity, true, AchievementsPaused, SupportAbstract, "achievements-paused"},
		{"on", envIdentity, false, AchievementsOn, SupportFull, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.mutate)
			b := signedInBrowser(t, h)
			if tt.pause {
				b.expect(b.do(http.MethodPut, "/api/v1/integrations", map[string]any{"achievements": false}), http.StatusOK)
			}
			v := decode[AchievementsView](t, b.do(http.MethodGet, "/api/v1/achievements", nil))
			if v.State != tt.want {
				t.Fatalf("state = %s", v.State)
			}
			sup := decode[SupportView](t, b.do(http.MethodGet, "/api/v1/support", nil))
			if sup.Mode != tt.support || sup.Reason != tt.reason {
				t.Fatalf("support = %+v", sup)
			}
			if tt.want != AchievementsOn {
				if len(h.hub.Requests) != 0 {
					t.Fatalf("hub requests while %s: %v", tt.want, h.hub.Requests)
				}
				if sup.ID != "" || len(sup.Tips) != 0 || strings.Contains(sup.Link, "#") {
					t.Fatalf("abstract support carries data: %+v", sup)
				}
				return
			}
			if v.ID != idA || sup.ID != idA || sup.Link != "https://molo.example.dev/support#id="+idA || len(sup.Tips) == 0 {
				t.Fatalf("view id %q, support %+v", v.ID, sup)
			}
		})
	}
}

func TestAchievementsSync(t *testing.T) {
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	for _, name := range []string{"Pixel", "Tablet", "Daily"} {
		b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": name}), http.StatusCreated)
	}
	v := decode[AchievementsView](t, b.do(http.MethodGet, "/api/v1/achievements", nil))
	if v.Unlocked != 3 || v.Total != 7 || v.LastSyncedAt == nil || v.Servers != 1 || v.ThisWeek != 3 {
		t.Fatalf("view = %+v", v)
	}
	if sums := h.hub.Sums(idA); sums["devices.created"] != 3 || sums["devices.count"] != 3 {
		t.Fatalf("hub sums = %v", sums)
	}
	last := decode[LastBatch](t, b.do(http.MethodGet, "/api/v1/achievements/last-batch", nil))
	if last.SentAt == nil || !strings.Contains(last.Batch, `"devices.created":3`) {
		t.Fatalf("last batch = %+v", last)
	}

	h.now = h.now.Add(time.Minute)
	b.expect(b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Fourth"}), http.StatusCreated)
	b.expect(b.do(http.MethodPost, "/api/v1/achievements/sync", nil), http.StatusOK)
	if n := len(h.hub.Batches); n != 1 {
		t.Fatalf("sync within 10 minutes sent %d batches", n)
	}
	h.now = h.now.Add(hub.EarlyEvery)
	b.expect(b.do(http.MethodPost, "/api/v1/achievements/sync", nil), http.StatusOK)
	if n := len(h.hub.Batches); n != 2 {
		t.Fatalf("batches = %d", n)
	}

	r := decode[Reminders](t, b.do(http.MethodGet, "/api/v1/reminders", nil))
	if r.Blocked != "grace-period" || len(r.Milestones) != 0 {
		t.Fatalf("reminders = %+v", r)
	}
	b.later(15 * 24 * time.Hour)
	r = decode[Reminders](t, b.do(http.MethodGet, "/api/v1/reminders", nil))
	if r.Blocked != "" || len(r.Milestones) != 1 || r.Milestones[0].Variant != 4 {
		t.Fatalf("little herd card = %+v", r)
	}
}

func TestAchievementsHubDown(t *testing.T) {
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	h.hub.Set(func(hb *hubtest.Hub) { hb.Fail = http.StatusServiceUnavailable })
	v := decode[AchievementsView](t, b.do(http.MethodGet, "/api/v1/achievements", nil))
	if v.State != AchievementsOn || v.LastSyncedAt != nil || len(v.Items) != 0 {
		t.Fatalf("view = %+v", v)
	}
	sup := decode[SupportView](t, b.do(http.MethodGet, "/api/v1/support", nil))
	if sup.Mode != SupportAbstract || sup.Reason != "hub-unreachable" {
		t.Fatalf("support = %+v", sup)
	}
}

func TestReminders(t *testing.T) {
	const day = 24 * time.Hour
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	get := func() Reminders {
		t.Helper()
		return decode[Reminders](t, b.do(http.MethodGet, "/api/v1/reminders", nil))
	}
	act := func(action string, variant int, status int) {
		t.Helper()
		b.expect(b.do(http.MethodPost, "/api/v1/reminders/actions", map[string]any{"action": action, "variant": variant}), status)
	}
	if r := get(); r.Blocked != "grace-period" || r.FirstRunAt != h.now.UnixMilli() {
		t.Fatalf("first day = %+v", r)
	}
	b.later(31 * day)
	r := get()
	if len(r.Milestones) != 1 || r.Milestones[0].Variant != 9 {
		t.Fatalf("month together = %+v", r)
	}
	act("shown", 9, http.StatusNoContent)
	act("not-now", 9, http.StatusNoContent)
	if r := get(); r.Blocked != "cooldown" || r.Memory.Declines != 1 || r.Memory.LastShownAt == nil {
		t.Fatalf("after not now = %+v", r)
	}
	b.later(61 * day)
	if r := get(); r.Blocked != "no-milestone" {
		t.Fatalf("month together shown twice: %+v", r)
	}
	act("never", 0, http.StatusNoContent)
	if r := get(); r.Blocked != "disabled" {
		t.Fatalf("after never = %+v", r)
	}
	act("shown", 13, http.StatusUnprocessableEntity)
	act("later", 1, http.StatusUnprocessableEntity)
}

func TestRemindersSupporter(t *testing.T) {
	h := newHarness(t, envIdentity)
	b := signedInBrowser(t, h)
	h.hub.Set(func(hb *hubtest.Hub) {
		hb.Support[idA] = hubapi.Support{OneTimeAt: "2026-12-01", Subscription: hubapi.SubscriptionActive, Months: 2}
	})
	b.expect(b.do(http.MethodGet, "/api/v1/achievements", nil), http.StatusOK)
	sup := decode[SupportView](t, b.do(http.MethodGet, "/api/v1/support", nil))
	if sup.Status == nil || sup.Status.Subscription == nil || *sup.Status.Subscription != "active" || sup.Status.Months != 2 || sup.Status.OneTimeAt != "2026-12-01" {
		t.Fatalf("support = %+v", sup)
	}
	b.later(40 * 24 * time.Hour)
	if r := decode[Reminders](t, b.do(http.MethodGet, "/api/v1/reminders", nil)); r.Blocked != "supporter" {
		t.Fatalf("reminders = %+v", r)
	}
}

func TestBuildAchievements(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cat, _ := hubtest.DefaultCatalog()
	cat.Achievements = append(cat.Achievements,
		hubapi.Achievement{ID: "old.retired", Category: "devices", Name: "Retired", Retired: true},
		hubapi.Achievement{ID: "new.category", Category: "space", Name: "Unknown category"},
	)
	tests := []struct {
		name     string
		state    *hubapi.State
		unlocked int
		recent   []string
		closest  string
		rarest   string
	}{
		{"no state yet", nil, 0, []string{}, "", ""},
		{
			"progress and unlocks",
			&hubapi.State{
				Unlocked:  []hubapi.Unlock{{ID: "start.first-drop", At: "2026-11-01"}, {ID: "start.hello-device", At: "2026-12-09"}, {ID: "secret.night-owl", At: "2026-12-08"}},
				Progress:  map[string]int64{"devices.little-herd": 2, "devices.rise-and-shine": 90, "notify.1k": 0},
				Rarity:    map[string]float64{"start.first-drop": 98, "start.hello-device": 91, "secret.night-owl": 3},
				Instances: 2,
			},
			3,
			[]string{"start.hello-device", "secret.night-owl", "start.first-drop"},
			"Rise and Shine", "Night Owl",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := buildAchievements(hub.Cache{State: tt.state, Catalog: cat}, now)
			if v.Total != 7 || v.Unlocked != tt.unlocked {
				t.Fatalf("total %d, unlocked %d", v.Total, v.Unlocked)
			}
			recent := []string{}
			for _, a := range v.Recent {
				recent = append(recent, a.ID)
			}
			if !slices.Equal(recent, tt.recent) {
				t.Fatalf("recent = %v", recent)
			}
			if (v.Closest == nil && tt.closest != "") || (v.Closest != nil && v.Closest.Title != tt.closest) {
				t.Fatalf("closest = %+v", v.Closest)
			}
			if (v.Rarest == nil && tt.rarest != "") || (v.Rarest != nil && v.Rarest.Title != tt.rarest) {
				t.Fatalf("rarest = %+v", v.Rarest)
			}
			if v.Categories[0].ID != "all" || v.Categories[0].Count != 7 {
				t.Fatalf("categories = %+v", v.Categories)
			}
			for _, a := range v.Items {
				if a.ID == "secret.night-owl" && tt.unlocked == 0 && a.Title != "Hidden achievement" {
					t.Fatalf("hidden achievement revealed: %+v", a)
				}
			}
		})
	}
}
