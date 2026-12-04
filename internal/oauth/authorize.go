package oauth

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tokens"
)

type AuthorizeParams struct {
	ResponseType        string `query:"response_type" json:"response_type"`
	ClientID            string `query:"client_id" json:"client_id"`
	RedirectURI         string `query:"redirect_uri" json:"redirect_uri"`
	CodeChallenge       string `query:"code_challenge" json:"code_challenge"`
	CodeChallengeMethod string `query:"code_challenge_method" json:"code_challenge_method"`
	State               string `query:"state" json:"state,omitempty"`
	Scope               string `query:"scope" json:"scope,omitempty"`
	Resource            string `query:"resource" json:"resource,omitempty"`
}

type Request struct {
	Params    AuthorizeParams
	Client    Client
	Resource  string
	Requested []tokens.Capability
	Bound     string
}

// Error is an authorization request the server refuses.
type Error struct {
	Code        string
	Description string
}

func (e *Error) Error() string { return e.Code + ": " + e.Description }

type Consent struct {
	Preset       tokens.Preset
	Capabilities []tokens.Capability
	Devices      []string
}

// Check validates an authorization request before the owner sees it.
func (s *Server) Check(ctx context.Context, p AuthorizeParams) (Request, error) {
	c, err := s.client(ctx, p.ClientID)
	if err != nil {
		return Request{}, err
	}
	bound := p.RedirectURI
	if p.RedirectURI == "" && len(c.RedirectURIs) == 1 {
		p.RedirectURI = c.RedirectURIs[0]
	}
	if p.RedirectURI == "" || !slices.ContainsFunc(c.RedirectURIs, func(r string) bool { return redirectMatches(r, p.RedirectURI) }) {
		return Request{}, ErrBadRedirect
	}
	switch {
	case p.ResponseType != "code":
		return Request{}, &Error{"unsupported_response_type", "response_type must be code"}
	case p.CodeChallenge == "" || p.CodeChallengeMethod != "S256":
		return Request{}, &Error{"invalid_request", "PKCE is required: code_challenge with code_challenge_method S256"}
	case len(p.CodeChallenge) < 43 || len(p.CodeChallenge) > 128:
		return Request{}, &Error{"invalid_request", "code_challenge is not an S256 challenge"}
	}
	resource, err := s.resource(p.Resource)
	if err != nil {
		return Request{}, err
	}
	req := Request{Params: p, Client: c, Resource: resource, Bound: bound}
	known := tokens.All()
	for sc := range strings.FieldsSeq(p.Scope) {
		if c := tokens.Capability(sc); slices.Contains(known, c) && !slices.Contains(req.Requested, c) {
			req.Requested = append(req.Requested, c)
		}
	}
	return req, nil
}

func (s *Server) resource(r string) (string, error) {
	if r == "" || strings.TrimSuffix(r, "/") == s.opts.Resource {
		return s.opts.Resource, nil
	}
	return "", &Error{"invalid_target", "resource must be " + s.opts.Resource}
}

// Approve issues an authorization code for what the owner consented to and
// returns where to send the browser.
func (s *Server) Approve(ctx context.Context, req Request, c Consent) (string, error) {
	if err := tokens.CheckGrant(c.Preset, c.Capabilities); err != nil {
		return "", err
	}
	if err := tokens.CheckDevices(c.Devices); err != nil {
		return "", err
	}
	code := randomString()
	caps := make([]string, len(c.Capabilities))
	for i, cp := range c.Capabilities {
		caps[i] = string(cp)
	}
	now := s.opts.Now().UTC()
	if err := s.opts.DB.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
		Hash: hash(code), ClientID: req.Client.ID, RedirectUri: req.Bound, Challenge: req.Params.CodeChallenge,
		Resource: req.Resource, Preset: string(c.Preset), Capabilities: strings.Join(caps, " "), Devices: strings.Join(c.Devices, " "),
		ExpiresAt: now.Add(CodeTTL),
	}); err != nil {
		return "", err
	}
	if err := s.opts.DB.UseOAuthClient(ctx, db.UseOAuthClientParams{UsedAt: now, ID: req.Client.ID}); err != nil {
		return "", err
	}
	s.opts.Logger.Info("oauth consent", "client", req.Client.ID, "preset", c.Preset, "devices", len(c.Devices))
	return s.redirect(req, url.Values{"code": {code}}), nil
}

// Deny returns where to send the browser when the owner declines.
func (s *Server) Deny(req Request) string {
	return s.redirect(req, url.Values{"error": {"access_denied"}, "error_description": {"the owner declined"}})
}

func (s *Server) redirect(req Request, v url.Values) string {
	u, err := url.Parse(req.Params.RedirectURI)
	if err != nil {
		return ""
	}
	q := u.Query()
	maps.Copy(q, v)
	if req.Params.State != "" {
		q.Set("state", req.Params.State)
	}
	q.Set("iss", s.opts.Origin)
	u.RawQuery = q.Encode()
	return u.String()
}

// RedirectHost is the host the owner's browser goes back to.
func (r Request) RedirectHost() string {
	u, err := url.Parse(r.Params.RedirectURI)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (r Request) Loopback() bool { return loopback(r.RedirectHost()) }

func IsRequestError(err error) bool {
	var e *Error
	return errors.Is(err, ErrUnknownClient) || errors.Is(err, ErrBadRedirect) || errors.As(err, &e)
}
