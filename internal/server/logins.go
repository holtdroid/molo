package server

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/vars"
)

type PutLoginInput struct {
	Script   string   `json:"script,omitempty" doc:"script slug for a script-scoped entry; empty for the server scope"`
	Title    string   `json:"title" maxLength:"200"`
	Username string   `json:"username,omitempty" maxLength:"500"`
	Password string   `json:"password,omitempty" maxLength:"1024" doc:"at least 4 characters; empty keeps the stored password"`
	TOTP     *string  `json:"totp,omitempty" doc:"base32 seed or otpauth://totp URI; omitted keeps it, empty removes it"`
	Notes    *string  `json:"notes,omitempty" maxLength:"4096" doc:"omitted keeps them, empty removes them"`
	Apps     []string `json:"apps,omitempty" maxItems:"20" doc:"package names the login is for"`
	Sites    []string `json:"sites,omitempty" maxItems:"20" doc:"site origins the login is for"`
}

type loginRef struct {
	Name   string `path:"name"`
	Script string `query:"script" doc:"script slug; empty for the server scope"`
}

type TOTPCode struct {
	Code       string    `json:"code"`
	ValidUntil time.Time `json:"validUntil"`
}

type ImportLoginsInput struct {
	CSV string `json:"csv" maxLength:"2097152" doc:"a Bitwarden, 1Password or Chrome CSV export"`
}

func (s *Server) registerLogins(api huma.API) {
	tags := []string{"variables"}

	huma.Register(api, huma.Operation{
		OperationID: "putLogin", Method: http.MethodPut, Path: "/api/v1/logins/{name}", Tags: tags, Security: signedIn,
		Summary: "Create or edit a login entry; needs a recent sign-in",
	},
		func(ctx context.Context, in *struct {
			Name string `path:"name"`
			Body PutLoginInput
		},
		) (*struct{ Body vars.Variable }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			b := in.Body
			v, err := s.opts.Variables.PutLogin(ctx, vars.LoginInput{
				Script: b.Script, Name: in.Name, Title: b.Title, Username: b.Username, Password: b.Password,
				TOTP: b.TOTP, Notes: b.Notes, Apps: b.Apps, Sites: b.Sites,
			})
			if err != nil {
				return nil, variableError(err)
			}
			s.opts.Logger.Info("login set", "name", v.Name, "script", v.Script)
			return &struct{ Body vars.Variable }{v}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "revealLogin", Method: http.MethodPost, Path: "/api/v1/logins/{name}/reveal", Tags: tags, Security: signedIn,
		Summary: "A login with its password, TOTP seed and notes; needs a recent sign-in",
	},
		func(ctx context.Context, in *loginRef) (*struct{ Body vars.Login }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			l, err := s.opts.Variables.LoginAt(ctx, in.Script, in.Name)
			if err != nil {
				return nil, variableError(err)
			}
			s.opts.Logger.Info("login revealed", "name", in.Name, "script", in.Script)
			return &struct{ Body vars.Login }{l}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "loginCode", Method: http.MethodGet, Path: "/api/v1/logins/{name}/totp", Tags: tags, Security: signedIn,
		Summary: "The login's current one-time code; needs a recent sign-in",
	},
		func(ctx context.Context, in *loginRef) (*struct{ Body TOTPCode }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			l, err := s.opts.Variables.LoginAt(ctx, in.Script, in.Name)
			if err != nil {
				return nil, variableError(err)
			}
			code, until, err := l.Code(s.opts.Now())
			if err != nil {
				return nil, variableError(err)
			}
			return &struct{ Body TOTPCode }{TOTPCode{Code: code, ValidUntil: until}}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "importLogins", Method: http.MethodPost, Path: "/api/v1/logins/import", Tags: tags, Security: signedIn,
		Summary: "Import logins from a password manager's CSV export; needs a recent sign-in", MaxBodyBytes: 3 << 20,
		Description: "Bitwarden, 1Password and Chrome exports. Entries go to the server scope with names from their titles; existing entries are never replaced.",
	},
		func(ctx context.Context, in *struct{ Body ImportLoginsInput }) (*struct{ Body vars.ImportResult }, error) {
			if _, err := s.recentSession(ctx); err != nil {
				return nil, err
			}
			res, err := s.opts.Variables.Import(ctx, []byte(in.Body.CSV))
			if err != nil {
				return nil, variableError(err)
			}
			s.opts.Logger.Info("logins imported", "format", res.Format, "imported", len(res.Imported), "skipped", len(res.Skipped))
			return &struct{ Body vars.ImportResult }{res}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "listVariableRequests", Method: http.MethodGet, Path: "/api/v1/variables/requests", Tags: tags, Security: signedIn,
		Summary: "Values agents asked the owner for; setting the value answers a request",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []vars.ValueRequest }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			list, err := s.opts.Variables.Requests(ctx)
			return &struct{ Body []vars.ValueRequest }{list}, err
		})

	huma.Register(api, huma.Operation{
		OperationID: "dismissVariableRequest", Method: http.MethodDelete, Path: "/api/v1/variables/requests/{id}", Tags: tags, Security: signedIn,
		Summary: "Dismiss an agent's request without setting a value", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			return nil, variableError(s.opts.Variables.Dismiss(ctx, in.ID))
		})
}
