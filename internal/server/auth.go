package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/owner"
)

type AuthStatus struct {
	SetupRequired bool `json:"setupRequired" doc:"no owner yet: open the setup link from the server's log"`
	PasswordSet   bool `json:"passwordSet"`
	Passkeys      bool `json:"passkeys" doc:"at least one passkey is registered"`
	SignedIn      bool `json:"signedIn"`
}

type sessionOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

type challengeOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		Options json.RawMessage `json:"options" doc:"PublicKeyCredentialRequestOptions or ...CreationOptions in their JSON form"`
	}
}

type Me struct {
	AuthTime     time.Time       `json:"authTime" doc:"when this session last signed in with a password or passkey"`
	RecentUntil  time.Time       `json:"recentUntil" doc:"until then, sensitive actions need no new sign-in"`
	Expires      time.Time       `json:"expires"`
	PasswordSet  bool            `json:"passwordSet"`
	Passkeys     []owner.Passkey `json:"passkeys"`
	TokensReview *time.Time      `json:"tokensReview,omitempty" doc:"a recovery link or a password change replaced the credentials at this time while older MCP tokens exist: ask the owner to review them; revoke-all or dismissing the review clears it"`
}

func (s *Server) signIn(sess owner.Session, err error) (*sessionOutput, error) {
	if err != nil {
		return nil, apiError(err)
	}
	return &sessionOutput{SetCookie: []http.Cookie{s.opts.Owner.Cookie(sess), s.opts.Owner.ClearChallenge()}}, nil
}

func challenge(options any, cookie http.Cookie, err error) (*challengeOutput, error) {
	if err != nil {
		return nil, apiError(err)
	}
	raw, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	out := &challengeOutput{SetCookie: cookie}
	out.Body.Options = raw
	return out, nil
}

