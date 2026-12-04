package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"github.com/holtdroid/molo/internal/agent"
	"github.com/holtdroid/molo/internal/agentd"
	"github.com/holtdroid/molo/internal/owner"
)

type PutAgentInput struct {
	Settings agent.AgentSettings `json:"settings"`
}

type AgentTaskInput struct {
	Prompt   string `json:"prompt" minLength:"1" maxLength:"32768" doc:"the question or the task"`
	Device   string `json:"device,omitempty" doc:"a device to act on; empty answers without tools"`
	FollowUp string `json:"followUp,omitempty" doc:"an earlier task whose question and answer go along as context"`
}

type AgentTaskList struct {
	Tasks []agent.AgentTask `json:"tasks"`
	Next  string            `json:"next,omitempty" doc:"pass as before for the next page"`
}

type AgentStopped struct {
	Canceled int `json:"canceled"`
}

type agentBackendInput struct {
	Backend string `path:"backend" enum:"claude,codex,agy,fake"`
}

func (s *Server) registerBuiltinAgent(api huma.API) {
	tags := []string{"agent"}

	huma.Register(api, huma.Operation{
		OperationID: "getBuiltinAgent", Method: http.MethodGet, Path: "/api/v1/agent", Tags: tags, Security: signedIn,
		Summary: "The built-in agent: settings, container, sign-ins, egress and the queue",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body agent.AgentStatus }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			st, err := s.opts.Agent.Status(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body agent.AgentStatus }{st}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "putBuiltinAgent", Method: http.MethodPut, Path: "/api/v1/agent", Tags: tags, Security: signedIn,
		Summary:     "Save the built-in agent's settings and start or stop its container",
		Description: "Switching it on, letting it reach new hosts or giving it an API key needs a recent sign-in.",
	},
		func(ctx context.Context, in *struct{ Body PutAgentInput }) (*struct{ Body agent.AgentStatus }, error) {
			sess, err := s.session(ctx)
			if err != nil {
				return nil, err
			}
			prev, err := s.opts.Agent.Settings(ctx)
			if err != nil {
				return nil, err
			}
			next := in.Body.Settings
			if (next.Enabled && !prev.Enabled || agent.SendsElsewhere(prev, next) || next.APIKeySecret != prev.APIKeySecret && next.APIKeySecret != "") && !sess.Recent(s.opts.Now()) {
				return nil, apiError(owner.ErrReauth)
			}
			if _, err := s.opts.Agent.Save(ctx, next); err != nil {
				return nil, agentError(err)
			}
			s.opts.Logger.Info("agent settings saved", "enabled", next.Enabled, "backend", next.Backend, "scriptsAi", next.ScriptsAI)
			st, err := s.opts.Agent.Status(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body agent.AgentStatus }{st}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "stopBuiltinAgent", Method: http.MethodPost, Path: "/api/v1/agent/stop", Tags: tags, Security: signedIn,
		Summary: "Emergency stop: cancel every agent task and switch the container off",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body AgentStopped }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			n, err := s.opts.Agent.Stop(ctx)
			s.opts.Logger.Warn("agent stopped by the owner", "canceled", n, "err", err)
			if err != nil {
				return nil, agentError(err)
			}
			return &struct{ Body AgentStopped }{AgentStopped{Canceled: n}}, nil
		})

	backend := func(id, method, path, summary string, call func(context.Context, string) (agentd.Backend, error)) {
		huma.Register(api, huma.Operation{OperationID: id, Method: method, Path: path, Tags: tags, Security: signedIn, Summary: summary},
			func(ctx context.Context, in *agentBackendInput) (*struct{ Body agentd.Backend }, error) {
				if _, err := s.session(ctx); err != nil {
					return nil, err
				}
				b, err := call(ctx, in.Backend)
				if err != nil {
					return nil, agentError(err)
				}
				return &struct{ Body agentd.Backend }{b}, nil
			})
	}
	backend("getAgentBackend", http.MethodGet, "/api/v1/agent/backends/{backend}", "A backend's install and sign-in state",
		func(ctx context.Context, b string) (agentd.Backend, error) { return s.opts.Agent.Backend(ctx, b) })
	backend("installAgentBackend", http.MethodPost, "/api/v1/agent/backends/{backend}/install", "Install or update the backend's CLI with the vendor's official installer",
		func(ctx context.Context, b string) (agentd.Backend, error) { return s.opts.Agent.Install(ctx, b) })
	backend("loginAgentBackend", http.MethodPost, "/api/v1/agent/backends/{backend}/login", "Start the vendor's sign-in: open its URL and finish in your browser",
		func(ctx context.Context, b string) (agentd.Backend, error) { return s.opts.Agent.Login(ctx, b) })
	backend("logoutAgentBackend", http.MethodDelete, "/api/v1/agent/backends/{backend}/login", "Sign the backend's CLI out, or cancel a pending sign-in",
		func(ctx context.Context, b string) (agentd.Backend, error) { return s.opts.Agent.Logout(ctx, b) })

	huma.Register(api, huma.Operation{
		OperationID: "agentBackendCode", Method: http.MethodPost, Path: "/api/v1/agent/backends/{backend}/login/code", Tags: tags, Security: signedIn,
		Summary: "Pass the code the vendor's page showed to the CLI; Molo never stores it",
	},
		func(ctx context.Context, in *struct {
			Backend string `path:"backend" enum:"claude,codex,agy,fake"`
			Body    agentd.CodeInput
		},
		) (*struct{ Body agentd.Backend }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			b, err := s.opts.Agent.LoginCode(ctx, in.Backend, in.Body.Code)
			if err != nil {
				return nil, agentError(err)
			}
			return &struct{ Body agentd.Backend }{b}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "listAgentTasks", Method: http.MethodGet, Path: "/api/v1/agent/tasks", Tags: tags, Security: signedIn,
		Summary: "The agent's tasks, newest first; q searches titles, prompts, answers, errors, tool calls and their results",
	},
		func(ctx context.Context, in *struct {
			Q      string `query:"q" maxLength:"200"`
			Status string `query:"status" enum:"queued,running,ok,failed,canceled,timeout,"`
			Before string `query:"before" maxLength:"40"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body AgentTaskList }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			limit := in.Limit
			if limit == 0 {
				limit = 50
			}
			list, err := s.opts.Agent.List(ctx, agent.Query{Q: in.Q, Status: in.Status, Before: in.Before, Limit: limit})
			if err != nil {
				return nil, agentError(err)
			}
			out := AgentTaskList{Tasks: list}
			if len(list) == limit {
				out.Next = list[len(list)-1].ID
			}
			return &struct{ Body AgentTaskList }{out}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "askBuiltinAgent", Method: http.MethodPost, Path: "/api/v1/agent/tasks", Tags: tags, Security: signedIn,
		Summary: "Ask the agent a question, or give it a task on a device",
	},
		func(ctx context.Context, in *struct{ Body AgentTaskInput }) (*struct{ Body agent.AgentTask }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			req := agent.Request{Kind: agent.KindOwner, Mode: agentd.ModeAnswer, Prompt: in.Body.Prompt, By: agent.ByOwner, Priority: 100}
			if in.Body.Device != "" {
				d, err := s.opts.Devices.Get(ctx, in.Body.Device)
				if err != nil {
					return nil, deviceError(err)
				}
				req.Mode, req.Device = agentd.ModeAct, d.ID
			}
			if in.Body.FollowUp != "" {
				prev, err := s.opts.Agent.Get(ctx, in.Body.FollowUp)
				if err != nil {
					return nil, agentError(err)
				}
				req.Context = "Earlier question: " + prev.Task.Prompt + "\n\nYour answer then: " + prev.Task.Answer
			}
			t, err := s.opts.Agent.Submit(ctx, req)
			if err != nil {
				return nil, agentError(err)
			}
			return &struct{ Body agent.AgentTask }{t}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "getAgentTask", Method: http.MethodGet, Path: "/api/v1/agent/tasks/{id}", Tags: tags, Security: signedIn,
		Summary: "A task with everything the agent did: prompt, tool calls with masked arguments and results, hosts reached, answer",
	},
		func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{ Body agent.AgentTaskDetail }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			d, err := s.opts.Agent.Get(ctx, in.ID)
			if err != nil {
				return nil, agentError(err)
			}
			return &struct{ Body agent.AgentTaskDetail }{d}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "cancelAgentTask", Method: http.MethodDelete, Path: "/api/v1/agent/tasks/{id}", Tags: tags, Security: signedIn,
		Summary: "Cancel a queued or running task",
	},
		func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			if err := s.opts.Agent.Cancel(ctx, in.ID); err != nil {
				return nil, agentError(err)
			}
			s.opts.Logger.Info("agent task canceled by the owner", "task", in.ID)
			return nil, nil
		})

	sse.Register(api, huma.Operation{
		OperationID: "agentStream", Method: http.MethodGet, Path: "/api/v1/agent/stream", Tags: tags, Security: signedIn,
		Summary:     "Live task changes and events of the built-in agent",
		Description: "With task, first replays that task's events after after, then follows everything live.",
	}, map[string]any{"update": agent.AgentUpdate{}}, func(ctx context.Context, in *struct {
		Task  string `query:"task" maxLength:"40"`
		After int    `query:"after" minimum:"0"`
	}, send sse.Sender,
	) {
		if _, err := s.session(ctx); err != nil {
			return
		}
		ch, cancel := s.opts.Agent.Subscribe()
		defer cancel()
		if in.Task != "" {
			d, err := s.opts.Agent.Get(ctx, in.Task)
			if err != nil {
				return
			}
			if send.Data(agent.AgentUpdate{Task: &d.Task}) != nil {
				return
			}
			for _, e := range d.Events {
				if e.Seq > in.After {
					if send.Data(agent.AgentUpdate{Event: &e}) != nil {
						return
					}
				}
			}
		}
		beat := time.NewTicker(25 * time.Second)
		defer beat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case u := <-ch:
				if send.Data(u) != nil {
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

func agentError(err error) error {
	var ae *agent.Error
	var de *agentd.Error
	switch {
	case errors.Is(err, agent.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, agent.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.As(err, &ae):
		switch ae.Code {
		case agentd.CodeInvalid:
			return huma.Error422UnprocessableEntity(ae.Message)
		case agent.CodeBudget:
			return huma.Error429TooManyRequests(ae.Error())
		}
		return huma.Error409Conflict(ae.Error())
	case errors.As(err, &de):
		if de.Status == http.StatusBadRequest || de.Status == http.StatusNotFound {
			return huma.Error422UnprocessableEntity(de.Message)
		}
		return huma.Error409Conflict(strings.TrimSpace(de.Code + ": " + de.Message))
	}
	return huma.Error502BadGateway(err.Error())
}
