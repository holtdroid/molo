package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/hub"
)

const (
	AchievementsOn               = "on"
	AchievementsPaused           = "paused"
	AchievementsOff              = "off"
	AchievementsNeedsPersistence = "needs-persistence"

	syncTimeout = 5 * time.Second
	recentCount = 5
)

type AchievementProgress struct {
	Label   string `json:"label"`
	Current int64  `json:"current"`
	Target  int64  `json:"target"`
}

type Achievement struct {
	ID          string               `json:"id"`
	Category    string               `json:"category" enum:"getting-started,devices,uptime,notifications,agents,snapshots,developer,community,hidden"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Rarity      float64              `json:"rarity" doc:"percent of active Molo IDs that have it; 0 while Hub has too few to tell"`
	Hidden      bool                 `json:"hidden"`
	UnlockedAt  string               `json:"unlockedAt,omitempty" format:"date"`
	Progress    *AchievementProgress `json:"progress,omitempty"`
}

type AchievementCategoryCount struct {
	ID    string `json:"id" enum:"all,getting-started,devices,uptime,notifications,agents,snapshots,developer,community,hidden"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type AchievementRarest struct {
	Title  string  `json:"title"`
	Rarity float64 `json:"rarity"`
}

type AchievementClosest struct {
	Title string `json:"title"`
	Left  string `json:"left"`
}

type AchievementsView struct {
	State        string                     `json:"state" enum:"on,paused,off,needs-persistence" doc:"paused: switched off in Settings; off: MOLO_INTEGRATIONS=off; needs-persistence: no Molo ID without sqlite or MOLO_IDENTITY"`
	ID           string                     `json:"id,omitempty"`
	Total        int                        `json:"total"`
	Unlocked     int                        `json:"unlocked"`
	LastSyncedAt *time.Time                 `json:"lastSyncedAt,omitempty"`
	MergedInto   string                     `json:"mergedInto,omitempty" doc:"Hub says this Molo ID was merged into another; enter its phrase to keep earning"`
	Servers      int                        `json:"servers" doc:"servers that sent batches for this Molo ID in the last 30 days"`
	ThisWeek     int                        `json:"thisWeek"`
	Rarest       *AchievementRarest         `json:"rarest,omitempty"`
	Closest      *AchievementClosest        `json:"closest,omitempty"`
	MoloSays     string                     `json:"moloSays,omitempty"`
	Categories   []AchievementCategoryCount `json:"categories" nullable:"false"`
	Recent       []Achievement              `json:"recent" nullable:"false"`
	Items        []Achievement              `json:"items" nullable:"false"`
}

type LastBatch struct {
	SentAt *time.Time `json:"sentAt,omitempty"`
	Batch  string     `json:"batch,omitempty" doc:"the last batch sent to Molo Hub, byte for byte"`
}

var categories = []struct{ hub, id, label string }{
	{"start", "getting-started", "Getting started"},
	{"devices", "devices", "Devices"},
	{"uptime", "uptime", "Uptime"},
	{"notifications", "notifications", "Notifications"},
	{"agents", "agents", "Agents & skills"},
	{"storage", "snapshots", "Snapshots"},
	{"dev", "developer", "Developer"},
	{"community", "community", "Community"},
	{"secret", "hidden", "Hidden"},
}

func category(hubCategory string) (string, bool) {
	for _, c := range categories {
		if c.hub == hubCategory {
			return c.id, true
		}
	}
	return "", false
}

func progressLabel(unit string) string {
	if unit == "" {
		return "Progress"
	}
	return strings.ToUpper(unit[:1]) + unit[1:]
}

// buildAchievements turns Hub's catalog and state into the page; Hub decides
// what is unlocked, the server only shows it.
func buildAchievements(cache hub.Cache, now time.Time) AchievementsView {
	v := AchievementsView{State: AchievementsOn, Servers: 1, Categories: []AchievementCategoryCount{}, Recent: []Achievement{}, Items: []Achievement{}}
	if !cache.SyncedAt.IsZero() {
		at := cache.SyncedAt
		v.LastSyncedAt = &at
	}
	v.MergedInto = cache.MergedInto
	st := cache.State
	if st == nil {
		st = &hubapi.State{}
	}
	v.Servers = max(1, st.Instances)
	unlocked := map[string]string{}
	for _, u := range st.Unlocked {
		unlocked[u.ID] = u.At
	}
	weekAgo := now.UTC().AddDate(0, 0, -7).Format(time.DateOnly)
	bestRatio := -1.0
	counts := map[string]int{}
	for _, a := range cache.Catalog.Achievements {
		at, got := unlocked[a.ID]
		cat, ok := category(a.Category)
		if !ok || (a.Retired && !got) {
			continue
		}
		item := Achievement{ID: a.ID, Category: cat, Title: a.Name, Description: a.Description, Rarity: st.Rarity[a.ID], Hidden: a.Hidden, UnlockedAt: at}
		switch {
		case got:
			v.Unlocked++
			if at >= weekAgo {
				v.ThisWeek++
			}
			if item.Rarity > 0 && (v.Rarest == nil || item.Rarity < v.Rarest.Rarity) {
				v.Rarest = &AchievementRarest{Title: item.Title, Rarity: item.Rarity}
			}
		case a.Hidden:
			item.Title, item.Description = "Hidden achievement", "Keep using Molo to reveal it."
		case a.Target > 0:
			cur := min(st.Progress[a.ID], a.Target)
			item.Progress = &AchievementProgress{Label: progressLabel(a.Unit), Current: cur, Target: a.Target}
			if ratio := float64(cur) / float64(a.Target); cur > 0 && ratio > bestRatio {
				bestRatio = ratio
				unit := a.Unit
				if unit == "" {
					unit = "more"
				}
				v.Closest = &AchievementClosest{Title: a.Name, Left: fmt.Sprintf("%d %s to go", a.Target-cur, unit)}
			}
		}
		counts[cat]++
		v.Items = append(v.Items, item)
	}
	v.Total = len(v.Items)
	v.Categories = append(v.Categories, AchievementCategoryCount{ID: "all", Label: "All", Count: v.Total})
	for _, c := range categories {
		if counts[c.id] > 0 {
			v.Categories = append(v.Categories, AchievementCategoryCount{ID: c.id, Label: c.label, Count: counts[c.id]})
		}
	}
	for _, it := range v.Items {
		if it.UnlockedAt != "" {
			v.Recent = append(v.Recent, it)
		}
	}
	slices.SortStableFunc(v.Recent, func(a, b Achievement) int { return cmp.Compare(b.UnlockedAt, a.UnlockedAt) })
	v.Recent = v.Recent[:min(len(v.Recent), recentCount)]
	return v
}

func (s *Server) achievementsState(ctx context.Context) (string, error) {
	st, err := s.opts.Integrations.State(ctx)
	switch {
	case err != nil:
		return "", err
	case !st.Enabled:
		return AchievementsOff, nil
	case !st.Achievements:
		return AchievementsPaused, nil
	case s.opts.Identity.Current() == nil:
		return AchievementsNeedsPersistence, nil
	}
	return AchievementsOn, nil
}

func (s *Server) achievements(ctx context.Context) (*struct{ Body AchievementsView }, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	state, err := s.achievementsState(ctx)
	if err != nil {
		return nil, err
	}
	if state != AchievementsOn {
		return &struct{ Body AchievementsView }{AchievementsView{State: state, Categories: []AchievementCategoryCount{}, Recent: []Achievement{}, Items: []Achievement{}}}, nil
	}
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	if err := s.opts.Hub.Sync(syncCtx, true); err != nil {
		s.opts.Logger.Warn("molo hub sync failed", "err", err)
	}
	cancel()
	cache, err := s.opts.Hub.Cached(ctx)
	if err != nil {
		return nil, err
	}
	v := buildAchievements(cache, s.opts.Now())
	v.ID = s.opts.Identity.Current().ID()
	return &struct{ Body AchievementsView }{v}, nil
}

func (s *Server) registerAchievements(api huma.API) {
	tags := []string{"achievements"}

	huma.Register(api, huma.Operation{
		OperationID: "getAchievements", Method: http.MethodGet, Path: "/api/v1/achievements", Tags: tags, Security: signedIn,
		Summary: "Catalog, unlocks and progress from Molo Hub; opening it syncs early, at most every 10 minutes",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body AchievementsView }, error) {
		return s.achievements(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "syncAchievements", Method: http.MethodPost, Path: "/api/v1/achievements/sync", Tags: tags, Security: signedIn,
		Summary: "Send pending counters to Molo Hub now, at most every 10 minutes",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body AchievementsView }, error) {
		return s.achievements(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "getLastBatch", Method: http.MethodGet, Path: "/api/v1/achievements/last-batch", Tags: tags, Security: signedIn,
		Summary: "What was sent to Molo Hub last time, as sent",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body LastBatch }, error) {
		if _, err := s.session(ctx); err != nil {
			return nil, err
		}
		raw, at, err := s.opts.Hub.LastBatch(ctx)
		if err != nil {
			return nil, err
		}
		out := LastBatch{Batch: string(raw)}
		if !at.IsZero() {
			out.SentAt = &at
		}
		return &struct{ Body LastBatch }{out}, nil
	})
}
