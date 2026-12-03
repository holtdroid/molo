// Package reminders decides when the web panel may show the support card
// (docs/monetization.md §4). Decide mirrors decideReminder in
// web/src/lib/support-card.ts; times are Unix milliseconds like there.
package reminders

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/db"
)

const (
	Day = int64(24 * time.Hour / time.Millisecond)

	GraceDays                     = 14
	SnoozeDays                    = 90
	SupportQuietDays              = 365
	UpdateNoticeDays              = 60
	DeclinesBeforeAnniversaryOnly = 3
	MonthTogetherDays             = 30

	AwakeDevice   = 6
	MonthTogether = 9
	Anniversary   = 10
	UpdateNotice  = 12
	Variants      = 12
)

var backoffDays = []int64{30, 60, 120, 180}

func IntervalDays(declines int) int64 {
	return backoffDays[min(max(declines, 0), len(backoffDays)-1)]
}

// Variants triggered by an unlocked achievement.
var unlockVariants = map[string]int{
	"notify.1k":                1,
	"notify.10k":               2,
	"notify.always-on-time":    3,
	"devices.little-herd":      4,
	"devices.big-dairy-energy": 5,
	"uptime.awake-30":          AwakeDevice,
	"agents.autopilot":         7,
	"agents.best-friend":       8,
	"uptime.molo-versary":      Anniversary,
}

func VariantFor(achievementID string) (int, bool) {
	v, ok := unlockVariants[achievementID]
	return v, ok
}

type Action string

const (
	Shown   Action = "shown"
	Primary Action = "primary"
	NotNow  Action = "not-now"
	Close   Action = "close"
	Snooze  Action = "snooze"
	Never   Action = "never"
)

type Memory struct {
	LastShownAt    *int64           `json:"lastShownAt,omitempty"`
	LastVariant    *int             `json:"lastVariant,omitempty"`
	Declines       int              `json:"declines"`
	SnoozedUntil   *int64           `json:"snoozedUntil,omitempty"`
	Disabled       bool             `json:"disabled"`
	VariantShownAt map[string]int64 `json:"variantShownAt"`
}

type Milestone struct {
	Variant int    `json:"variant" minimum:"1" maximum:"12"`
	At      int64  `json:"at"`
	Device  string `json:"device,omitempty"`
}

type Support struct {
	OneTimeAt    *int64  `json:"oneTimeAt,omitempty"`
	Subscription *string `json:"subscription" enum:"active,inactive"`
}

type Inputs struct {
	Now             int64
	FirstRunAt      int64
	IntegrationsOff bool
	Achievements    bool
	Support         Support
	Busy            bool
	Milestones      []Milestone
	Memory          Memory
}

type Block string

const (
	BlockIntegrationsOff Block = "integrations-off"
	BlockAchievementsOff Block = "achievements-off"
	BlockDisabled        Block = "disabled"
	BlockSupporter       Block = "supporter"
	BlockGracePeriod     Block = "grace-period"
	BlockSnoozed         Block = "snoozed"
	BlockCooldown        Block = "cooldown"
	BlockBusy            Block = "busy"
	BlockNoMilestone     Block = "no-milestone"
)

type Decision struct {
	Show      bool
	Reason    Block
	Milestone Milestone
}

func supporter(s Support, now int64) bool {
	if s.Subscription != nil && *s.Subscription == hubapi.SubscriptionActive {
		return true
	}
	return s.OneTimeAt != nil && now-*s.OneTimeAt < SupportQuietDays*Day
}

func eligible(m Milestone, mem Memory, now int64) bool {
	if mem.LastVariant != nil && m.Variant == *mem.LastVariant {
		return false
	}
	if mem.Declines >= DeclinesBeforeAnniversaryOnly && m.Variant != Anniversary {
		return false
	}
	if m.Variant == UpdateNotice {
		if last, ok := mem.VariantShownAt[strconv.Itoa(UpdateNotice)]; ok && now-last < UpdateNoticeDays*Day {
			return false
		}
	}
	return true
}

// Decide applies the rules the server can know; the panel adds the role, the
// page and what is open in the browser.
func Decide(in Inputs) Decision {
	no := func(b Block) Decision { return Decision{Reason: b} }
	now, mem := in.Now, in.Memory
	switch {
	case in.IntegrationsOff:
		return no(BlockIntegrationsOff)
	case !in.Achievements:
		return no(BlockAchievementsOff)
	case mem.Disabled:
		return no(BlockDisabled)
	case supporter(in.Support, now):
		return no(BlockSupporter)
	case now-in.FirstRunAt < GraceDays*Day:
		return no(BlockGracePeriod)
	case mem.SnoozedUntil != nil && now < *mem.SnoozedUntil:
		return no(BlockSnoozed)
	case mem.LastShownAt != nil && now-*mem.LastShownAt < IntervalDays(mem.Declines)*Day:
		return no(BlockCooldown)
	case in.Busy:
		return no(BlockBusy)
	}
	ms := slices.SortedStableFunc(slices.Values(in.Milestones), func(a, b Milestone) int { return cmp.Compare(a.At, b.At) })
	for _, m := range ms {
		if m.At <= now && eligible(m, mem, now) {
			return Decision{Show: true, Milestone: m}
		}
	}
	return no(BlockNoMilestone)
}

