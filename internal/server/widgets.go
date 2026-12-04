package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holtdroid/molo/internal/apps"
	"github.com/holtdroid/molo/internal/codes"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/widgets"
)

const (
	maxCodeImage = 8 << 20
	maxCodeBody  = maxCodeImage/3*4 + 64<<10
)

// WidgetView is a widget or wallet card with what the panel needs to draw
// it: codes drawn by the server and the icons it refers to.
type WidgetView struct {
	widgets.Item
	Codes map[string]widgets.CodeAsset `json:"codes" doc:"codes drawn from the definition and data, keyed blocks.<i>, blocks.<i>.<j> (inside a row) or code (a wallet card)"`
	Icons map[string]string            `json:"icons" doc:"svg:<name> icons, sanitized SVG with currentColor and var(--accent|--ink|--muted) left for the panel"`
	Apps  []string                     `json:"apps" doc:"packages whose icons GET /api/v1/icons/app/{package} serves"`
}

type RunCardInput struct {
	Action int    `json:"action" minimum:"-1" doc:"index of the wallet card's action, or of the widget's button in document order (rows included); -1 runs refresh.run"`
	Input  string `json:"input,omitempty" maxLength:"2000" doc:"the value an action with input asks for; passed to the script as params.input"`
	Image  []byte `json:"image,omitempty" doc:"input kind code: a PNG or JPEG picture of the code, decoded by the server instead of input"`
	Device string `json:"device,omitempty" doc:"device id or name; may be omitted when there is one device"`
}

type PromptAnswer struct {
	Choice    *int   `json:"choice,omitempty" doc:"choose: the index of the picked option"`
	Confirmed *bool  `json:"confirmed,omitempty" doc:"confirm: yes or no"`
	Value     string `json:"value,omitempty" maxLength:"2000" doc:"input: the value"`
	Image     []byte `json:"image,omitempty" doc:"input kind code: a PNG or JPEG picture of the code, decoded by the server instead of value"`
	Cancel    bool   `json:"cancel,omitempty" doc:"decline to answer: the script's call rejects"`
}

type widgetRef struct {
	Kind string `path:"kind" enum:"widget,wallet"`
	ID   string `path:"id"`
}

