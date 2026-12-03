package counters

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/db"
)

func TestDays(t *testing.T) {
	tests := []struct {
		name   string
		rows   []db.CounterDay
		online []string
		want   []hubapi.Day
	}{
		{"empty", nil, nil, []hubapi.Day{}},
		{
			"counters and gauges",
			[]db.CounterDay{
				{Date: "2026-12-02", Key: "devices.created", Value: 2},
				{Date: "2026-12-02", Key: "devices.count", Value: 0},
				{Date: "2026-12-01", Key: "devices.wakeups", Value: 1},
			},
			[]string{"2026-12-02"},
			[]hubapi.Day{
				{Date: "2026-12-01", Counters: map[string]int64{"devices.wakeups": 1}},
				{Date: "2026-12-02", Online: true, Counters: map[string]int64{"devices.created": 2}, Gauges: map[string]int64{"devices.count": 0}},
			},
		},
		{
			"unknown and spent keys dropped",
			[]db.CounterDay{
				{Date: "2026-12-02", Key: "apps.names", Value: 3},
				{Date: "2026-12-02", Key: "devices.created", Value: 0},
			},
			nil,
			[]hubapi.Day{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Days(tt.rows, tt.online); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFold(t *testing.T) {
	day := func(date string, online bool, created, count int64) hubapi.Day {
		return hubapi.Day{Date: date, Online: online, Counters: map[string]int64{"devices.created": created}, Gauges: map[string]int64{"devices.count": count}}
	}
	days := []hubapi.Day{day("2026-01-01", true, 1, 5), day("2026-01-02", false, 2, 3), day("2026-01-03", false, 4, 1), day("2026-01-04", false, 8, 2)}
	tests := []struct {
		name  string
		limit int
		want  []hubapi.Day
	}{
		{"fits", 4, days},
		{"no limit", 0, days},
		{"two oldest folded", 3, []hubapi.Day{day("2026-01-02", true, 3, 5), days[2], days[3]}},
		{"all into one", 1, []hubapi.Day{day("2026-01-04", true, 15, 5)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Fold(days, tt.limit); !reflect.DeepEqual(got, tt.want) {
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
	now := time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC)
	enabled := true
	s := New(d, func() time.Time { return now }, func(context.Context) bool { return enabled })

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Online(ctx))
	must(s.Add(ctx, "devices.created", 2))
	must(s.Gauge(ctx, "devices.count", 2))
	must(s.Gauge(ctx, "devices.count", 1))
	if err := s.Add(ctx, "devices.count", 1); err == nil {
		t.Fatal("a gauge accepted as a counter")
	}
	if err := s.Gauge(ctx, "users.count", 1); err == nil {
		t.Fatal("unknown gauge accepted")
	}
	enabled = false
	must(s.Add(ctx, "devices.created", 100))
	enabled = true

	p, err := s.Pending(ctx)
	must(err)
	want := []hubapi.Day{{Date: "2026-12-02", Online: true, Counters: map[string]int64{"devices.created": 2}, Gauges: map[string]int64{"devices.count": 2}}}
	if !reflect.DeepEqual(p.Days, want) {
		t.Fatalf("pending = %+v", p.Days)
	}

	must(s.Add(ctx, "devices.created", 1))
	must(s.Sent(ctx, p))
	p2, err := s.Pending(ctx)
	must(err)
	want = []hubapi.Day{{Date: "2026-12-02", Online: true, Counters: map[string]int64{"devices.created": 1}, Gauges: map[string]int64{"devices.count": 2}}}
	if !reflect.DeepEqual(p2.Days, want) {
		t.Fatalf("after same-day send = %+v", p2.Days)
	}

	now = now.Add(2 * time.Hour)
	must(s.Add(ctx, "devices.wakeups", 1))
	must(s.Sent(ctx, p2))
	p3, err := s.Pending(ctx)
	must(err)
	want = []hubapi.Day{{Date: "2026-12-03", Counters: map[string]int64{"devices.wakeups": 1}}}
	if !reflect.DeepEqual(p3.Days, want) {
		t.Fatalf("after next-day send = %s", fmt.Sprint(p3.Days))
	}
}
