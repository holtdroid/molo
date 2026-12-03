package server

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/hubapi"
	"github.com/holtdroid/molo/internal/reminders"
)

type Reminders struct {
	Now        int64                 `json:"now" doc:"Unix milliseconds, like every time here"`
	FirstRunAt int64                 `json:"firstRunAt"`
	Support    reminders.Support     `json:"support"`
	Milestones []reminders.Milestone `json:"milestones" nullable:"false" doc:"the milestone the card is for when the server's rules allow one; empty otherwise"`
	Memory     reminders.Memory      `json:"memory"`
	Blocked    string                `json:"blocked,omitempty" enum:"integrations-off,achievements-off,disabled,supporter,grace-period,snoozed,cooldown,busy,no-milestone"`
}

type ReminderActionInput struct {
	Body struct {
		Action  string `json:"action" enum:"shown,primary,not-now,close,snooze,never" doc:"snooze is \"Remind me in 3 months\"; never is \"Don't show again\""`
		Variant int    `json:"variant,omitempty" minimum:"0" maximum:"12"`
	}
}

func (s *Server) reminders(ctx context.Context) (Reminders, error) {
	now := s.opts.Now().UnixMilli()
	st, err := s.opts.Integrations.State(ctx)
	if err != nil {
		return Reminders{}, err
	}
	first, err := s.opts.Reminders.FirstRunAt(ctx)
	if err != nil {
		return Reminders{}, err
	}
	mem, err := s.opts.Reminders.Memory(ctx)
	if err != nil {
		return Reminders{}, err
	}
	ms, err := s.opts.Reminders.Milestones(ctx, first, mem)
	if err != nil {
		return Reminders{}, err
	}
	in := reminders.Inputs{
		Now: now, FirstRunAt: first, IntegrationsOff: !st.Enabled, Achievements: st.Achievements,
		Milestones: ms, Memory: mem,
	}
	if st.Enabled && st.Achievements {
		cache, err := s.opts.Hub.Cached(ctx)
		if err != nil {
			return Reminders{}, err
		}
		if cache.State != nil {
			in.Support = reminderSupport(cache.State.Support)
		}
	}
	d := reminders.Decide(in)
	out := Reminders{Now: now, FirstRunAt: first, Support: in.Support, Memory: mem, Milestones: []reminders.Milestone{}}
	if d.Show {
		out.Milestones = append(out.Milestones, d.Milestone)
	} else {
		out.Blocked = string(d.Reason)
	}
	return out, nil
}

func (s *Server) registerReminders(api huma.API) {
	tags := []string{"reminders"}

	huma.Register(api, huma.Operation{
		OperationID: "getReminders", Method: http.MethodGet, Path: "/api/v1/reminders", Tags: tags, Security: signedIn,
		Summary: "The support card to show, if the rules allow one now",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body Reminders }, error) {
		if _, err := s.session(ctx); err != nil {
			return nil, err
		}
		r, err := s.reminders(ctx)
		if err != nil {
			return nil, err
		}
		return &struct{ Body Reminders }{r}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reminderAction", Method: http.MethodPost, Path: "/api/v1/reminders/actions", Tags: tags, Security: signedIn,
		Summary: "Record what happened to a support card", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ReminderActionInput) (*struct{}, error) {
		if _, err := s.session(ctx); err != nil {
			return nil, err
		}
		return nil, apiError(s.opts.Reminders.Act(ctx, reminders.Action(in.Body.Action), in.Body.Variant))
	})
}

// unlocked queues support-card milestones for achievements Hub just unlocked.
func (s *Server) unlocked(ctx context.Context, unlocked []hubapi.Unlock) {
	for _, u := range unlocked {
		variant, ok := reminders.VariantFor(u.ID)
		if !ok {
			continue
		}
		device := ""
		if variant == reminders.AwakeDevice {
			device = s.longestRunning(ctx)
		}
		if err := s.opts.Reminders.AddMilestone(ctx, variant, device); err != nil {
			s.opts.Logger.Warn("reminder milestone", "err", err)
		}
	}
}

func (s *Server) longestRunning(ctx context.Context) string {
	list, err := s.opts.Devices.List(ctx)
	if err != nil {
		return ""
	}
	var name string
	var since time.Time
	for _, d := range list {
		if d.StartedAt != nil && (name == "" || d.StartedAt.Before(since)) {
			name, since = d.Name, *d.StartedAt
		}
	}
	return name
}