func (s *Server) registerWidgets(api huma.API, mux *http.ServeMux) {
	tags := []string{"widgets"}

	huma.Register(api, huma.Operation{
		OperationID: "listWidgets", Method: http.MethodGet, Path: "/api/v1/widgets", Tags: tags, Security: signedIn,
		Summary: "Widgets and wallet cards agents saved, with their data",
	},
		func(ctx context.Context, in *struct {
			Kind string `query:"kind" enum:"widget,wallet" doc:"empty: both"`
		},
		) (*struct{ Body []WidgetView }, error) {
			w, err := s.widgetStore(ctx)
			if err != nil {
				return nil, err
			}
			list, err := w.List(ctx, in.Kind)
			if err != nil {
				return nil, widgetError(err)
			}
			out := make([]WidgetView, 0, len(list))
			for _, it := range list {
				out = append(out, s.widgetView(ctx, it))
			}
			return &struct{ Body []WidgetView }{out}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "getWidget", Method: http.MethodGet, Path: "/api/v1/widgets/{kind}/{id}", Tags: tags, Security: signedIn,
		Summary: "A widget or wallet card with its data",
	},
		func(ctx context.Context, in *widgetRef) (*struct{ Body WidgetView }, error) {
			w, err := s.widgetStore(ctx)
			if err != nil {
				return nil, err
			}
			it, err := w.Get(ctx, in.Kind, in.ID)
			if err != nil {
				return nil, widgetError(err)
			}
			return &struct{ Body WidgetView }{s.widgetView(ctx, it)}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "deleteWidget", Method: http.MethodDelete, Path: "/api/v1/widgets/{kind}/{id}", Tags: tags, Security: signedIn,
		Summary: "Delete a widget or wallet card and its data (a commit in studio.git)", DefaultStatus: http.StatusNoContent,
	},
		func(ctx context.Context, in *widgetRef) (*struct{}, error) {
			w, err := s.widgetStore(ctx)
			if err != nil {
				return nil, err
			}
			if err := w.Delete(ctx, in.Kind, in.ID, "owner"); err != nil {
				return nil, widgetError(err)
			}
			s.opts.Logger.Info("widget deleted", "kind", in.Kind, "id", in.ID)
			return nil, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "runWidgetAction", Method: http.MethodPost, Path: "/api/v1/widgets/{kind}/{id}/run", Tags: tags, Security: signedIn,
		Summary: "Start the script behind a wallet action, a widget button or refresh", DefaultStatus: http.StatusCreated, MaxBodyBytes: maxCodeBody,
		Description: "The run waits in the device's queue like any other (docs/agent-platform.md §7) and is started by the owner.",
	},
		func(ctx context.Context, in *struct {
			Kind string `path:"kind" enum:"widget,wallet"`
			ID   string `path:"id"`
			Body RunCardInput
		},
		) (*struct{ Body runs.Run }, error) {
			w, err := s.widgetStore(ctx)
			if err != nil {
				return nil, err
			}
			if s.opts.Runs == nil {
				return nil, huma.Error503ServiceUnavailable("scripts are not available")
			}
			it, err := w.Get(ctx, in.Kind, in.ID)
			if err != nil {
				return nil, widgetError(err)
			}
			act, err := cardAction(in.Kind, in.ID, it.Spec, in.Body.Action)
			if err != nil {
				return nil, err
			}
			params, err := s.actionParams(ctx, act, in.Body)
			if err != nil {
				return nil, err
			}
			r, err := s.opts.Runs.Start(ctx, runs.StartInput{Slug: act.Run, Params: params, Device: in.Body.Device, By: "owner", Priority: lease.PriorityRun})
			if err != nil {
				return nil, s.runError(err)
			}
			s.opts.Logger.Info("card action", "kind", in.Kind, "id", in.ID, "script", act.Run, "run", r.ID)
			return &struct{ Body runs.Run }{s.maskRun(r)}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "listPrompts", Method: http.MethodGet, Path: "/api/v1/prompts", Tags: tags, Security: signedIn,
		Summary: "Questions running scripts ask the owner (owner.choose, owner.confirm, owner.input)",
	},
		func(ctx context.Context, _ *struct{}) (*struct{ Body []runs.Prompt }, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			out := []runs.Prompt{}
			if s.opts.Runs != nil {
				out = s.opts.Runs.Prompts()
			}
			return &struct{ Body []runs.Prompt }{out}, nil
		})

	huma.Register(api, huma.Operation{
		OperationID: "answerPrompt", Method: http.MethodPost, Path: "/api/v1/prompts/{id}", Tags: tags, Security: signedIn,
		Summary: "Answer or decline a script's question", DefaultStatus: http.StatusNoContent, MaxBodyBytes: maxCodeBody,
	},
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body PromptAnswer
		},
		) (*struct{}, error) {
			if _, err := s.session(ctx); err != nil {
				return nil, err
			}
			if s.opts.Runs == nil {
				return nil, huma.Error404NotFound("no such question")
			}
			a := runs.Answer{Choice: in.Body.Choice, Confirmed: in.Body.Confirmed, Value: in.Body.Value, Cancel: in.Body.Cancel}
			if len(in.Body.Image) > 0 && !a.Cancel {
				text, err := decodeCode(ctx, in.Body.Image)
				if err != nil {
					return nil, err
				}
				a.Value = text
			}
			err := s.opts.Runs.Answer(in.ID, a)
			switch {
			case errors.Is(err, runs.ErrPromptGone):
				return nil, huma.Error404NotFound(err.Error())
			case errors.Is(err, runs.ErrInvalid):
				return nil, huma.Error422UnprocessableEntity(err.Error())
			case err != nil:
				return nil, err
			}
			return nil, nil
		})

	mux.HandleFunc("GET /api/v1/icons/app/{package}", s.serveAppIcon)
}

func (s *Server) widgetStore(ctx context.Context) (*widgets.Store, error) {
	if _, err := s.session(ctx); err != nil {
		return nil, err
	}
	if s.opts.Widgets == nil {
		return nil, huma.Error503ServiceUnavailable("widgets are not available")
	}
	return s.opts.Widgets, nil
}

func (s *Server) widgetView(ctx context.Context, it widgets.Item) WidgetView {
	codes := widgets.Codes(it.Kind, it.ID, it.Spec, it.Data)
	if s.opts.Variables != nil {
		mask := s.opts.Variables.Mask
		var masked widgets.Data
		if b, err := json.Marshal(it.Data); err != nil || json.Unmarshal([]byte(mask(string(b))), &masked) != nil {
			masked = widgets.Data{}
		}
		it.Data = masked
		for k, c := range codes {
			c.Number, c.Error = mask(c.Number), mask(c.Error)
			codes[k] = c
		}
	}
	v := WidgetView{Item: it, Codes: codes, Icons: map[string]string{}}
	svgs, pkgs := widgets.IconRefs(it.Spec, it.Data)
	for _, name := range svgs {
		if svg, err := s.opts.Widgets.IconSVG(ctx, name); err == nil {
			v.Icons["svg:"+name] = svg
		}
	}
	v.Apps = append([]string{}, pkgs...)
	return v
}