// Remember mirrors remember in web/src/lib/support-card.ts.
func Remember(mem Memory, action Action, now int64, variant int) Memory {
	switch action {
	case Shown:
		mem.LastShownAt = &now
		if variant > 0 {
			mem.LastVariant = &variant
			shown := maps.Clone(mem.VariantShownAt)
			if shown == nil {
				shown = map[string]int64{}
			}
			shown[strconv.Itoa(variant)] = now
			mem.VariantShownAt = shown
		}
	case Primary:
		mem.Declines = 0
	case NotNow, Close:
		mem.Declines++
	case Snooze:
		until := now + SnoozeDays*Day
		mem.SnoozedUntil = &until
	case Never:
		mem.Disabled = true
	}
	return mem
}

const (
	keyMemory     = "reminders.memory"
	keyFirstRunAt = "server.firstRunAt"
	keyVersion    = "server.version"
)

var ErrVariant = errors.New("reminders: unknown variant")

// Store keeps the memory, the first-run time and pending milestones in the
// server's database, so two tabs or browsers never get a card each.
type Store struct {
	db  *db.DB
	now func() time.Time
}

func NewStore(d *db.DB, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{db: d, now: now}
}

func (s *Store) ms() int64 { return s.now().UnixMilli() }

// Start records the first run and queues the update notice when the server
// version changed since the last start.
func (s *Store) Start(ctx context.Context, version string) error {
	if _, err := s.FirstRunAt(ctx); err != nil {
		return err
	}
	prev, err := s.db.GetSetting(ctx, keyVersion)
	switch {
	case db.IsNotFound(err):
	case err != nil:
		return err
	case prev != version:
		if err := s.AddMilestone(ctx, UpdateNotice, ""); err != nil {
			return err
		}
	}
	return s.db.PutSetting(ctx, db.PutSettingParams{Key: keyVersion, Value: version})
}

func (s *Store) FirstRunAt(ctx context.Context) (int64, error) {
	v, err := s.db.GetSetting(ctx, keyFirstRunAt)
	if err == nil {
		return strconv.ParseInt(v, 10, 64)
	}
	if !db.IsNotFound(err) {
		return 0, err
	}
	at := s.ms()
	return at, s.db.PutSetting(ctx, db.PutSettingParams{Key: keyFirstRunAt, Value: strconv.FormatInt(at, 10)})
}

func (s *Store) Memory(ctx context.Context) (Memory, error) {
	mem := Memory{VariantShownAt: map[string]int64{}}
	v, err := s.db.GetSetting(ctx, keyMemory)
	if db.IsNotFound(err) {
		return mem, nil
	}
	if err != nil {
		return mem, err
	}
	if err := json.Unmarshal([]byte(v), &mem); err != nil {
		return mem, err
	}
	if mem.VariantShownAt == nil {
		mem.VariantShownAt = map[string]int64{}
	}
	return mem, nil
}

func (s *Store) AddMilestone(ctx context.Context, variant int, device string) error {
	if variant < 1 || variant > Variants {
		return ErrVariant
	}
	var d *string
	if device != "" {
		d = &device
	}
	return s.db.AddMilestone(ctx, db.AddMilestoneParams{Variant: int64(variant), At: s.now(), Device: d})
}

// Milestones are the queued ones plus "one month together", until shown.
func (s *Store) Milestones(ctx context.Context, firstRunAt int64, mem Memory) ([]Milestone, error) {
	rows, err := s.db.ListMilestones(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Milestone, 0, len(rows)+1)
	if _, shown := mem.VariantShownAt[strconv.Itoa(MonthTogether)]; !shown {
		out = append(out, Milestone{Variant: MonthTogether, At: firstRunAt + MonthTogetherDays*Day})
	}
	for _, r := range rows {
		m := Milestone{Variant: int(r.Variant), At: r.At.UnixMilli()}
		if r.Device != nil {
			m.Device = *r.Device
		}
		out = append(out, m)
	}
	return out, nil
}

// Act records what the panel did with a card; a shown card's milestone is
// used up.
func (s *Store) Act(ctx context.Context, action Action, variant int) error {
	if variant < 0 || variant > Variants {
		return ErrVariant
	}
	mem, err := s.Memory(ctx)
	if err != nil {
		return err
	}
	mem = Remember(mem, action, s.ms(), variant)
	raw, err := json.Marshal(mem)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(q *db.Queries) error {
		if action == Shown && variant > 0 {
			if err := q.DeleteMilestone(ctx, int64(variant)); err != nil {
				return err
			}
		}
		return q.PutSetting(ctx, db.PutSettingParams{Key: keyMemory, Value: string(raw)})
	})
}
