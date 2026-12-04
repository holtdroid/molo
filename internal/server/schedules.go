package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/studio"
)

type scheduleRef struct {
	ID string `path:"id"`
}

type UpdateScheduleInput struct {
	Enabled bool `json:"enabled" doc:"false pauses an approved schedule"`
}

type ApproveScheduleInput struct {
	Rev string `json:"rev" minLength:"1" doc:"the schedule's rev as you reviewed it"`
}

type RunScriptInput struct {
	Params map[string]any `json:"params,omitempty"`
	Device string         `json:"device,omitempty" doc:"device id or name; may be empty with one device"`
}

type NotificationsInput struct {
	IDs []string `json:"ids,omitempty" maxItems:"500" doc:"empty: all of them"`
}

type NotificationsChanged struct {
	Changed int64 `json:"changed"`
}

func (s *Server) registerSchedules(api huma.API) {
	tags := []string{"schedules"}

	huma.Register(api, huma.Operation{
		OperationID: "listSchedules", Method: http.MethodGet, Path: "/api/v1/schedules", Tags: tags, Security: signedIn,
		Summary: "Script schedules, the ones waiting for approval included",
	},
		func(ctx context.Context, in *struct {
			Slug string `query:"slug" doc:"only this script's"`
		},
		) (*struct{ Body []scheduler.Schedule }, error) {
			sc, err := s.scheduler(ctx)
			if err != nil {
				return nil, err
			}
			list, err := sc.List(ctx, in.Slug)
			return &struct{ Body []scheduler.Schedule }{list}, scheduleError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "approveSchedule", Method: http.MethodPost, Path: "/api/v1/schedules/{id}/approve", Tags: tags, Security: signedIn,
		Summary: "Approve a schedule for the script as it is at the commit you reviewed; 409 if it changed since",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body ApproveScheduleInput
		},
		) (*struct{ Body scheduler.Schedule }, error) {
			sc, err := s.scheduler(ctx)
			if err != nil {
				return nil, err
			}
			v, err := sc.Approve(ctx, in.ID, in.Body.Rev)
			return &struct{ Body scheduler.Schedule }{v}, scheduleError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "updateSchedule", Method: http.MethodPatch, Path: "/api/v1/schedules/{id}", Tags: tags, Security: signedIn,
		Summary: "Pause or resume a schedule",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body UpdateScheduleInput
		},
		) (*struct{ Body scheduler.Schedule }, error) {
			sc, err := s.scheduler(ctx)
			if err != nil {
				return nil, err
			}
			v, err := sc.SetEnabled(ctx, in.ID, in.Body.Enabled)
			return &struct{ Body scheduler.Schedule }{v}, scheduleError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteSchedule", Method: http.MethodDelete, Path: "/api/v1/schedules/{id}", Tags: tags, Security: signedIn,
		Summary: "Delete a schedule", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *scheduleRef) (*struct{}, error) {
			sc, err := s.scheduler(ctx)
			if err != nil {
				return nil, err
			}
			return nil, scheduleError(sc.Delete(ctx, in.ID))
		})

	huma.Register(api, huma.Operation{
		OperationID: "runScript", Method: http.MethodPost, Path: "/api/v1/scripts/{slug}/runs", Tags: tags, Security: signedIn,
		Summary: "Run a script now as the owner; it queues for the device", DefaultStatus: http.StatusAccepted,
	},
		func(ctx context.Context, in *struct {
			Slug string `path:"slug"`
			Body RunScriptInput
		},
		) (*struct{ Body runs.Run }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			if s.opts.Runs == nil {
				return nil, huma.Error503ServiceUnavailable("scripts are not available")
			}
			params, err := json.Marshal(in.Body.Params)
			if err != nil || in.Body.Params == nil {
				params = []byte("{}")
			}
			r, err := s.opts.Runs.Start(ctx, runs.StartInput{Slug: in.Slug, Params: params, Device: in.Body.Device, By: "owner", Priority: lease.PriorityRun})
			if err != nil {
				if mapped := scheduleError(err); !errors.Is(mapped, err) {
					return nil, mapped
				}
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			return &struct{ Body runs.Run }{s.maskRun(r)}, nil
		})

	ntags := []string{"notifications"}

	huma.Register(api, huma.Operation{
		OperationID: "listAgentNotifications", Method: http.MethodGet, Path: "/api/v1/agent-notifications", Tags: ntags, Security: signedIn,
		Summary: "The Agents inbox: notifications from agents and scripts, newest first, with the unread count",
	},
		func(ctx context.Context, in *struct {
			Limit int `query:"limit" minimum:"0" maximum:"500" doc:"default 100"`
		},
		) (*struct{ Body notify.AgentInbox }, error) {
			n, err := s.notifications(ctx)
			if err != nil {
				return nil, err
			}
			inbox, err := n.List(ctx, in.Limit)
			return &struct{ Body notify.AgentInbox }{inbox}, notifyError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "readAgentNotifications", Method: http.MethodPost, Path: "/api/v1/agent-notifications/read", Tags: ntags, Security: signedIn,
		Summary: "Mark notifications read",
	},
		func(ctx context.Context, in *struct{ Body NotificationsInput }) (*struct{ Body NotificationsChanged }, error) {
			n, err := s.notifications(ctx)
			if err != nil {
				return nil, err
			}
			c, err := n.Read(ctx, in.Body.IDs)
			return &struct{ Body NotificationsChanged }{NotificationsChanged{c}}, notifyError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "clearAgentNotifications", Method: http.MethodPost, Path: "/api/v1/agent-notifications/clear", Tags: ntags, Security: signedIn,
		Summary: "Delete notifications",
	},
		func(ctx context.Context, in *struct{ Body NotificationsInput }) (*struct{ Body NotificationsChanged }, error) {
			n, err := s.notifications(ctx)
			if err != nil {
				return nil, err
			}
			c, err := n.Clear(ctx, in.Body.IDs)
			return &struct{ Body NotificationsChanged }{NotificationsChanged{c}}, notifyError(err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "muteAgentSender", Method: http.MethodPut, Path: "/api/v1/agent-notifications/mutes/{sender}", Tags: ntags, Security: signedIn,
		Summary: "Refuse further notifications from a sender", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Sender string `path:"sender"`
		},
		) (*struct{}, error) {
			n, err := s.notifications(ctx)
			if err != nil {
				return nil, err
			}
			return nil, notifyError(n.Mute(ctx, in.Sender, true))
		})

	huma.Register(api, huma.Operation{
		OperationID: "unmuteAgentSender", Method: http.MethodDelete, Path: "/api/v1/agent-notifications/mutes/{sender}", Tags: ntags, Security: signedIn,
		Summary: "Take notifications from a sender again", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Sender string `path:"sender"`
		},
		) (*struct{}, error) {
			n, err := s.notifications(ctx)
			if err != nil {
				return nil, err
			}
			return nil, notifyError(n.Mute(ctx, in.Sender, false))
		})
}

func (s *Server) scheduler(ctx context.Context) (*scheduler.Scheduler, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	if s.opts.Scheduler == nil {
		return nil, huma.Error503ServiceUnavailable("schedules are not available")
	}
	return s.opts.Scheduler, nil
}

func (s *Server) notifications(ctx context.Context) (*notify.Store, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	if s.opts.Notifications == nil {
		return nil, huma.Error503ServiceUnavailable("notifications are not available")
	}
	return s.opts.Notifications, nil
}

func scheduleError(err error) error {
	var le *lease.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, scheduler.ErrChanged):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, scheduler.ErrNotFound), errors.Is(err, studio.ErrNotFound), errors.Is(err, runs.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, scheduler.ErrInvalid), errors.Is(err, runs.ErrInvalid), errors.Is(err, studio.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.As(err, &le):
		return huma.Error409Conflict(le.Error())
	}
	return err
}

func notifyError(err error) error {
	switch {
	case errors.Is(err, notify.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, notify.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}
