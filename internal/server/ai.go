package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/owner"
	"github.com/holtdroid/molo/internal/vars"
)

type AIState struct {
	Settings    ai.Config `json:"settings"`
	MissingKeys []string  `json:"missingKeys" doc:"providers whose key secret is not set"`
}

type AIKeyInput struct {
	Provider string `json:"provider" doc:"the provider the key is for"`
	Value    string `json:"value" minLength:"4" maxLength:"4096" doc:"stored as the provider's key secret (keySecret, or AI_<NAME>_KEY when that is empty); never returned"`
}

type PutAIInput struct {
	Settings ai.Config    `json:"settings"`
	Keys     []AIKeyInput `json:"keys,omitempty" maxItems:"16" doc:"new API keys; setting one needs a recent sign-in"`
}

func (s *Server) registerAI(api huma.API) {
	tags := []string{"ai"}

	huma.Register(api, huma.Operation{
		OperationID: "getAI", Method: http.MethodGet, Path: "/api/v1/ai", Tags: tags, Security: signedIn,
		Summary: "AI providers and budgets; keys are never returned",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body AIState }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			st, err := s.opts.AI.Settings(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body AIState }{AIState{Settings: st, MissingKeys: s.opts.AI.MissingKeys(ctx, st)}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "putAI", Method: http.MethodPut, Path: "/api/v1/ai", Tags: tags, Security: signedIn,
		Summary: "Replace the AI providers and budgets, and store new keys as server secrets",
	},
		func(ctx context.Context, in *struct{ Body PutAIInput }) (*struct{ Body AIState }, error) {
			sess, err := s.session(ctx)
			if err != nil {
				return nil, err
			}
			if len(in.Body.Keys) > 0 && !sess.Recent(s.opts.Now()) {
				return nil, apiError(owner.ErrReauth)
			}
			st, err := ai.Normalize(in.Body.Settings)
			if err != nil {
				return nil, aiError(err)
			}
			for _, k := range in.Body.Keys {
				i := -1
				for j, p := range st.Providers {
					if p.Name == k.Provider {
						i = j
					}
				}
				if i < 0 {
					return nil, huma.Error422UnprocessableEntity("a key for " + k.Provider + ", which is not in the list")
				}
				if st.Providers[i].KeySecret == "" {
					st.Providers[i].KeySecret = ai.DefaultKeySecret(k.Provider)
				}
			}
			stored, err := s.opts.AI.Settings(ctx)
			if err != nil {
				return nil, err
			}
			if ai.SendsKeysElsewhere(stored, st) && !sess.Recent(s.opts.Now()) {
				return nil, apiError(owner.ErrReauth)
			}
			for _, k := range in.Body.Keys {
				for _, p := range st.Providers {
					if p.Name != k.Provider {
						continue
					}
					if _, err := s.opts.Variables.Put(ctx, vars.Input{Name: p.KeySecret, Kind: vars.KindSecret, Value: strings.TrimSpace(k.Value)}); err != nil {
						return nil, variableError(err)
					}
					s.opts.Logger.Info("ai key set", "provider", p.Name, "secret", p.KeySecret)
				}
			}
			st, err = s.opts.AI.Save(ctx, st)
			if err != nil {
				return nil, aiError(err)
			}
			s.opts.Logger.Info("ai settings saved", "providers", len(st.Providers), "default", st.Default)
			return &struct{ Body AIState }{AIState{Settings: st, MissingKeys: s.opts.AI.MissingKeys(ctx, st)}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "testAIProvider", Method: http.MethodPost, Path: "/api/v1/ai/providers/{name}/test", Tags: tags, Security: signedIn,
		Summary: "Send a one-word request to a saved provider; it counts toward the server budget",
	},
		func(ctx context.Context, in *struct {
			Name string `path:"name"`
		},
		) (*struct{ Body ai.Result }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			res, err := s.opts.AI.Test(ctx, in.Name)
			if err != nil {
				return nil, aiError(err)
			}
			return &struct{ Body ai.Result }{res}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "getAIUsage", Method: http.MethodGet, Path: "/api/v1/ai/usage", Tags: tags, Security: signedIn,
		Summary: "AI usage of a month: totals, scripts, models and the latest calls",
	},
		func(ctx context.Context, in *struct {
			Month string `query:"month" doc:"YYYY-MM in UTC; empty is this month"`
		},
		) (*struct{ Body ai.Usage }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			u, err := s.opts.AI.Usage(ctx, in.Month)
			if err != nil {
				return nil, aiError(err)
			}
			return &struct{ Body ai.Usage }{u}, nil
		})
}

func aiError(err error) error {
	if errors.Is(err, ai.ErrInvalid) {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	switch ai.Code(err) {
	case ai.CodeInvalid:
		return huma.Error422UnprocessableEntity(err.Error())
	case ai.CodeUnconfigured:
		return huma.Error409Conflict(err.Error())
	case ai.CodeBudget:
		return huma.Error429TooManyRequests(err.Error())
	case ai.CodeTimeout:
		return huma.Error504GatewayTimeout(err.Error())
	case ai.CodeProvider, ai.CodeOutput:
		return huma.Error502BadGateway(err.Error())
	}
	return err
}
