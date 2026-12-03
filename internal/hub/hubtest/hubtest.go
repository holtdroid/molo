// Package hubtest is a fake Molo Hub for tests: signed batches, lifetime
// sums, a small catalog, state and support info.
package hubtest

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holtdroid/molo/hubapi"
)

// Rule unlocks an achievement when the lifetime sum of a counter, or the
// maximum of a gauge, reaches the achievement's target. An empty key unlocks
// on the first batch.
type Rule struct {
	Key string
}

type Hub struct {
	*httptest.Server

	mu      sync.Mutex
	now     func() time.Time
	Catalog hubapi.Catalog
	Rules   map[string]Rule
	Info    hubapi.SupportInfo
	Support map[string]hubapi.Support
	Rarity  map[string]float64
	// Fail makes every request answer with this status while non-zero.
	Fail     int
	Batches  []hubapi.Batch
	Requests []string

	sums     map[string]map[string]int64
	unlocked map[string][]hubapi.Unlock
	seen     map[string]bool
	insts    map[string]map[string]bool
}

func DefaultCatalog() (hubapi.Catalog, map[string]Rule) {
	return hubapi.Catalog{Version: 1, Achievements: []hubapi.Achievement{
		{ID: "start.first-drop", Version: 1, Category: "start", Name: "First Drop", Description: "Start your Molo server for the first time."},
		{ID: "start.hello-device", Version: 1, Category: "start", Name: "Hello, Device", Description: "Create your first device.", Target: 1, Unit: "devices"},
		{ID: "devices.little-herd", Version: 1, Category: "devices", Name: "A Little Herd", Description: "Run 3 devices on one server.", Target: 3, Unit: "devices"},
		{ID: "devices.rise-and-shine", Version: 1, Category: "devices", Name: "Rise and Shine", Description: "Wake on-demand devices 100 times.", Target: 100, Unit: "wake-ups"},
		{ID: "notify.1k", Version: 1, Category: "notifications", Name: "1,000 Pings Delivered", Description: "Forward 1,000 notifications.", Target: 1000, Unit: "notifications"},
		{ID: "secret.night-owl", Version: 1, Category: "secret", Name: "Night Owl", Description: "Open a device screen between 2 and 5 a.m.", Hidden: true, Target: 1},
		{ID: "community.glass-of-milk", Version: 1, Category: "community", Name: "Glass of Milk", Description: "You supported Molo once. Thank you, truly."},
	}}, map[string]Rule{
		"start.first-drop":       {},
		"start.hello-device":     {Key: "devices.created"},
		"devices.little-herd":    {Key: "devices.count"},
		"devices.rise-and-shine": {Key: "devices.wakeups"},
		"notify.1k":              {Key: "notifications.forwarded"},
		"secret.night-owl":       {Key: "screen.sessions_night"},
	}
}

func New(now func() time.Time) *Hub {
	if now == nil {
		now = time.Now
	}
	cat, rules := DefaultCatalog()
	h := &Hub{
		now: now, Catalog: cat, Rules: rules,
		Info: hubapi.SupportInfo{
			SiteURL: "https://molo.example.dev/support", SponsorsURL: "https://github.com/sponsors/molo-example",
			Tips: []int{3, 5, 15}, Monthly: []int{3, 5, 10},
		},
		Support:  map[string]hubapi.Support{},
		Rarity:   map[string]float64{"start.first-drop": 98.5, "start.hello-device": 91, "devices.little-herd": 34.2, "notify.1k": 12.5},
		sums:     map[string]map[string]int64{},
		unlocked: map[string][]hubapi.Unlock{},
		seen:     map[string]bool{},
		insts:    map[string]map[string]bool{},
	}
	h.Server = httptest.NewServer(http.HandlerFunc(h.serve))
	return h
}

// Set changes the hub's fields while no request is served.
func (h *Hub) Set(fn func(*Hub)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h)
}

