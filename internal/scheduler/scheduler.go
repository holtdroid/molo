// Package scheduler starts studio scripts on a cron or interval schedule.
// Agents add schedules; one runs only after the owner approves it, and the
// approval is bound to the studio.git commit it was given at: when the
// script or a script it stages changes, it waits for a new approval.
package scheduler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/studio"
)

const (
	MaxPerScript    = 5
	MaxTotal        = 50
	MaxNote         = 200
	maxParams       = 16 << 10
	DefaultInterval = 30 * time.Second

	StatePending       = "pending"
	StateActive        = "active"
	StateNeedsApproval = "needs_approval"
	StateDisabled      = "disabled"
)

var (
	ErrNotFound = errors.New("scheduler: no such schedule")
	ErrInvalid  = errors.New("scheduler: invalid")
	ErrChanged  = errors.New("scheduler: the script changed since you looked at it; review it again")
)

type Studio interface {
	List(find string) ([]studio.Script, error)
	Changed(slug, rev string) (bool, error)
}

type Runs interface {
	Start(ctx context.Context, in runs.StartInput) (runs.Run, error)
	Get(ctx context.Context, id string) (runs.Run, error)
}

type Options struct {
	DB       *db.DB
	Studio   Studio
	Runs     Runs
	Now      func() time.Time
	Logger   *slog.Logger
	Interval time.Duration
}

type Scheduler struct{ opts Options }

type Schedule struct {
	ID          string          `json:"id"`
	Slug        string          `json:"slug"`
	Script      string          `json:"script,omitempty" doc:"the script's meta.name at the latest commit"`
	Needs       []string        `json:"needs" doc:"the script's capabilities at the latest commit"`
	Secrets     []string        `json:"secrets" doc:"secrets and logins the script and its stages use"`
	Stages      []string        `json:"stages" doc:"scripts it runs with stage(), nested ones included"`
	Rev         string          `json:"rev" doc:"the latest studio.git commit; send it back to approve the schedule as you saw it"`
	Kind        string          `json:"kind" enum:"cron,every"`
	Expr        string          `json:"expr"`
	TZ          string          `json:"tz,omitempty"`
	Params      json.RawMessage `json:"params"`
	Device      string          `json:"device,omitempty"`
	Note        string          `json:"note,omitempty"`
	CreatedBy   string          `json:"createdBy"`
	CreatedAt   time.Time       `json:"createdAt"`
	State       string          `json:"state" enum:"pending,active,needs_approval,disabled" doc:"pending: never approved; needs_approval: the script changed since the approval"`
	ApprovedRev string          `json:"approvedRev,omitempty" doc:"the studio.git commit the owner approved; runs use it"`
	ApprovedAt  *time.Time      `json:"approvedAt,omitempty"`
	NextAt      *time.Time      `json:"nextAt,omitempty"`
	LastAt      *time.Time      `json:"lastAt,omitempty"`
	LastRun     string          `json:"lastRun,omitempty"`
	LastStatus  string          `json:"lastStatus,omitempty" enum:"queued,running,ok,failed,skipped"`
	LastSkip    string          `json:"lastSkip,omitempty" doc:"why the latest firing started nothing"`
}

type CreateInput struct {
	Slug   string
	Kind   string
	Expr   string
	TZ     string
	Params json.RawMessage
	Device string
	Note   string
	By     string
}

func New(opts Options) *Scheduler {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	return &Scheduler{opts: opts}
}

func (s *Scheduler) scripts() (map[string]studio.Script, string, error) {
	list, err := s.opts.Studio.List("")
	if err != nil {
		return nil, "", err
	}
	out := make(map[string]studio.Script, len(list))
	head := ""
	for _, sc := range list {
		out[sc.Slug] = sc
		head = sc.Rev
	}
	return out, head, nil
}