func (s *Server) registerAuth(api huma.API) {
	tags := []string{"auth"}

	huma.Register(api, huma.Operation{
		OperationID: "getAuth", Method: http.MethodGet, Path: "/api/v1/auth", Tags: tags,
		Summary: "Whether the server is set up and the caller signed in",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body AuthStatus }, error) {
			st, err := s.opts.Owner.Status(ctx)
			if err != nil {
				return nil, err
			}
			_, authErr := s.opts.Owner.Authenticate(ctx, request(ctx).cookie)
			return &struct{ Body AuthStatus }{AuthStatus{
				SetupRequired: !st.Exists, PasswordSet: st.PasswordSet, Passkeys: st.Passkeys > 0, SignedIn: authErr == nil,
			}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "setup", Method: http.MethodPost, Path: "/api/v1/auth/setup", Tags: tags,
		Summary: "Set the owner's password through the setup or a recovery link", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Token    string `json:"token" minLength:"1" doc:"the token from the link's #token= fragment"`
				Password string `json:"password" minLength:"12" maxLength:"256"`
			}
		},
		) (*sessionOutput, error) {
			if err := s.throttle(ctx); err != nil {
				return nil, err
			}
			return s.signIn(s.opts.Owner.Setup(ctx, in.Body.Token, in.Body.Password))
		})

	huma.Register(api, huma.Operation{
		OperationID: "login", Method: http.MethodPost, Path: "/api/v1/auth/login", Tags: tags,
		Summary: "Sign in with the password; also refreshes a recent sign-in", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Password string `json:"password" minLength:"1" maxLength:"256"`
			}
		},
		) (*sessionOutput, error) {
			if err := s.throttle(ctx); err != nil {
				return nil, err
			}
			return s.signIn(s.opts.Owner.Login(ctx, in.Body.Password))
		})

	huma.Register(api, huma.Operation{
		OperationID: "logout", Method: http.MethodPost, Path: "/api/v1/auth/logout", Tags: tags,
		DefaultStatus: http.StatusNoContent,
	},
		func(context.Context, *struct{}) (*sessionOutput, error) {
			return &sessionOutput{SetCookie: []http.Cookie{s.opts.Owner.ClearCookie()}}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "beginPasskeyLogin", Method: http.MethodPost, Path: "/api/v1/auth/passkey/login/begin", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*challengeOutput, error) {
			opts, cookie, err := s.opts.Owner.BeginLogin(ctx)
			return challenge(opts, cookie, err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "finishPasskeyLogin", Method: http.MethodPost, Path: "/api/v1/auth/passkey/login/finish", Tags: tags,
		DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Challenge string `cookie:"molo_webauthn"`
			Body      struct {
				Credential json.RawMessage `json:"credential" doc:"the PublicKeyCredential from the browser, as JSON"`
			}
		},
		) (*sessionOutput, error) {
			if err := s.throttle(ctx); err != nil {
				return nil, err
			}
			return s.signIn(s.opts.Owner.FinishLogin(ctx, in.Challenge, in.Body.Credential))
		})

	huma.Register(api, huma.Operation{
		OperationID: "beginPasskeyRegister", Method: http.MethodPost, Path: "/api/v1/auth/passkey/register/begin", Tags: tags,
		Summary: "Start adding a passkey: with a setup or recovery link, or signed in recently",
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Token string `json:"token,omitempty"`
			}
		},
		) (*challengeOutput, error) {
			sess := s.optionalSession(ctx)
			opts, cookie, err := s.opts.Owner.BeginRegister(ctx, in.Body.Token, sess)
			return challenge(opts, cookie, err)
		})

	huma.Register(api, huma.Operation{
		OperationID: "finishPasskeyRegister", Method: http.MethodPost, Path: "/api/v1/auth/passkey/register/finish", Tags: tags,
		DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			Challenge string `cookie:"molo_webauthn"`
			Body      struct {
				Token      string          `json:"token,omitempty"`
				Name       string          `json:"name,omitempty" maxLength:"64"`
				Credential json.RawMessage `json:"credential" doc:"the PublicKeyCredential from the browser, as JSON"`
			}
		},
		) (*sessionOutput, error) {
			if err := s.throttle(ctx); err != nil {
				return nil, err
			}
			sess := s.optionalSession(ctx)
			return s.signIn(s.opts.Owner.FinishRegister(ctx, in.Challenge, in.Body.Token, in.Body.Name, sess, in.Body.Credential))
		})

	huma.Register(api, huma.Operation{
		OperationID: "setPassword", Method: http.MethodPut, Path: "/api/v1/auth/password", Tags: tags,
		Summary: "Set or change the password; needs a recent sign-in and signs out every other session", DefaultStatus: http.StatusNoContent, Security: signedIn,
	},
		func(ctx context.Context, in *struct {
			Body struct {
				Password string `json:"password" minLength:"12" maxLength:"256"`
			}
		},
		) (*sessionOutput, error) {
			sess, err := s.session(ctx)
			if err != nil {
				return nil, err
			}
			return s.signIn(s.opts.Owner.ChangePassword(ctx, sess, in.Body.Password))
		})

	huma.Register(api, huma.Operation{
		OperationID: "deletePasskey", Method: http.MethodDelete, Path: "/api/v1/auth/passkeys/{id}", Tags: tags,
		Summary: "Remove a passkey; needs a recent sign-in and signs out every other session", DefaultStatus: http.StatusNoContent, Security: signedIn,
	},
		func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*sessionOutput, error) {
			sess, err := s.session(ctx)
			if err != nil {
				return nil, err
			}
			return s.signIn(s.opts.Owner.DeletePasskey(ctx, sess, in.ID))
		})

	huma.Register(api, huma.Operation{OperationID: "getMe", Method: http.MethodGet, Path: "/api/v1/me", Tags: tags, Security: signedIn},
		func(ctx context.Context, _ *struct{}) (*struct{ Body Me }, error) {
			sess, err := s.session(ctx)
			if err != nil {
				return nil, err
			}
			st, err := s.opts.Owner.Status(ctx)
			if err != nil {
				return nil, err
			}
			keys, err := s.opts.Owner.Passkeys(ctx)
			if err != nil {
				return nil, err
			}
			review, err := s.tokensReview(ctx)
			if err != nil {
				return nil, err
			}
			return &struct{ Body Me }{Me{
				AuthTime: sess.AuthTime, RecentUntil: sess.AuthTime.Add(owner.RecentAuth), Expires: sess.Expires,
				PasswordSet: st.PasswordSet, Passkeys: keys, TokensReview: review,
			}}, nil
		})
}

func (s *Server) optionalSession(ctx context.Context) *owner.Session {
	sess, err := s.opts.Owner.Authenticate(ctx, request(ctx).cookie)
	if err != nil {
		return nil
	}
	return &sess
}
