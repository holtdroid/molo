package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/owner"
	"github.com/holtdroid/molo/internal/vars"
)

type PutVariableInput struct {
	Kind   vars.Kind `json:"kind" enum:"var,secret" doc:"var: readable by agents and in the panel; secret: write-only, masked in every output"`
	Value  string    `json:"value" maxLength:"32768" doc:"a secret needs at least 4 characters"`
	Script string    `json:"script,omitempty" doc:"script slug for a script-scoped value; empty for the server scope"`
}

type variableRef struct {
	Name   string `path:"name" doc:"A–Z, 0–9 and _, starts with a letter"`
	Script string `query:"script" doc:"script slug; empty for the server scope"`
}

func (s *Server) registerVariables(api huma.API) {
	tags := []string{"variables"}

	huma.Register(api, huma.Operation{
		OperationID: "listVariables", Method: http.MethodGet, Path: "/api/v1/variables", Tags: tags, Security: signedIn,
		Summary: "Variables and secrets; secret values are never returned",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []vars.Variable }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			list, err := s.opts.Variables.List(ctx)
			return &struct{ Body []vars.Variable }{list}, err
		})

	huma.Register(api, huma.Operation{
		OperationID: "putVariable", Method: http.MethodPut, Path: "/api/v1/variables/{name}", Tags: tags, Security: signedIn,
		Summary: "Create or replace a variable; a secret, or replacing a secret or login, needs a recent sign-in",
	},
		func(ctx context.Context, in *struct {
			Name string `path:"name"`
			Body PutVariableInput
		},
		) (*struct{ Body vars.Variable }, error) {
			if err := s.variableAccess(ctx, in.Body.Script, in.Name, in.Body.Kind); err != nil {
				return nil, err
			}
			v, err := s.opts.Variables.Put(ctx, vars.Input{Script: in.Body.Script, Name: in.Name, Kind: in.Body.Kind, Value: in.Body.Value})
			if err != nil {
				return nil, variableError(err)
			}
			s.opts.Logger.Info("variable set", "name", v.Name, "kind", v.Kind, "script", v.Script)
			return &struct{ Body vars.Variable }{v}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteVariable", Method: http.MethodDelete, Path: "/api/v1/variables/{name}", Tags: tags, Security: signedIn,
		Summary: "Delete a variable; a secret or login needs a recent sign-in", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *variableRef) (*struct{}, error) {
			if err := s.variableAccess(ctx, in.Script, in.Name, ""); err != nil {
				return nil, err
			}
			if err := s.opts.Variables.Delete(ctx, in.Script, in.Name); err != nil {
				return nil, variableError(err)
			}
			s.opts.Logger.Info("variable deleted", "name", in.Name, "script", in.Script)
			return nil, nil
		})
}

func (s *Server) variableAccess(ctx context.Context, script, name string, kind vars.Kind) error {
	sess, err := s.session(ctx)
	if err != nil {
		return err
	}
	if !vars.ValidName(name) {
		return huma.Error422UnprocessableEntity("a name is A–Z, 0–9 and _, starts with a letter, at most 64 characters")
	}
	stored, err := s.opts.Variables.Kind(ctx, script, name)
	if err != nil && !errors.Is(err, vars.ErrNotFound) {
		return err
	}
	if (kind == vars.KindSecret || stored == vars.KindSecret || stored == vars.KindLogin) && !sess.Recent(s.opts.Now()) {
		return apiError(owner.ErrReauth)
	}
	return nil
}

func variableError(err error) error {
	switch {
	case errors.Is(err, vars.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, vars.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, vars.ErrSealed):
		return huma.Error409Conflict(err.Error())
	}
	return err
}
