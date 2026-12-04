package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/scheduler"
)

// Scheduler is what molo_studio schedule.* needs of internal/scheduler.
type Scheduler interface {
	Create(ctx context.Context, in scheduler.CreateInput) (scheduler.Schedule, error)
	List(ctx context.Context, slug string) ([]scheduler.Schedule, error)
	Get(ctx context.Context, id string) (scheduler.Schedule, error)
	Delete(ctx context.Context, id string) error
}

// Notifier is what molo_studio notify needs of internal/notify.
type Notifier interface {
	Send(ctx context.Context, in notify.Input) (notify.AgentNotification, error)
}

// AttachScheduler turns on molo_studio schedule.* and notify.
func (s *Server) AttachScheduler(sc Scheduler, n Notifier) {
	s.opts.Scheduler, s.opts.Notify = sc, n
}

type ScheduleInput struct {
	Cron     string               `json:"cron,omitempty" jsonschema:"schedule.add: 5 fields, minute hour day-of-month month day-of-week, e.g. 0 9 * * 1-5; at most every 15 minutes"`
	Every    string               `json:"every,omitempty" jsonschema:"schedule.add: an interval instead of cron: 30m, 6h, 24h, 1d (15m to 744h)"`
	TZ       string               `json:"tz,omitempty" jsonschema:"schedule.add: IANA time zone of cron, e.g. Europe/Berlin; default UTC"`
	Schedule string               `json:"schedule,omitempty" jsonschema:"schedule.remove: the schedule id s_…"`
	Task     string               `json:"task,omitempty" jsonschema:"notify: the task t_… it is about"`
	Body     string               `json:"body,omitempty" jsonschema:"notify: up to 1 KiB of markdown; links and images are removed"`
	Level    string               `json:"level,omitempty" jsonschema:"notify: info (default) | success | warning | action"`
	Actions  []notify.AgentAction `json:"actions,omitempty" jsonschema:"notify: up to 3 buttons {kind: open-card|run-script|open-device|open-task, ref, label?}"`
}

func (s *Server) schedule(ctx context.Context, c caller, action string, in StudioInput) (*sdk.CallToolResult, error) {
	if s.opts.Scheduler == nil {
		return nil, errors.New("schedules are not available on this server")
	}
	switch action {
	case "schedule.list":
		list, err := s.opts.Scheduler.List(ctx, in.Slug)
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(sc scheduler.Schedule) bool { return !c.mayUse(sc.Device) })
		return s.jsonResult(false, map[string]any{"schedules": list}), nil
	case "schedule.add":
		kind, expr := scheduler.KindCron, in.Cron
		switch {
		case in.Cron != "" && in.Every != "":
			return nil, errors.New("schedule.add takes cron or every, not both")
		case in.Every != "":
			kind, expr = scheduler.KindEvery, in.Every
		case in.Cron == "":
			return nil, errors.New(`schedule.add needs cron ("0 9 * * 1") or every ("6h")`)
		}
		params, err := json.Marshal(in.Params)
		if err != nil {
			return nil, err
		}
		if in.Params == nil {
			params = []byte("{}")
		}
		if len(c.token.Devices) > 0 {
			d, err := s.pickFor(ctx, c, in.Device)
			if err != nil {
				return nil, err
			}
			in.Device = d.ID
		}
		sc, err := s.opts.Scheduler.Create(ctx, scheduler.CreateInput{
			Slug: in.Slug, Kind: kind, Expr: expr, TZ: in.TZ, Params: params, Device: in.Device, Note: in.Note, By: c.name,
		})
		if err != nil {
			return nil, err
		}
		return s.jsonResult(false, map[string]any{
			"schedule": sc,
			"hint":     "the schedule waits for the owner's approval in the web panel (Schedules); a new save of the script needs a new approval",
		}), nil
	case "schedule.remove":
		id := strings.TrimSpace(in.Schedule)
		if id == "" {
			return nil, errors.New("schedule.remove takes schedule: the id s_…")
		}
		if len(c.token.Devices) > 0 {
			sc, err := s.opts.Scheduler.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			if !c.mayUse(sc.Device) {
				return nil, fmt.Errorf("schedule %s runs on a device this token may not use", id)
			}
		}
		if err := s.opts.Scheduler.Delete(ctx, id); err != nil {
			return nil, err
		}
		return s.jsonResult(false, map[string]any{"removed": id}), nil
	}
	return nil, errors.New("unknown schedule action " + action)
}

func (s *Server) notify(ctx context.Context, c caller, in StudioInput) (*sdk.CallToolResult, error) {
	if s.opts.Notify == nil {
		return nil, errors.New("notifications are not available on this server")
	}
	n, err := s.opts.Notify.Send(ctx, notify.Input{
		Sender: c.name, SenderKind: notify.SenderToken, Title: in.Title, Body: in.Body, Level: in.Level, Task: in.Task, Actions: in.Actions,
	})
	if err != nil {
		return nil, err
	}
	return s.jsonResult(false, map[string]any{"sent": n.ID, "hint": "the owner sees it in the Agents inbox of the web panel"}), nil
}
