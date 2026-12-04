package scheduler

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	KindCron  = "cron"
	KindEvery = "every"

	MinInterval = 15 * time.Minute
	MaxInterval = 31 * 24 * time.Hour
)

// Spec is when a schedule fires: a 5-field cron expression (minute, hour,
// day of month, month, day of week) in a time zone, or a fixed interval.
type Spec struct {
	Kind  string
	Expr  string
	TZ    string
	every time.Duration
	loc   *time.Location
	f     [5]uint64
	anyD  bool
	anyW  bool
}

var fieldRange = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}

var monthNames = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

var dayNames = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// Parse reads a schedule and refuses one that may fire more often than
// every 15 minutes.
func Parse(kind, expr, tz string) (Spec, error) {
	s := Spec{Kind: kind, Expr: strings.Join(strings.Fields(expr), " "), TZ: strings.TrimSpace(tz), loc: time.UTC}
	if s.TZ != "" {
		loc, err := time.LoadLocation(s.TZ)
		if err != nil || s.TZ == "Local" {
			return Spec{}, fmt.Errorf("tz %q: an IANA time zone such as Europe/Berlin", s.TZ)
		}
		s.loc = loc
	}
	switch kind {
	case KindEvery:
		d, err := parseEvery(s.Expr)
		if err != nil {
			return Spec{}, fmt.Errorf("every %q: a duration such as 30m, 6h, 24h or 1d", s.Expr)
		}
		if d < MinInterval || d > MaxInterval {
			return Spec{}, fmt.Errorf("every: from %s to %s", MinInterval, "744h")
		}
		s.every = d
		return s, nil
	case KindCron:
		fields := strings.Fields(s.Expr)
		if len(fields) != 5 {
			return Spec{}, errors.New("cron: 5 fields, minute hour day-of-month month day-of-week, such as 0 9 * * 1-5")
		}
		for i, field := range fields {
			bits, err := parseField(field, i)
			if err != nil {
				return Spec{}, fmt.Errorf("cron field %d %q: %w", i+1, field, err)
			}
			s.f[i] = bits
		}
		if s.f[4]&(1<<7) != 0 {
			s.f[4] |= 1
		}
		s.anyD, s.anyW = fields[2] == "*", fields[4] == "*"
		if gap := s.minGap(); gap < MinInterval {
			return Spec{}, fmt.Errorf("cron fires %s apart at times; schedules run at most every %s", gap, MinInterval)
		}
		if _, ok := s.next(time.Date(2026, 1, 1, 0, 0, 0, 0, s.loc)); !ok {
			return Spec{}, errors.New("cron never fires")
		}
		return s, nil
	}
	return Spec{}, fmt.Errorf("kind %q: cron or every", kind)
}

func parseEvery(expr string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(expr, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, err
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(expr)
}

func parseField(field string, i int) (uint64, error) {
	lo, hi := fieldRange[i][0], fieldRange[i][1]
	var bits uint64
	for part := range strings.SplitSeq(field, ",") {
		rng, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("step %q", stepText)
			}
			step = n
		}
		a, b := lo, hi
		if rng != "*" {
			from, to, isRange := strings.Cut(rng, "-")
			var err error
			if a, err = value(from, i); err != nil {
				return 0, err
			}
			b = a
			if isRange {
				if b, err = value(to, i); err != nil {
					return 0, err
				}
			} else if hasStep {
				b = hi
			}
		}
		if a < lo || b > hi || a > b {
			return 0, fmt.Errorf("values from %d to %d", lo, hi)
		}
		for v := a; v <= b; v += step {
			bits |= 1 << v
		}
	}
	return bits, nil
}

func value(s string, i int) (int, error) {
	names := map[int]map[string]int{3: monthNames, 4: dayNames}[i]
	if v, ok := names[strings.ToLower(s)]; ok {
		return v, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	return n, nil
}

func (s Spec) String() string {
	out := s.Kind + " " + s.Expr
	if s.TZ != "" {
		out += " (" + s.TZ + ")"
	}
	return out
}

// Next is the first firing strictly after t; an interval counts from t,
// the moment the schedule was approved or last fired.
func (s Spec) Next(t time.Time) time.Time {
	if s.Kind == KindEvery {
		return t.Add(s.every)
	}
	n, _ := s.next(t)
	return n
}

func (s Spec) has(i, v int) bool { return s.f[i]&(1<<v) != 0 }

func (s Spec) dayMatches(t time.Time) bool {
	d, w := s.has(2, t.Day()), s.has(4, int(t.Weekday()))
	switch {
	case s.anyD && s.anyW:
		return true
	case s.anyD:
		return w
	case s.anyW:
		return d
	}
	return d || w
}

func (s Spec) next(after time.Time) (time.Time, bool) {
	t := after.In(s.loc).Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		switch {
		case !s.has(3, int(t.Month())):
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, s.loc)
		case !s.dayMatches(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, s.loc)
		case !s.has(1, t.Hour()):
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, s.loc)
		case !s.has(0, t.Minute()):
			t = t.Add(time.Minute)
		default:
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func (s Spec) minGap() time.Duration {
	t := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	end := t.AddDate(0, 0, 8)
	prev, ok := s.next(t.Add(-time.Minute))
	if !ok {
		return MaxInterval
	}
	gap := MaxInterval
	for range 2000 {
		n, ok := s.next(prev)
		if !ok || n.After(end) {
			break
		}
		gap = min(gap, n.Sub(prev))
		prev = n
	}
	return gap
}
