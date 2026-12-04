package scheduler_test

import (
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/scheduler"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseRejects(t *testing.T) {
	tests := []struct{ kind, expr, tz, want string }{
		{"cron", "* * * * *", "", "15m0s"},
		{"cron", "*/10 * * * *", "", "at most every"},
		{"cron", "0,55 * * * *", "", "5m0s apart"},
		{"cron", "0 9 * *", "", "5 fields"},
		{"cron", "60 * * * *", "", "values from 0 to 59"},
		{"cron", "0 9 31 2 *", "", "never fires"},
		{"cron", "0 9 * * mon", "Mars/Olympus", "time zone"},
		{"every", "5m", "", "from 15m0s"},
		{"every", "soon", "", "a duration"},
		{"hourly", "1", "", "cron or every"},
	}
	for _, tt := range tests {
		t.Run(tt.kind+" "+tt.expr, func(t *testing.T) {
			_, err := scheduler.Parse(tt.kind, tt.expr, tt.tz)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestNext(t *testing.T) {
	tests := []struct {
		kind, expr, tz string
		from           string
		want           []string
	}{
		{"cron", "*/15 * * * *", "", "2026-12-04T10:07:30Z", []string{"2026-12-04T10:15:00Z", "2026-12-04T10:30:00Z"}},
		{"cron", "0 9 * * 1-5", "", "2026-12-04T09:00:00Z", []string{"2026-12-07T09:00:00Z", "2026-12-08T09:00:00Z"}},
		{"cron", "30 8 1 * *", "", "2026-12-04T00:00:00Z", []string{"2027-01-01T08:30:00Z", "2027-02-01T08:30:00Z"}},
		{"cron", "0 9 * * sun", "Europe/Berlin", "2026-12-04T00:00:00Z", []string{"2026-12-06T08:00:00Z", "2026-12-13T08:00:00Z"}},
		{"cron", "0 9 13 * 5", "", "2026-12-01T00:00:00Z", []string{"2026-12-04T09:00:00Z", "2026-12-11T09:00:00Z", "2026-12-13T09:00:00Z"}},
		{"cron", "0 0 * * 7", "", "2026-12-04T00:00:00Z", []string{"2026-12-06T00:00:00Z"}},
		{"cron", "0 */6 * jan,dec *", "Asia/Kolkata", "2026-12-04T00:00:00Z", []string{"2026-12-04T00:30:00Z", "2026-12-04T06:30:00Z"}},
		{"every", "6h", "", "2026-12-04T10:07:30Z", []string{"2026-12-04T16:07:30Z", "2026-12-04T22:07:30Z"}},
		{"every", "1d", "", "2026-12-04T10:07:30Z", []string{"2026-12-05T10:07:30Z", "2026-12-06T10:07:30Z"}},
	}
	for _, tt := range tests {
		t.Run(tt.expr, func(t *testing.T) {
			s, err := scheduler.Parse(tt.kind, tt.expr, tt.tz)
			if err != nil {
				t.Fatal(err)
			}
			cur := at(tt.from)
			for _, w := range tt.want {
				cur = s.Next(cur)
				if !cur.Equal(at(w)) {
					t.Fatalf("next = %s, want %s", cur.Format(time.RFC3339), w)
				}
			}
		})
	}
}