// Create adds a schedule that waits for the owner's approval.
func (s *Scheduler) Create(ctx context.Context, in CreateInput) (Schedule, error) {
	spec, err := Parse(in.Kind, in.Expr, in.TZ)
	if err != nil {
		return Schedule{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if len(in.Params) == 0 {
		in.Params = json.RawMessage("{}")
	}
	var obj map[string]any
	if len(in.Params) > maxParams || json.Unmarshal(in.Params, &obj) != nil || obj == nil {
		return Schedule{}, fmt.Errorf("%w: params is a JSON object up to %d bytes", ErrInvalid, maxParams)
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > MaxNote {
		return Schedule{}, fmt.Errorf("%w: note: at most %d characters", ErrInvalid, MaxNote)
	}
	scripts, _, err := s.scripts()
	if err != nil {
		return Schedule{}, err
	}
	if _, ok := scripts[in.Slug]; !ok {
		return Schedule{}, fmt.Errorf("%w: no script %q; save it first", ErrInvalid, in.Slug)
	}
	if n, err := s.opts.DB.CountScriptSchedules(ctx, in.Slug); err != nil {
		return Schedule{}, err
	} else if n >= MaxPerScript {
		return Schedule{}, fmt.Errorf("%w: %s has %d schedules, the most a script has", ErrInvalid, in.Slug, n)
	}
	if n, err := s.opts.DB.CountSchedules(ctx); err != nil {
		return Schedule{}, err
	} else if n >= MaxTotal {
		return Schedule{}, fmt.Errorf("%w: the server has %d schedules, the most it keeps", ErrInvalid, n)
	}
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	id := "s_" + hex.EncodeToString(idb)
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "owner"
	}
	if err := s.opts.DB.CreateSchedule(ctx, db.CreateScheduleParams{
		ID: id, Slug: in.Slug, Kind: spec.Kind, Expr: spec.Expr, Tz: spec.TZ, Params: string(in.Params), Device: strings.TrimSpace(in.Device),
		Note: note, CreatedBy: by, CreatedAt: s.opts.Now().UTC(),
	}); err != nil {
		return Schedule{}, err
	}
	s.opts.Logger.Info("schedule added", "schedule", id, "slug", in.Slug, "spec", spec.String(), "by", by)
	return s.Get(ctx, id)
}

func (s *Scheduler) Get(ctx context.Context, id string) (Schedule, error) {
	row, err := s.opts.DB.GetSchedule(ctx, id)
	if db.IsNotFound(err) {
		return Schedule{}, ErrNotFound
	}
	if err != nil {
		return Schedule{}, err
	}
	scripts, head, err := s.scripts()
	if err != nil {
		return Schedule{}, err
	}
	return s.view(ctx, row, scripts, head), nil
}

// List is every schedule, or the schedules of one script.
func (s *Scheduler) List(ctx context.Context, slug string) ([]Schedule, error) {
	rows, err := s.opts.DB.ListSchedules(ctx)
	if err != nil {
		return nil, err
	}
	scripts, head, err := s.scripts()
	if err != nil {
		return nil, err
	}
	out := []Schedule{}
	for _, row := range rows {
		if slug == "" || row.Slug == slug {
			out = append(out, s.view(ctx, row, scripts, head))
		}
	}
	return out, nil
}

func (s *Scheduler) state(row db.Schedule) string {
	if row.ApprovedRev == "" {
		return StatePending
	}
	if changed, _ := s.opts.Studio.Changed(row.Slug, row.ApprovedRev); changed {
		return StateNeedsApproval
	}
	if !row.Enabled {
		return StateDisabled
	}
	return StateActive
}

func (s *Scheduler) view(ctx context.Context, row db.Schedule, scripts map[string]studio.Script, head string) Schedule {
	sc := scripts[row.Slug]
	secrets, stages := reach(row.Slug, scripts)
	v := Schedule{
		ID: row.ID, Slug: row.Slug, Script: sc.Meta.Name, Needs: nonNil(sc.Meta.Needs), Secrets: secrets, Stages: stages, Rev: head,
		Kind: row.Kind, Expr: row.Expr, TZ: row.Tz, Params: json.RawMessage(row.Params), Device: row.Device, Note: row.Note,
		CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt.UTC(), State: s.state(row), ApprovedRev: row.ApprovedRev, ApprovedAt: row.ApprovedAt,
		LastAt: row.LastAt, LastRun: row.LastRun, LastSkip: row.LastSkip,
	}
	if v.State == StateActive {
		v.NextAt = row.NextAt
	}
	if row.LastRun != "" {
		if r, err := s.opts.Runs.Get(ctx, row.LastRun); err == nil {
			v.LastStatus = r.Status
		}
	}
	return v
}

func reach(slug string, scripts map[string]studio.Script) (secrets, stages []string) {
	secrets, stages = []string{}, []string{}
	seen := map[string]bool{slug: true}
	queue := []string{slug}
	for len(queue) > 0 {
		at := scripts[queue[0]].Meta
		queue = queue[1:]
		for _, sec := range at.Secrets {
			if !slices.Contains(secrets, sec) {
				secrets = append(secrets, sec)
			}
		}
		for _, next := range at.Stages {
			if !seen[next] {
				seen[next] = true
				stages = append(stages, next)
				queue = append(queue, next)
			}
		}
	}
	return secrets, stages
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func (s *Scheduler) spec(row db.Schedule) (Spec, error) { return Parse(row.Kind, row.Expr, row.Tz) }

// Approve lets the schedule run the script as it is at rev, the commit the
// owner reviewed; it fails if the script or its stages changed since.
func (s *Scheduler) Approve(ctx context.Context, id, rev string) (Schedule, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return Schedule{}, fmt.Errorf("%w: rev: the commit you reviewed", ErrInvalid)
	}
	row, err := s.opts.DB.GetSchedule(ctx, id)
	if db.IsNotFound(err) {
		return Schedule{}, ErrNotFound
	}
	if err != nil {
		return Schedule{}, err
	}
	scripts, _, err := s.scripts()
	if err != nil {
		return Schedule{}, err
	}
	if _, ok := scripts[row.Slug]; !ok {
		return Schedule{}, fmt.Errorf("%w: the script %q is gone", ErrInvalid, row.Slug)
	}
	if changed, err := s.opts.Studio.Changed(row.Slug, rev); err != nil || changed {
		return Schedule{}, ErrChanged
	}
	spec, err := s.spec(row)
	if err != nil {
		return Schedule{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	now := s.opts.Now().UTC()
	next := spec.Next(now)
	if _, err := s.opts.DB.ApproveSchedule(ctx, db.ApproveScheduleParams{ApprovedRev: rev, ApprovedAt: &now, NextAt: &next, ID: id}); err != nil {
		return Schedule{}, err
	}
	s.opts.Logger.Info("schedule approved", "schedule", id, "slug", row.Slug, "rev", rev)
	return s.Get(ctx, id)
}

// SetEnabled pauses or resumes an approved schedule.
func (s *Scheduler) SetEnabled(ctx context.Context, id string, on bool) (Schedule, error) {
	row, err := s.opts.DB.GetSchedule(ctx, id)
	if db.IsNotFound(err) {
		return Schedule{}, ErrNotFound
	}
	if err != nil {
		return Schedule{}, err
	}
	var next *time.Time
	if on {
		spec, err := s.spec(row)
		if err != nil {
			return Schedule{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		n := spec.Next(s.opts.Now().UTC())
		next = &n
	}
	if _, err := s.opts.DB.SetScheduleEnabled(ctx, db.SetScheduleEnabledParams{Enabled: on, NextAt: next, ID: id}); err != nil {
		return Schedule{}, err
	}
	return s.Get(ctx, id)
}

func (s *Scheduler) Delete(ctx context.Context, id string) error {
	n, err := s.opts.DB.DeleteSchedule(ctx, id)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// Pending counts schedules waiting for the owner: never approved, or
// changed since the approval.
func (s *Scheduler) Pending(ctx context.Context) (int, error) {
	rows, err := s.opts.DB.ListSchedules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		if st := s.state(row); st == StatePending || st == StateNeedsApproval {
			n++
		}
	}
	return n, nil
}

// Run fires due schedules until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.opts.Interval)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick starts a run for every approved, enabled schedule that is due. A
// firing missed while the server was down fires once.
func (s *Scheduler) Tick(ctx context.Context) {
	rows, err := s.opts.DB.ListSchedules(ctx)
	if err != nil {
		s.opts.Logger.Warn("schedules not read", "err", err)
		return
	}
	now := s.opts.Now().UTC()
	for _, row := range rows {
		if row.ApprovedRev == "" || !row.Enabled || row.NextAt == nil || row.NextAt.After(now) {
			continue
		}
		s.fire(ctx, row, now)
	}
}

func (s *Scheduler) fire(ctx context.Context, row db.Schedule, now time.Time) {
	spec, err := s.spec(row)
	if err != nil {
		s.opts.Logger.Warn("schedule unreadable", "schedule", row.ID, "err", err)
		return
	}
	next := spec.Next(now)
	if changed, err := s.opts.Studio.Changed(row.Slug, row.ApprovedRev); changed || err != nil {
		if row.LastSkip != skipChanged {
			s.fired(ctx, row, row.NextAt, row.LastAt, row.LastRun, skipChanged)
			s.opts.Logger.Info("schedule waits for approval", "schedule", row.ID, "slug", row.Slug)
		}
		return
	}
	if row.LastRun != "" {
		if r, err := s.opts.Runs.Get(ctx, row.LastRun); err == nil && (r.Status == runs.StatusQueued || r.Status == runs.StatusRun) {
			s.fired(ctx, row, &next, &now, row.LastRun, "the previous run was still going")
			return
		}
	}
	r, err := s.opts.Runs.Start(ctx, runs.StartInput{
		Slug: row.Slug, Rev: row.ApprovedRev, Params: json.RawMessage(row.Params), Device: row.Device, By: "schedule",
		Priority: lease.PrioritySchedule, Schedule: row.ID,
	})
	if err != nil {
		skip := err.Error()
		switch {
		case lease.IsCode(err, lease.CodePaused):
			skip = "the owner paused this device's queue"
		case lease.IsCode(err, lease.CodeStopped):
			skip = "the owner stopped scripts on this device"
		}
		s.fired(ctx, row, &next, &now, row.LastRun, skip)
		s.opts.Logger.Info("schedule skipped", "schedule", row.ID, "slug", row.Slug, "reason", skip)
		return
	}
	s.fired(ctx, row, &next, &now, r.ID, "")
	s.opts.Logger.Info("schedule fired", "schedule", row.ID, "slug", row.Slug, "run", r.ID)
}

const skipChanged = "the script changed since the approval; approve it again"

func (s *Scheduler) fired(ctx context.Context, row db.Schedule, next, at *time.Time, run, skip string) {
	if err := s.opts.DB.ScheduleFired(ctx, db.ScheduleFiredParams{NextAt: next, LastAt: at, LastRun: run, LastSkip: skip, ID: row.ID}); err != nil {
		s.opts.Logger.Warn("schedule not saved", "schedule", row.ID, "err", err)
	}
}
