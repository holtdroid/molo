// Package counters keeps the anonymous daily counters for Molo Hub: per-UTC-day
// buckets of the fixed keys in hubapi, in the server's database.
package counters

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/db"
)

type Store struct {
	db      *db.DB
	now     func() time.Time
	enabled func(context.Context) bool
}

// New records only while enabled reports true; nil means always.
func New(d *db.DB, now func() time.Time, enabled func(context.Context) bool) *Store {
	if now == nil {
		now = time.Now
	}
	if enabled == nil {
		enabled = func(context.Context) bool { return true }
	}
	return &Store{db: d, now: now, enabled: enabled}
}

func (s *Store) today() string { return s.now().UTC().Format(time.DateOnly) }

// Add increments a counter key from hubapi.Counters for today.
func (s *Store) Add(ctx context.Context, key string, n int64) error {
	if !hubapi.KnownCounter(key) {
		return fmt.Errorf("counters: unknown counter %q", key)
	}
	if n <= 0 || !s.enabled(ctx) {
		return nil
	}
	return s.db.AddCounter(ctx, db.AddCounterParams{Date: s.today(), Key: key, Value: n})
}

// Gauge raises today's maximum of a gauge key from hubapi.Gauges.
func (s *Store) Gauge(ctx context.Context, key string, v int64) error {
	if !hubapi.KnownGauge(key) {
		return fmt.Errorf("counters: unknown gauge %q", key)
	}
	if v < 0 || !s.enabled(ctx) {
		return nil
	}
	return s.db.RaiseGauge(ctx, db.RaiseGaugeParams{Date: s.today(), Key: key, Value: v})
}

// Online marks today as a day the server ran.
func (s *Store) Online(ctx context.Context) error {
	if !s.enabled(ctx) {
		return nil
	}
	return s.db.MarkOnline(ctx, s.today())
}

// Pending is everything not sent yet, folded into at most hubapi.MaxDays days.
type Pending struct {
	Days   []hubapi.Day
	rows   []db.CounterDay
	online []string
}

func (s *Store) Pending(ctx context.Context) (Pending, error) {
	rows, err := s.db.ListCounterDays(ctx)
	if err != nil {
		return Pending{}, err
	}
	online, err := s.db.ListOnlineDays(ctx)
	if err != nil {
		return Pending{}, err
	}
	return Pending{Days: Fold(Days(rows, online), hubapi.MaxDays), rows: rows, online: online}, nil
}

// Sent forgets what a batch carried: counters are decreased by the sent
// amounts, so increments that landed meanwhile stay; gauges and online marks
// of past days go, today's stay until the day is over.
func (s *Store) Sent(ctx context.Context, p Pending) error {
	today := s.today()
	return s.db.Tx(ctx, func(q *db.Queries) error {
		for _, r := range p.rows {
			switch {
			case hubapi.KnownCounter(r.Key):
				if err := q.SubtractCounter(ctx, db.SubtractCounterParams{Value: r.Value, Date: r.Date, Key: r.Key}); err != nil {
					return err
				}
				if err := q.DeleteSpentCounter(ctx, db.DeleteSpentCounterParams{Date: r.Date, Key: r.Key}); err != nil {
					return err
				}
			case r.Date < today:
				if err := q.DeleteCounter(ctx, db.DeleteCounterParams{Date: r.Date, Key: r.Key}); err != nil {
					return err
				}
			}
		}
		for _, d := range p.online {
			if d < today {
				if err := q.DeleteOnlineDay(ctx, d); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Days groups rows into hubapi days sorted by date, dropping unknown keys.
func Days(rows []db.CounterDay, online []string) []hubapi.Day {
	byDate := map[string]*hubapi.Day{}
	day := func(date string) *hubapi.Day {
		d, ok := byDate[date]
		if !ok {
			d = &hubapi.Day{Date: date}
			byDate[date] = d
		}
		return d
	}
	for _, date := range online {
		day(date).Online = true
	}
	for _, r := range rows {
		switch {
		case hubapi.KnownCounter(r.Key) && r.Value > 0:
			d := day(r.Date)
			if d.Counters == nil {
				d.Counters = map[string]int64{}
			}
			d.Counters[r.Key] += r.Value
		case hubapi.KnownGauge(r.Key) && r.Value >= 0:
			d := day(r.Date)
			if d.Gauges == nil {
				d.Gauges = map[string]int64{}
			}
			d.Gauges[r.Key] = max(d.Gauges[r.Key], r.Value)
		}
	}
	out := make([]hubapi.Day, 0, len(byDate))
	for _, date := range slices.Sorted(maps.Keys(byDate)) {
		out = append(out, *byDate[date])
	}
	return out
}

// Fold keeps the newest limit days; everything older is summed into the
// oldest kept day, losing only the per-day split.
func Fold(days []hubapi.Day, limit int) []hubapi.Day {
	if limit < 1 || len(days) <= limit {
		return days
	}
	cut := len(days) - limit
	into := hubapi.Day{Date: days[cut].Date}
	for _, d := range days[:cut+1] {
		into.Online = into.Online || d.Online
		for k, v := range d.Counters {
			if into.Counters == nil {
				into.Counters = map[string]int64{}
			}
			into.Counters[k] += v
		}
		for k, v := range d.Gauges {
			if into.Gauges == nil {
				into.Gauges = map[string]int64{}
			}
			into.Gauges[k] = max(into.Gauges[k], v)
		}
	}
	return append([]hubapi.Day{into}, days[cut+1:]...)
}
