package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/tokens"
)

type CreateTokenInput struct {
	Name   string        `json:"name" minLength:"1" maxLength:"64"`
	Preset tokens.Preset `json:"preset,omitempty" enum:"assistant,viewer" doc:"assistant: look and act; viewer: look only. Defaults to assistant"`
}

type CreatedToken struct {
	Token  tokens.Token `json:"token"`
	Secret string       `json:"secret" doc:"shown only now; the server keeps its hash"`
}

type RevokedTokens struct {
	Revoked int `json:"revoked"`
}

type AgentControlInput struct {
	Action string `json:"action" enum:"pause,resume,stop,takeover,release" doc:"pause: the queue starts nothing new and the current executor pauses at its next call; resume lifts a pause or a stop; stop ends the current executor and empties the queue; takeover gives the device to the owner with no timer; release hands it back to the queue"`
}

type AgentControl struct {
	State string            `json:"state" enum:"running,paused,stopped"`
	Lease lease.DeviceLease `json:"lease"`
}

func agentControl(st lease.DeviceLease) AgentControl {
	state := "running"
	switch {
	case st.Stopped:
		state = "stopped"
	case st.Paused:
		state = "paused"
	}
	return AgentControl{State: state, Lease: st}
}

func leaseEvents(act *activity.Hub) func(lease.Change) {
	return func(c lease.Change) {
		actor := activity.Actor{Kind: activity.ActorServer, Name: "server"}
		switch c.By.Kind {
		case lease.KindOwner:
			actor = activity.Actor{Kind: activity.ActorOwner, Name: "owner"}
		case lease.KindMCP:
			actor = activity.Actor{Kind: activity.ActorAgent, Name: c.By.Name, Token: c.By.Token}
		case lease.KindRun:
			actor = activity.Actor{Kind: activity.ActorScript, Name: c.By.Name, Token: c.By.Token}
		}
		status := activity.StatusOK
		switch c.What {
		case "paused", "preempted":
			status = activity.StatusPaused
		case "stopped":
			status = activity.StatusStopped
		case "skipped":
			status = activity.StatusFailed
		}
		act.Publish(activity.Event{Device: c.Device, Actor: actor, Type: activity.TypeLease, Action: c.What, Status: status})
	}
}

type activityInput struct {
	ID          string `path:"id"`
	Since       int64  `query:"since" doc:"only events after this id"`
	LastEventID string `header:"Last-Event-ID"`
}