type cardAct struct {
	Run    string
	Params json.RawMessage
	Input  *widgets.ActionInput
}

func cardAction(kind, id string, spec []byte, n int) (cardAct, error) {
	doc, err := widgets.Parse(kind, id, spec)
	if err != nil {
		return cardAct{}, widgetError(err)
	}
	var refresh *widgets.Refresh
	var acts []cardAct
	switch d := doc.(type) {
	case *widgets.Wallet:
		refresh = d.Refresh
		for _, a := range d.Actions {
			acts = append(acts, cardAct{Run: a.Run, Params: a.Params, Input: a.Input})
		}
	case *widgets.Widget:
		refresh = d.Refresh
		var walk func(bs []widgets.Block)
		walk = func(bs []widgets.Block) {
			for _, b := range bs {
				if b.Button != nil {
					acts = append(acts, cardAct{Run: b.Button.Run, Params: b.Button.Params})
				}
				if b.Row != nil {
					walk(b.Row.Blocks)
				}
			}
		}
		walk(d.Blocks)
	}
	if n == -1 {
		if refresh == nil {
			return cardAct{}, huma.Error422UnprocessableEntity("this card has no refresh script")
		}
		return cardAct{Run: refresh.Run}, nil
	}
	if n < 0 || n >= len(acts) {
		return cardAct{}, huma.Error422UnprocessableEntity(fmt.Sprintf("action is 0 to %d, or -1 for refresh", len(acts)-1))
	}
	return acts[n], nil
}

func (s *Server) actionParams(ctx context.Context, act cardAct, in RunCardInput) (json.RawMessage, error) {
	params := map[string]any{}
	if len(act.Params) > 0 {
		if err := json.Unmarshal(act.Params, &params); err != nil || params == nil {
			params = map[string]any{}
		}
	}
	if act.Input != nil {
		value := strings.TrimSpace(in.Input)
		if len(in.Image) > 0 && act.Input.Kind == widgets.InputCode {
			text, err := decodeCode(ctx, in.Image)
			if err != nil {
				return nil, err
			}
			value = text
		}
		switch {
		case act.Input.Kind == widgets.InputPhoto:
			return nil, huma.Error422UnprocessableEntity("photo input is not available yet")
		case value == "":
			return nil, huma.Error422UnprocessableEntity("this action needs input: " + string(act.Input.Kind))
		case act.Input.Kind == widgets.InputNumber:
			if _, err := strconv.ParseFloat(value, 64); err != nil {
				return nil, huma.Error422UnprocessableEntity("input must be a number")
			}
		}
		params["input"] = value
	}
	return json.Marshal(params)
}

func decodeCode(ctx context.Context, data []byte) (string, error) {
	if len(data) > maxCodeImage {
		return "", huma.Error413RequestEntityTooLarge(fmt.Sprintf("the picture is over %d MiB", maxCodeImage>>20))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > 40_000_000 {
		return "", huma.Error422UnprocessableEntity("the picture is not a PNG or JPEG of a sensible size")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", huma.Error422UnprocessableEntity("the picture could not be read")
	}
	res, err := codes.Scan(ctx, img, codes.Options{})
	if errors.Is(err, codes.ErrBusy) {
		return "", huma.Error503ServiceUnavailable(err.Error())
	}
	if err != nil {
		return "", err
	}
	if len(res.Codes) == 0 {
		return "", huma.Error422UnprocessableEntity("no code found in the picture; try a sharper one or paste the text")
	}
	return res.Codes[0].Text, nil
}

func (s *Server) runError(err error) error {
	var le *lease.Error
	switch {
	case errors.Is(err, studio.ErrNotFound):
		return huma.Error404NotFound("the card's script is not saved: " + err.Error())
	case errors.Is(err, runs.ErrInvalid), errors.Is(err, mcp.ErrNoDevice):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.As(err, &le):
		return huma.Error409Conflict(err.Error())
	}
	return deviceError(err)
}

func widgetError(err error) error {
	var ve *widgets.ValidationError
	switch {
	case errors.As(err, &ve):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, widgets.ErrInvalid), errors.Is(err, studio.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, widgets.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	}
	return err
}

func (s *Server) serveAppIcon(w http.ResponseWriter, r *http.Request) {
	if _, err := s.opts.Owner.Authenticate(r.Context(), request(r.Context()).cookie); err != nil {
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	pkg := r.PathValue("package")
	if s.opts.Widgets == nil || s.opts.Widgets.AppIcons == nil || apps.Valid(pkg) != nil {
		http.NotFound(w, r)
		return
	}
	data, err := s.opts.Widgets.AppIcons.AppIcon(r.Context(), pkg)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}
