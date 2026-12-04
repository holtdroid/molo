package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/widgets"
)

const (
	AppMIME        = "text/html;profile=mcp-app"
	widgetTemplate = "ui://molo/{kind}/{id}"
)

// AttachWidgets turns on molo_studio's widget.*, wallet.* and icon.save and
// the ui://molo/… resources; call it before serving.
func (s *Server) AttachWidgets(w *widgets.Store) {
	s.opts.Widgets = w
}

func (s *Server) widgetsOn() bool { return s.opts.Widgets != nil }

type WidgetInput struct {
	Spec   map[string]any `json:"spec,omitempty" jsonschema:"widget.save, wallet.save, widget.preview: the definition (molo_help widgets)"`
	Data   map[string]any `json:"data,omitempty" jsonschema:"widget.preview: sample data for the spec's {\"$\": \"data.<key>\"} references; empty uses the saved data"`
	Patch  map[string]any `json:"patch,omitempty" jsonschema:"wallet.update: a JSON merge patch for the card's data (null removes a key)"`
	Format string         `json:"format,omitempty" jsonschema:"widget.preview: png (default) or html"`
	Width  int            `json:"width,omitempty" jsonschema:"widget.preview png: 360 (default) or 720"`
	SVG    string         `json:"svg,omitempty" jsonschema:"icon.save: the icon, 24×24 viewBox, ≤4 KB; sanitized against an allowlist"`
}

func uiURI(kind, id string) string { return "ui://molo/" + kind + "/" + id }

func (s *Server) widgetAction(ctx context.Context, c caller, action string, in StudioInput) (*sdk.CallToolResult, error) {
	if !s.widgetsOn() {
		return nil, errors.New("widgets are not available on this server")
	}
	w := s.opts.Widgets
	id := strings.TrimSpace(in.ID)
	switch action {
	case "widget.list":
		list, err := w.List(ctx, "")
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(list))
		for _, it := range list {
			if !canSee(c.token, it.Kind) {
				continue
			}
			m := map[string]any{"kind": it.Kind, "id": it.ID, "title": it.Title}
			if it.UpdatedAt != nil {
				m["dataUpdatedAt"] = it.UpdatedAt
			}
			out = append(out, m)
		}
		return s.jsonResult(false, map[string]any{"items": out}), nil
	case "widget.save", "wallet.save":
		kind := widgets.DocWidget
		if action == "wallet.save" {
			kind = widgets.DocWallet
		}
		spec, err := json.Marshal(in.Spec)
		if err != nil || in.Spec == nil {
			return nil, fmt.Errorf("%s takes id and spec (molo_help widgets)", action)
		}
		res, err := w.Save(kind, id, spec, c.token.Name, in.Note)
		if ve, ok := errors.AsType[*widgets.ValidationError](err); ok {
			return s.jsonResult(true, map[string]any{"saved": false, "problems": ve.Problems}, "Not saved: fix the problems and save again. molo_help widgets has the schema."), nil
		}
		if err != nil {
			return nil, err
		}
		hint := "preview it with widget.preview {id, format: png}; a script fills its data with widget.set(id, data)"
		if kind == widgets.DocWallet {
			hint = "preview it with widget.preview {id, kind: wallet}; a script fills its data with wallet.update(id, patch)"
		}
		if r, ok := in.Spec["refresh"].(map[string]any); ok && s.opts.Scheduler != nil {
			hint += fmt.Sprintf("; refresh.every runs nothing by itself: schedule.add {slug: %q, every: %q} runs it once the owner approves", fmt.Sprint(r["run"]), fmt.Sprint(r["every"]))
		}
		return s.jsonResult(false, map[string]any{"saved": true, "kind": res.Kind, "id": res.ID, "rev": res.Rev, "changed": res.Changed, "hint": hint}), nil
	case "wallet.update":
		patch, err := json.Marshal(in.Patch)
		if err != nil || in.Patch == nil {
			return nil, errors.New("wallet.update takes id and patch")
		}
		data, err := w.PatchData(ctx, widgets.DocWallet, id, patch, c.name)
		if err != nil {
			return nil, err
		}
		return s.jsonResult(false, map[string]any{"updated": true, "id": id, "data": data}), nil
	case "icon.save":
		res, err := w.SaveIcon(cmp.Or(strings.TrimSpace(in.Name), id), []byte(in.SVG), c.token.Name, in.Note)
		if err != nil {
			return nil, err
		}
		return s.jsonResult(false, map[string]any{"saved": true, "icon": "svg:" + res.ID, "rev": res.Rev, "changed": res.Changed}), nil
	case "widget.preview":
		return s.preview(ctx, c, in)
	case "widget.show", "wallet.show":
		kind := widgets.DocWidget
		if action == "wallet.show" {
			kind = widgets.DocWallet
		}
		it, err := w.Get(ctx, kind, id)
		if err != nil {
			return nil, err
		}
		img, err := w.RenderSpec(ctx, kind, id, it.Spec, s.maskData(it.Data), "png", 0)
		if err != nil {
			return nil, err
		}
		summary, _ := json.Marshal(map[string]any{"kind": kind, "id": id, "title": it.Title, "data": it.Data, "dataUpdatedAt": it.UpdatedAt, "resourceUri": uiURI(kind, id)})
		return &sdk.CallToolResult{
			Content: []sdk.Content{&sdk.TextContent{Text: s.capOutput(string(summary))}, &sdk.ImageContent{Data: img, MIMEType: "image/png"}},
			Meta:    sdk.Meta{"ui": map[string]any{"resourceUri": uiURI(kind, id)}},
		}, nil
	}
	return nil, fmt.Errorf("unknown molo_studio action %q", action)
}