func (s *Server) registerMCP(api huma.API, mux *http.ServeMux) {
	tags := []string{"mcp"}
	if s.opts.MCP != nil {
		mux.Handle(mcp.Path, s.opts.MCP)
	}

	huma.Register(api, huma.Operation{OperationID: "listMcpTokens", Method: http.MethodGet, Path: "/api/v1/mcp/tokens", Tags: tags, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []tokens.Token }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			list, err := s.opts.Tokens.List(ctx)
			return &struct{ Body []tokens.Token }{list}, err
		})

	huma.Register(api, huma.Operation{
		OperationID: "createMcpToken", Method: http.MethodPost, Path: "/api/v1/mcp/tokens", Tags: tags, Security: signedIn,
		DefaultStatus: http.StatusCreated, Summary: "Create an MCP token; needs a recent sign-in",
	},
		func(ctx context.Context, in *struct{ Body CreateTokenInput }) (*struct{ Body CreatedToken }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			tok, secret, err := s.opts.Tokens.Create(ctx, in.Body.Name, in.Body.Preset)
			if errors.Is(err, tokens.ErrInvalid) {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			if err != nil {
				return nil, err
			}
			s.opts.Logger.Info("mcp token created", "token", tok.ID, "preset", tok.Preset)
			return &struct{ Body CreatedToken }{CreatedToken{tok, secret}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "revokeMcpToken", Method: http.MethodDelete, Path: "/api/v1/mcp/tokens/{id}", Tags: tags, Security: signedIn,
		DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *deviceID) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			err := s.opts.Tokens.Revoke(ctx, in.ID)
			if errors.Is(err, tokens.ErrNotFound) {
				return nil, huma.Error404NotFound(err.Error())
			}
			if err == nil {
				s.opts.Logger.Info("mcp token revoked", "token", in.ID)
			}
			return nil, err
		})

	huma.Register(api, huma.Operation{
		OperationID: "revokeAllMcpTokens", Method: http.MethodPost, Path: "/api/v1/mcp/tokens/revoke-all", Tags: tags, Security: signedIn,
		Summary: "Revoke every MCP token; needs a recent sign-in",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body RevokedTokens }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			n, err := s.opts.Tokens.RevokeAll(ctx)
			if err != nil {
				return nil, err
			}
			if err := s.opts.Owner.ClearCredentialsReset(ctx); err != nil {
				return nil, err
			}
			s.opts.Logger.Info("mcp tokens revoked", "count", n)
			return &struct{ Body RevokedTokens }{RevokedTokens{n}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "dismissMcpTokensReview", Method: http.MethodDelete, Path: "/api/v1/mcp/tokens/review", Tags: tags, Security: signedIn,
		Summary: "Keep the MCP tokens after a recovery or password change", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			return nil, s.opts.Owner.ClearCredentialsReset(ctx)
		})

	huma.Register(api, huma.Operation{
		OperationID: "getAgentControl", Method: http.MethodGet, Path: "/api/v1/devices/{id}/agent-control", Tags: tags, Security: signedIn,
	},
		func(ctx context.Context, in *deviceID) (*struct{ Body AgentControl }, error) {
			if err := s.ownDevice(ctx, in.ID); err != nil {
				return nil, err
			}
			return &struct{ Body AgentControl }{agentControl(s.opts.Leases.State(in.ID))}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "setAgentControl", Method: http.MethodPost, Path: "/api/v1/devices/{id}/agent-control", Tags: tags, Security: signedIn,
		Summary: "Pause, resume or stop the device's queue of agents and scripts, take the device over or release it",
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body AgentControlInput
		},
		) (*struct{ Body AgentControl }, error) {
			if err := s.ownDevice(ctx, in.ID); err != nil {
				return nil, err
			}
			l := s.opts.Leases
			op := map[string]func(string) lease.DeviceLease{"pause": l.Pause, "resume": l.Resume, "stop": l.Stop, "takeover": l.Takeover, "release": l.Release}[in.Body.Action]
			st := op(in.ID)
			s.opts.Logger.Info("agent.control", "device", in.ID, "action", in.Body.Action)
			return &struct{ Body AgentControl }{agentControl(st)}, nil
		})

	sse.Register(api, huma.Operation{
		OperationID: "deviceActivity", Method: http.MethodGet, Path: "/api/v1/devices/{id}/activity", Tags: tags, Security: signedIn,
		Summary:     "Live MCP activity on a device",
		Description: "Kept in memory: recent events are replayed on connect, a restart loses them. Lease changes arrive as type lease with action acquired, released, expired, queued, left, skipped, preempted, paused, resumed, stopped, takeover or released_by_owner.",
		Middlewares: huma.Middlewares{s.requireOwnDevice(api)},
	}, map[string]any{"activity": activity.Event{}}, func(ctx context.Context, in *activityInput, send sse.Sender) {
		since := in.Since
		if id, err := strconv.ParseInt(in.LastEventID, 10, 64); err == nil && id > since {
			since = id
		}
		past, ch, cancel := s.opts.Activity.Subscribe(in.ID, since)
		defer cancel()
		for _, e := range past {
			if send(sse.Message{IDString: strconv.FormatInt(e.ID, 10), Data: e}) != nil {
				return
			}
		}
		beat := time.NewTicker(25 * time.Second)
		defer beat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-ch:
				if send(sse.Message{IDString: strconv.FormatInt(e.ID, 10), Data: e}) != nil {
					return
				}
			case <-beat.C:
				if send.Comment("keep-alive") != nil {
					return
				}
			}
		}
	})
}

func (s *Server) tokensReview(ctx context.Context) (*time.Time, error) {
	at, ok, err := s.opts.Owner.CredentialsReset(ctx)
	if err != nil || !ok {
		return nil, err
	}
	list, err := s.opts.Tokens.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		if t.CreatedAt.Before(at) {
			return &at, nil
		}
	}
	return nil, nil
}

func (s *Server) ownDevice(ctx context.Context, id string) error {
	if _, err := s.session(ctx); err != nil {
		return err
	}
	if _, err := s.opts.Devices.Get(ctx, id); err != nil {
		return deviceError(err)
	}
	return nil
}

func (s *Server) requireOwnDevice(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		err := s.ownDevice(ctx.Context(), ctx.Param("id"))
		var se huma.StatusError
		switch {
		case err == nil:
			next(ctx)
		case errors.As(err, &se):
			_ = huma.WriteErr(api, ctx, se.GetStatus(), se.Error())
		case errors.Is(err, devices.ErrNotFound):
			_ = huma.WriteErr(api, ctx, http.StatusNotFound, err.Error())
		default:
			_ = huma.WriteErr(api, ctx, http.StatusBadGateway, "the provider is unavailable")
		}
	}
}
