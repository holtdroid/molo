// Package hubapi is the Molo Hub v1 protocol shared by the Molo server and
// molo-hub: request and response bodies, counter keys and request signing.
package hubapi

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	Version    = 1
	MaxDays    = 90
	MaxBodyLen = 64 << 10

	PathBatches = "/v1/batches"
	PathCatalog = "/v1/catalog"
	PathSupport = "/v1/support"
	PathMerges  = "/v1/merges"
)

func PathState(id string) string  { return "/v1/ids/" + id + "/state" }
func PathExport(id string) string { return "/v1/ids/" + id + "/export" }
func PathID(id string) string     { return "/v1/ids/" + id }

var Counters = []string{
	"devices.created", "devices.deleted", "devices.online_minutes", "devices.wakeups",
	"devices.image_updates", "devices.update_rollbacks", "devices.reconcile_recoveries", "devices.eco_minutes",
	"apps.installed",
	"screen.sessions", "screen.minutes", "screen.sessions_night",
	"clipboard.syncs",
	"clients.paired", "clients.pwa_installs",
	"notifications.captured", "notifications.forwarded", "notifications.replied", "notifications.dismissed", "notifications.digests",
	"mcp.calls", "mcp.agent_minutes", "mcp.actions", "mcp.takeovers",
	"skills.created", "skills.runs_ok", "skills.runs_failed", "skills.repaired",
	"snapshots.created", "snapshots.restored", "snapshots.restore_cancelled",
	"backups.exported", "backups.imported",
	"storage.critical_events",
	"dev.webview_sessions", "dev.frida_runs", "dev.logcat_opens", "dev.crashes_viewed", "dev.traffic_rules", "dev.routes_simulated",
	"panel.mascot_pokes", "panel.dark_theme",
}

var Gauges = []string{"devices.count", "devices.shade_only", "uptime.longest_device_days"}

func KnownCounter(key string) bool { return slices.Contains(Counters, key) }
func KnownGauge(key string) bool   { return slices.Contains(Gauges, key) }

type Batch struct {
	V        int        `json:"v"`
	Instance string     `json:"instance"`
	Seq      int64      `json:"seq"`
	Server   ServerInfo `json:"server"`
	Days     []Day      `json:"days"`
}

type ServerInfo struct {
	Version string `json:"version"`
	Catalog int    `json:"catalog"`
}

type Day struct {
	Date     string           `json:"date"`
	Online   bool             `json:"online"`
	Counters map[string]int64 `json:"counters,omitempty"`
	Gauges   map[string]int64 `json:"gauges,omitempty"`
}

// Validate checks what a server must never send; the hub drops unknown keys
// on its side as well.
func (b Batch) Validate() error {
	if b.V != Version {
		return fmt.Errorf("hubapi: version %d", b.V)
	}
	if b.Instance == "" || b.Seq < 1 {
		return errors.New("hubapi: instance and seq are required")
	}
	if len(b.Days) == 0 || len(b.Days) > MaxDays {
		return fmt.Errorf("hubapi: a batch holds 1 to %d days", MaxDays)
	}
	seen := map[string]bool{}
	for _, d := range b.Days {
		if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
			return fmt.Errorf("hubapi: date %q", d.Date)
		}
		if seen[d.Date] {
			return fmt.Errorf("hubapi: date %s twice", d.Date)
		}
		seen[d.Date] = true
		for k, v := range d.Counters {
			if !KnownCounter(k) || v <= 0 {
				return fmt.Errorf("hubapi: counter %s=%d", k, v)
			}
		}
		for k, v := range d.Gauges {
			if !KnownGauge(k) || v < 0 {
				return fmt.Errorf("hubapi: gauge %s=%d", k, v)
			}
		}
	}
	return nil
}

type Unlock struct {
	ID string `json:"id"`
	At string `json:"at"`
}

type BatchResponse struct {
	ServerTime time.Time `json:"serverTime"`
	Accepted   bool      `json:"accepted"`
	Unlocked   []Unlock  `json:"unlocked"`
	Catalog    int       `json:"catalog"`
	RetryAfter *int      `json:"retryAfter"`
	Dropped    []string  `json:"dropped,omitempty"`
}

type Merge struct {
	V     int       `json:"v"`
	From  string    `json:"from"`
	Into  string    `json:"into"`
	At    time.Time `json:"at"`
	Nonce string    `json:"nonce"`
}

type ErrorResponse struct {
	ServerTime time.Time `json:"serverTime"`
	Error      string    `json:"error"`
	Into       string    `json:"into,omitempty"`
	RetryAfter *int      `json:"retryAfter,omitempty"`
	Dropped    []string  `json:"dropped,omitempty"`
}

type Achievement struct {
	ID          string `json:"id"`
	Version     int    `json:"version"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
	Series      string `json:"series,omitempty"`
	Tier        int    `json:"tier,omitempty"`
	Target      int64  `json:"target,omitempty"`
	Unit        string `json:"unit,omitempty"`
	Retired     bool   `json:"retired,omitempty"`
}

type Catalog struct {
	Version      int           `json:"version"`
	Achievements []Achievement `json:"achievements"`
}

const (
	SubscriptionActive   = "active"
	SubscriptionInactive = "inactive"
)

type Support struct {
	OneTimeAt    string `json:"oneTimeAt,omitempty"`
	Subscription string `json:"subscription,omitempty"`
	Months       int    `json:"months"`
}

type State struct {
	ServerTime time.Time          `json:"serverTime"`
	Catalog    int                `json:"catalog"`
	Unlocked   []Unlock           `json:"unlocked"`
	Progress   map[string]int64   `json:"progress,omitempty"`
	Rarity     map[string]float64 `json:"rarity,omitempty"`
	Instances  int                `json:"instances"`
	Support    Support            `json:"support"`
}

type SupportInfo struct {
	SiteURL     string `json:"siteUrl"`
	SponsorsURL string `json:"sponsorsUrl,omitempty"`
	Tips        []int  `json:"tips"`
	Monthly     []int  `json:"monthly"`
}