func (h *Hub) write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Hub) fail(w http.ResponseWriter, status int, msg string) {
	h.write(w, status, hubapi.ErrorResponse{ServerTime: h.now().UTC(), Error: msg})
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Requests = append(h.Requests, r.Method+" "+r.URL.Path)
	if h.Fail != 0 {
		h.fail(w, h.Fail, "failing on purpose")
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == hubapi.PathCatalog:
		h.write(w, http.StatusOK, h.Catalog)
	case r.Method == http.MethodGet && r.URL.Path == hubapi.PathSupport:
		h.write(w, http.StatusOK, h.Info)
	case r.Method == http.MethodPost && r.URL.Path == hubapi.PathBatches:
		h.batch(w, r, body)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/ids/") && strings.HasSuffix(r.URL.Path, "/state"):
		h.state(w, r, body)
	default:
		h.fail(w, http.StatusNotFound, "not found")
	}
}

func (h *Hub) verify(w http.ResponseWriter, r *http.Request, body []byte) (string, bool) {
	id, err := hubapi.Verify(r, body, h.now())
	if err != nil {
		h.fail(w, http.StatusUnauthorized, err.Error())
		return "", false
	}
	return id, true
}

func (h *Hub) batch(w http.ResponseWriter, r *http.Request, body []byte) {
	id, ok := h.verify(w, r, body)
	if !ok {
		return
	}
	var b hubapi.Batch
	if err := json.Unmarshal(body, &b); err != nil || b.Validate() != nil {
		h.fail(w, http.StatusBadRequest, "invalid batch")
		return
	}
	key := fmt.Sprintf("%s/%d", b.Instance, b.Seq)
	if h.seen[key] {
		h.fail(w, http.StatusConflict, "duplicate batch")
		return
	}
	h.seen[key] = true
	h.Batches = append(h.Batches, b)
	if h.insts[id] == nil {
		h.insts[id] = map[string]bool{}
	}
	h.insts[id][b.Instance] = true
	sums := h.sums[id]
	if sums == nil {
		sums = map[string]int64{}
		h.sums[id] = sums
	}
	for _, d := range b.Days {
		for k, v := range d.Counters {
			sums[k] += v
		}
		for k, v := range d.Gauges {
			sums[k] = max(sums[k], v)
		}
	}
	today := h.now().UTC().Format(time.DateOnly)
	var fresh []hubapi.Unlock
	for _, a := range h.Catalog.Achievements {
		rule, ok := h.Rules[a.ID]
		if !ok || h.has(id, a.ID) || (rule.Key != "" && sums[rule.Key] < a.Target) {
			continue
		}
		u := hubapi.Unlock{ID: a.ID, At: today}
		h.unlocked[id] = append(h.unlocked[id], u)
		fresh = append(fresh, u)
	}
	h.write(w, http.StatusOK, hubapi.BatchResponse{ServerTime: h.now().UTC(), Accepted: true, Unlocked: fresh, Catalog: h.Catalog.Version})
}

func (h *Hub) has(id, achievement string) bool {
	return slices.ContainsFunc(h.unlocked[id], func(u hubapi.Unlock) bool { return u.ID == achievement })
}

func (h *Hub) state(w http.ResponseWriter, r *http.Request, body []byte) {
	id, ok := h.verify(w, r, body)
	if !ok {
		return
	}
	if r.URL.Path != hubapi.PathState(id) {
		h.fail(w, http.StatusForbidden, "not your state")
		return
	}
	progress := map[string]int64{}
	for _, a := range h.Catalog.Achievements {
		if rule, ok := h.Rules[a.ID]; ok && rule.Key != "" {
			progress[a.ID] = min(h.sums[id][rule.Key], a.Target)
		}
	}
	h.write(w, http.StatusOK, hubapi.State{
		ServerTime: h.now().UTC(), Catalog: h.Catalog.Version,
		Unlocked: append([]hubapi.Unlock{}, h.unlocked[id]...), Progress: progress, Rarity: h.Rarity,
		Instances: len(h.insts[id]), Support: h.Support[id],
	})
}

// Sums returns the lifetime sums Hub holds for a Molo ID.
func (h *Hub) Sums(id string) map[string]int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.sums[id])
}
