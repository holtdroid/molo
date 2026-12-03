package reminders

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
)

type sharedCase struct {
	Name         string `json:"name"`
	Integrations string `json:"integrations"`
	Achievements *bool  `json:"achievements"`
	FirstRunAt   int64  `json:"firstRunAt"`
	Support      *struct {
		OneTimeAt    *int64  `json:"oneTimeAt"`
		Subscription *string `json:"subscription"`
	} `json:"support"`
	Busy       bool         `json:"busy"`
	Milestones *[]Milestone `json:"milestones"`
	Memory     struct {
		LastShownAt    *int64           `json:"lastShownAt"`
		LastVariant    *int             `json:"lastVariant"`
		Declines       int              `json:"declines"`
		SnoozedUntil   *int64           `json:"snoozedUntil"`
		Disabled       bool             `json:"disabled"`
		VariantShownAt map[string]int64 `json:"variantShownAt"`
	} `json:"memory"`
	Want struct {
		Show    bool  `json:"show"`
		Reason  Block `json:"reason"`
		Variant int   `json:"variant"`
	} `json:"want"`
}

func days(n *int64) *int64 {
	if n == nil {
		return nil
	}
	v := *n * Day
	return &v
}

func TestDecideSharedWithWeb(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/lib/support-card.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []sharedCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			in := Inputs{
				Now: 100 * Day, FirstRunAt: c.FirstRunAt * Day,
				IntegrationsOff: c.Integrations == "off", Achievements: c.Achievements == nil || *c.Achievements,
				Busy:       c.Busy,
				Milestones: []Milestone{{Variant: 4, At: 99}},
				Memory: Memory{
					LastShownAt: days(c.Memory.LastShownAt), LastVariant: c.Memory.LastVariant, Declines: c.Memory.Declines,
					SnoozedUntil: days(c.Memory.SnoozedUntil), Disabled: c.Memory.Disabled, VariantShownAt: map[string]int64{},
				},
			}
			if c.Support != nil {
				in.Support = Support{OneTimeAt: days(c.Support.OneTimeAt), Subscription: c.Support.Subscription}
			}
			if c.Milestones != nil {
				in.Milestones = *c.Milestones
			}
			for i := range in.Milestones {
				in.Milestones[i].At *= Day
			}
			for k, v := range c.Memory.VariantShownAt {
				in.Memory.VariantShownAt[k] = v * Day
			}
			got := Decide(in)
			if got.Show != c.Want.Show || got.Reason != c.Want.Reason || (got.Show && got.Milestone.Variant != c.Want.Variant) {
				t.Fatalf("got %+v, want %+v", got, c.Want)
			}
		})
	}
}

func TestIntervalDays(t *testing.T) {
	for declines, want := range map[int]int64{-1: 30, 0: 30, 1: 60, 2: 120, 3: 180, 9: 180} {
		if got := IntervalDays(declines); got != want {
			t.Errorf("IntervalDays(%d) = %d, want %d", declines, got, want)
		}
	}
}

func TestRemember(t *testing.T) {
	const now = 1000 * Day
	tests := []struct {
		name    string
		before  Memory
		action  Action
		variant int
		want    Memory
	}{
		{"shown", Memory{}, Shown, 4, Memory{LastShownAt: new(now), LastVariant: new(4), VariantShownAt: map[string]int64{"4": now}}},
		{"shown without variant", Memory{LastVariant: new(2)}, Shown, 0, Memory{LastShownAt: new(now), LastVariant: new(2)}},
		{"not now", Memory{Declines: 1}, NotNow, 4, Memory{Declines: 2}},
		{"close", Memory{}, Close, 4, Memory{Declines: 1}},
		{"primary resets declines", Memory{Declines: 2}, Primary, 4, Memory{}},
		{"snooze 90 days", Memory{}, Snooze, 4, Memory{SnoozedUntil: new(now + 90*Day)}},
		{"never", Memory{}, Never, 4, Memory{Disabled: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Remember(tt.before, tt.action, now, tt.variant); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s := NewStore(d, func() time.Time { return now })

	if err := s.Start(ctx, "0.1.0"); err != nil {
		t.Fatal(err)
	}
	first, err := s.FirstRunAt(ctx)
	if err != nil || first != now.UnixMilli() {
		t.Fatalf("first run = %d, %v", first, err)
	}
	now = now.Add(time.Hour)
	if err := s.Start(ctx, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMilestone(ctx, 4, "Pixel"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMilestone(ctx, 13, ""); err == nil {
		t.Fatal("variant 13 accepted")
	}
	mem, err := s.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := s.Milestones(ctx, first, mem)
	if err != nil {
		t.Fatal(err)
	}
	want := []Milestone{
		{Variant: MonthTogether, At: first + 30*Day},
		{Variant: 4, At: now.UnixMilli(), Device: "Pixel"},
		{Variant: UpdateNotice, At: now.UnixMilli()},
	}
	if !reflect.DeepEqual(ms, want) {
		t.Fatalf("milestones = %+v", ms)
	}

	if err := s.Act(ctx, Shown, 4); err != nil {
		t.Fatal(err)
	}
	if err := s.Act(ctx, NotNow, 4); err != nil {
		t.Fatal(err)
	}
	mem, err = s.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mem.Declines != 1 || mem.LastVariant == nil || *mem.LastVariant != 4 || mem.LastShownAt == nil {
		t.Fatalf("memory = %+v", mem)
	}
	ms, err = s.Milestones(ctx, first, mem)
	if err != nil || len(ms) != 2 {
		t.Fatalf("milestones after shown = %+v, %v", ms, err)
	}
}
