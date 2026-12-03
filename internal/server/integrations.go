package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/integrations"
)

func (s *Server) registerIntegrations(api huma.API) {
	tags := []string{"integrations"}

	huma.Register(api, huma.Operation{OperationID: "getIntegrations", Method: http.MethodGet, Path: "/api/v1/integrations", Tags: tags, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body integrations.State }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			st, err := s.opts.Integrations.State(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body integrations.State }{st}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "setIntegrations", Method: http.MethodPut, Path: "/api/v1/integrations", Tags: tags, Security: signedIn,
		Summary: "Pause or resume achievements; refused when MOLO_INTEGRATIONS=off",
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Achievements bool `json:"achievements"`
			}
		},
		) (*struct{ Body integrations.State }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			st, err := s.opts.Integrations.SetAchievements(ctx, in.Body.Achievements)
			if err != nil {
				return nil, apiError(err)
			}
			return &struct{ Body integrations.State }{st}, nil
		})
}