func (s *Server) preview(ctx context.Context, c caller, in StudioInput) (*sdk.CallToolResult, error) {
	w := s.opts.Widgets
	format := cmp.Or(strings.ToLower(strings.TrimSpace(in.Format)), "png")
	if format != "png" && format != "html" {
		return nil, errors.New("widget.preview format is png or html")
	}
	kind := strings.TrimSpace(in.Kind)
	id := strings.TrimSpace(in.ID)
	var spec []byte
	data := widgets.Data(in.Data)
	if in.Spec != nil {
		var err error
		if spec, err = json.Marshal(in.Spec); err != nil {
			return nil, err
		}
		if kind == "" {
			kind, _ = widgets.Kind(spec)
		}
		id = cmp.Or(id, "preview")
	} else {
		if id == "" {
			return nil, errors.New("widget.preview takes id (a saved widget or card) or spec")
		}
		kind = cmp.Or(kind, widgets.DocWidget)
		it, err := w.Get(ctx, kind, id)
		if errors.Is(err, widgets.ErrNotFound) && in.Kind == "" {
			kind = widgets.DocWallet
			it, err = w.Get(ctx, kind, id)
		}
		if err != nil {
			return nil, err
		}
		spec = it.Spec
		if data == nil {
			data = s.maskData(it.Data)
		}
	}
	if !canSee(c.token, kind) {
		return nil, fmt.Errorf("previewing a %s needs the %s capability, which this token lacks", kind, capFor(kind))
	}
	out, err := w.RenderSpec(ctx, kind, id, spec, data, format, in.Width)
	if ve, ok := errors.AsType[*widgets.ValidationError](err); ok {
		return s.jsonResult(true, map[string]any{"problems": ve.Problems}), nil
	}
	if err != nil {
		return nil, err
	}
	if format == "png" {
		return &sdk.CallToolResult{Content: []sdk.Content{
			&sdk.TextContent{Text: fmt.Sprintf("%s %s rendered as PNG; the owner's panel draws the same blocks", kind, id)},
			&sdk.ImageContent{Data: out, MIMEType: "image/png"},
		}}, nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: fmt.Sprintf("%s %s rendered as HTML (an MCP Apps resource, %s)", kind, id, AppMIME)},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: uiURI(kind, id) + "?preview", MIMEType: AppMIME, Text: string(out)}},
	}}, nil
}

func (s *Server) addWidgetResources(srv *sdk.Server, c caller) {
	if !s.widgetsOn() || (!c.token.Can(tokens.CapStudioRead) && !c.token.Can(tokens.CapWallet)) {
		return
	}
	srv.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: widgetTemplate, Name: "molo-widget", Title: "Molo widget or wallet card",
		Description: "A saved widget (ui://molo/widget/<id>) or wallet card (ui://molo/wallet/<id>) drawn with its data, as an MCP App.",
		MIMEType:    AppMIME,
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		u, err := url.Parse(req.Params.URI)
		if err != nil || u.Scheme != "ui" || u.Host != "molo" {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		kind, id, ok := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		if !ok {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		if !canSee(c.token, kind) {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		it, err := s.opts.Widgets.Get(ctx, kind, id)
		var html []byte
		if err == nil {
			html, err = s.opts.Widgets.RenderSpec(ctx, kind, id, it.Spec, s.maskData(it.Data), "html", 0)
		}
		if errors.Is(err, widgets.ErrNotFound) || errors.Is(err, widgets.ErrInvalid) {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		if err != nil {
			return nil, err
		}
		text := string(html)
		if s.opts.Mask != nil {
			text = s.opts.Mask(text)
		}
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: req.Params.URI, MIMEType: AppMIME, Text: text}}}, nil
	})
}

func (s *Server) maskData(d widgets.Data) widgets.Data {
	if s.opts.Mask == nil {
		return d
	}
	b, err := json.Marshal(d)
	if err != nil {
		return widgets.Data{}
	}
	var out widgets.Data
	if json.Unmarshal([]byte(s.opts.Mask(string(b))), &out) != nil {
		return widgets.Data{}
	}
	return out
}

func capFor(kind string) tokens.Capability {
	if kind == widgets.DocWallet {
		return tokens.CapWallet
	}
	return tokens.CapStudioRead
}

func canSee(tok tokens.Token, kind string) bool { return tok.Can(capFor(kind)) }
