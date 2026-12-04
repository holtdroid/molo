package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/oauth"
	"github.com/holtdroid/molo/internal/tokens"
)

type OAuthRequest struct {
	ClientID     string                         `json:"clientId"`
	Client       string                         `json:"client" doc:"the name the client registered with; anyone can register any name"`
	RedirectHost string                         `json:"redirectHost" doc:"where the browser goes back to"`
	Loopback     bool                           `json:"loopback" doc:"the redirect goes to this computer: any local program could be the client"`
	Requested    []tokens.Capability            `json:"requested" doc:"capabilities the client asked for in scope"`
	Presets      map[string][]tokens.Capability `json:"presets"`
}

type OAuthDecision struct {
	Request      oauth.AuthorizeParams `json:"request"`
	Approve      bool                  `json:"approve"`
	Preset       tokens.Preset         `json:"preset,omitempty" enum:"assistant,viewer,automation"`
	Capabilities []tokens.Capability   `json:"capabilities,omitempty" doc:"part of the preset's capabilities"`
	Devices      []string              `json:"devices,omitempty" doc:"device ids the connector may use; empty: every device"`
}

type OAuthRedirect struct {
	Redirect string `json:"redirect" doc:"send the browser here"`
}

func oauthError(err error) error {
	var e *oauth.Error
	switch {
	case errors.Is(err, oauth.ErrUnknownClient):
		return huma.Error400BadRequest("unknown client: add the connector again so that it registers anew")
	case errors.Is(err, oauth.ErrBadRedirect):
		return huma.Error400BadRequest("the redirect address is not one this client registered")
	case errors.As(err, &e):
		return huma.Error400BadRequest(e.Description)
	case errors.Is(err, tokens.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}

func (s *Server) registerOAuth(api huma.API, mux *http.ServeMux) {
	o := s.opts.OAuth
	if o != nil {
		meta := auth.ProtectedResourceMetadataHandler(o.ResourceMetadata())
		mux.Handle(oauth.MetadataPath, meta)
		mux.Handle(oauth.MetadataPath+mcp.Path, meta)
		mux.HandleFunc(oauth.ServerMetaPath, o.ServerMetadata)
		mux.HandleFunc(oauth.RegisterPath, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && !s.registrations.Allow(request(r.Context()).ip) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":"temporarily_unavailable","error_description":"too many registrations, wait a minute"}`))
				return
			}
			o.Register(w, r)
		})
		mux.HandleFunc(oauth.TokenPath, o.Token)
		mux.HandleFunc(oauth.RevokePath, o.Revoke)
	}
	errOff := huma.Error404NotFound("OAuth is not available on this server")

	tags := []string{"oauth"}
	presets := map[string][]tokens.Capability{
		string(tokens.PresetAssistant):  tokens.PresetAssistant.Capabilities(),
		string(tokens.PresetViewer):     tokens.PresetViewer.Capabilities(),
		string(tokens.PresetAutomation): tokens.PresetAutomation.Capabilities(),
	}
	huma.Register(api, huma.Operation{
		OperationID: "getOAuthRequest", Method: http.MethodGet, Path: "/api/v1/oauth/authorize", Tags: tags,
		Summary: "Check an OAuth authorization request before the owner consents",
	}, func(ctx context.Context, in *oauth.AuthorizeParams) (*struct{ Body OAuthRequest }, error) {
		if o == nil {
			return nil, errOff
		}
		req, err := o.Check(ctx, *in)
		if err != nil {
			return nil, oauthError(err)
		}
		return &struct{ Body OAuthRequest }{OAuthRequest{
			ClientID: req.Client.ID, Client: req.Client.Name, RedirectHost: req.RedirectHost(), Loopback: req.Loopback(),
			Requested: req.Requested, Presets: presets,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "decideOAuthRequest", Method: http.MethodPost, Path: "/api/v1/oauth/authorize", Tags: tags, Security: signedIn,
		Summary: "Approve or decline an OAuth authorization request; approving needs a recent sign-in",
	}, func(ctx context.Context, in *struct{ Body OAuthDecision }) (*struct{ Body OAuthRedirect }, error) {
		if o == nil {
			return nil, errOff
		}
		d := in.Body
		if d.Approve {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
		} else if _, err := s.session(ctx); err != nil {
			return nil, err
		}
		req, err := o.Check(ctx, d.Request)
		if err != nil {
			return nil, oauthError(err)
		}
		if !d.Approve {
			s.opts.Logger.Info("oauth declined", "client", req.Client.ID)
			return &struct{ Body OAuthRedirect }{OAuthRedirect{o.Deny(req)}}, nil
		}
		if len(d.Devices) > 0 {
			list, err := s.opts.Devices.List(ctx)
			if err != nil {
				return nil, deviceError(err)
			}
			for _, id := range d.Devices {
				if !slices.ContainsFunc(list, func(dv devices.Device) bool { return dv.ID == id }) {
					return nil, huma.Error422UnprocessableEntity("no device " + id)
				}
			}
		}
		to, err := o.Approve(ctx, req, oauth.Consent{Preset: d.Preset, Capabilities: d.Capabilities, Devices: slices.Compact(slices.Sorted(slices.Values(d.Devices)))})
		if err != nil {
			return nil, oauthError(err)
		}
		return &struct{ Body OAuthRedirect }{OAuthRedirect{to}}, nil
	})
}
