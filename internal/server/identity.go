package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/identity"
	"github.com/holtdroid/molo/moloid"
)

type Phrase struct {
	Phrase string `json:"phrase" doc:"12-word recovery phrase; looks like a wallet phrase but isn't one"`
}

type GeneratedPhrase struct {
	Phrase string `json:"phrase"`
	ID     string `json:"id"`
	Env    string `json:"env" doc:"the line to put into the server's environment"`
}

func (s *Server) registerIdentity(api huma.API) {
	tags := []string{"identity"}

	huma.Register(api, huma.Operation{OperationID: "getIdentity", Method: http.MethodGet, Path: "/api/v1/identity", Tags: tags, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body identity.Status }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			return &struct{ Body identity.Status }{s.opts.Identity.Status()}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "revealIdentity", Method: http.MethodPost, Path: "/api/v1/identity/reveal", Tags: tags, Security: signedIn,
		Summary: "Show the stored recovery phrase; needs a sign-in in the last 5 minutes",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body Phrase }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			phrase, err := s.opts.Identity.Reveal()
			if err != nil {
				return nil, apiError(err)
			}
			s.opts.Logger.Info("recovery phrase revealed")
			return &struct{ Body Phrase }{Phrase{phrase}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "useIdentity", Method: http.MethodPost, Path: "/api/v1/identity/use", Tags: tags, Security: signedIn,
		Summary:     "Use a phrase from another server",
		Description: "Without merge the server switches to the phrase's ID. With merge, progress of the current ID moves into the phrase's ID and the server switches; when the ID is set by environment, the phrase's ID is merged into the current one instead. Merging can't be undone. Needs a recent sign-in.",
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Phrase string `json:"phrase" minLength:"1"`
				Merge  bool   `json:"merge,omitempty" doc:"move progress between the two IDs; can't be undone"`
			}
		},
		) (*struct{ Body identity.UseResult }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			res, err := s.opts.Identity.Use(ctx, in.Body.Phrase, in.Body.Merge)
			if err != nil {
				return nil, apiError(err)
			}
			return &struct{ Body identity.UseResult }{res}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "generateIdentity", Method: http.MethodPost, Path: "/api/v1/identity/generate", Tags: tags, Security: signedIn,
		Summary: "A fresh phrase for MOLO_IDENTITY; the server doesn't keep it",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body GeneratedPhrase }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			id, err := moloid.Generate(nil)
			if err != nil {
				return nil, err
			}
			return &struct{ Body GeneratedPhrase }{GeneratedPhrase{Phrase: id.Mnemonic(), ID: id.ID(), Env: "MOLO_IDENTITY=" + id.Mnemonic()}}, nil
		})
}
