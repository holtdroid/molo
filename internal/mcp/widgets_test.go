package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/vars"
	"github.com/holtdroid/molo/internal/widgets"
)

func newWidgetEnv(t *testing.T) (*env, *widgets.Store) {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	e := &env{t: t, tokens: tokens.New(d, nil, nil), hub: activity.New(0, nil), agent: &recorder{}}
	e.vars, err = vars.New(ctx, d, []byte(strings.Repeat("k", 32)), nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	st, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	board := widgets.NewStore(st, d, nil)
	srv := mcp.New(mcp.Options{Tokens: e.tokens, Activity: e.hub, Mask: e.vars.Mask, Vars: e.vars})
	srv.AttachWidgets(board)
	srv.AttachScheduler(scheduler.New(scheduler.Options{DB: d, Studio: st, Logger: slog.New(slog.DiscardHandler)}), notify.New(notify.Options{DB: d, Mask: e.vars.Mask}))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	e.url = ts.URL
	return e, board
}

const cardJSON = `{"kind":"wallet","program":"Greenleaf Market","fields":{"balance":{"$":"data.points"},"number":{"$":"data.card"}},
"code":{"format":"qr","text":{"$":"data.card"}},"actions":[{"label":"Activate promos","run":"gl-promos"}]}`

func TestWidgets(t *testing.T) {
	e, _ := newWidgetEnv(t)
	cs := e.connect(e.token(tokens.PresetAssistant))
	ctx := context.Background()

	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "widgets"}); isErr || !strings.Contains(text, "wallet.update") {
		t.Fatalf("help: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "widgets-schema"}); isErr || !strings.Contains(text, `"$defs"`) {
		t.Fatalf("schema: %.200s", text)
	}
	if text, _, _ := call(t, cs, "molo_help", nil); !strings.Contains(text, "widget.save") {
		t.Fatalf("catalog: %s", text)
	}

	text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "widget.save", "id": "points", "spec": map[string]any{"title": "Points", "size": "xl", "blocks": []any{}}})
	if !isErr || !strings.Contains(text, `"saved":false`) || !strings.Contains(text, "size") {
		t.Fatalf("invalid save: %s", text)
	}
	spec := map[string]any{"title": "Points", "size": "m", "blocks": []any{
		map[string]any{"stat": map[string]any{"label": "Balance", "value": map[string]any{"$": "data.balance"}}},
		map[string]any{"text": map[string]any{"md": map[string]any{"$": "data.note"}}},
	}}
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "widget.save", "id": "points", "spec": spec, "note": "points widget"}); isErr || !strings.Contains(text, `"saved":true`) {
		t.Fatalf("save: %s", text)
	}
	spec["refresh"] = map[string]any{"run": "points-sync", "every": "1d"}
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "widget.save", "id": "points", "spec": spec}); isErr || !strings.Contains(text, `schedule.add {slug: \"points-sync\", every: \"1d\"}`) {
		t.Fatalf("refresh hint: %s", text)
	}
	delete(spec, "refresh")
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "icon.save", "name": "box", "svg": `<svg viewBox="0 0 24 24"><path d="M3 7l9-4" stroke="currentColor"/></svg>`}); isErr || !strings.Contains(text, "svg:box") {
		t.Fatalf("icon: %s", text)
	}

	_, isErr, content := call(t, cs, "molo_studio", map[string]any{"action": "widget.preview", "id": "points"})
	if isErr || len(content) != 2 {
		t.Fatalf("png preview: %+v", content)
	}
	if img, ok := content[1].(*sdk.ImageContent); !ok || img.MIMEType != "image/png" || !bytes.HasPrefix(img.Data, []byte("\x89PNG")) {
		t.Fatalf("png = %+v", content[1])
	}
	_, isErr, content = call(t, cs, "molo_studio", map[string]any{"action": "widget.preview", "spec": spec, "data": map[string]any{"balance": "777", "note": "<b>x</b>"}, "format": "html"})
	if isErr || len(content) != 2 {
		t.Fatalf("html preview: %+v", content)
	}
	res, ok := content[1].(*sdk.EmbeddedResource)
	if !ok || res.Resource.MIMEType != mcp.AppMIME || !strings.Contains(res.Resource.Text, "777") || strings.Contains(res.Resource.Text, "<b>x</b>") {
		t.Fatalf("html = %+v", content[1])
	}

	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "wallet.save", "id": "greenleaf", "spec": map[string]any{"kind": "wallet"}}); !isErr || !strings.Contains(text, "program") {
		t.Fatalf("invalid card: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "wallet.save", "id": "greenleaf", "spec": mustJSON(t, cardJSON)}); isErr {
		t.Fatalf("card: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "wallet.update", "id": "greenleaf", "patch": map[string]any{"points": 1200, "card": "GL-0042"}}); isErr || !strings.Contains(text, "GL-0042") {
		t.Fatalf("update: %s", text)
	}
	if _, err := e.vars.Put(ctx, vars.Input{Name: "CARD", Kind: vars.KindSecret, Value: "GL-0042"}); err != nil {
		t.Fatal(err)
	}
	text, isErr, content = call(t, cs, "molo_studio", map[string]any{"action": "wallet.show", "id": "greenleaf"})
	if isErr || len(content) != 2 || strings.Contains(text, "GL-0042") || !strings.Contains(text, "ui://molo/wallet/greenleaf") {
		t.Fatalf("show: %s", text)
	}
	raw, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "molo_studio", Arguments: map[string]any{"action": "widget.show", "id": "points"}})
	if err != nil {
		t.Fatal(err)
	}
	if ui, _ := raw.Meta["ui"].(map[string]any); ui["resourceUri"] != "ui://molo/widget/points" {
		t.Fatalf("meta = %+v", raw.Meta)
	}
	if text, _, _ := call(t, cs, "molo_studio", map[string]any{"action": "widget.list"}); !strings.Contains(text, `"id":"greenleaf"`) || !strings.Contains(text, `"id":"points"`) {
		t.Fatalf("list: %s", text)
	}

	read, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "ui://molo/wallet/greenleaf"})
	if err != nil || len(read.Contents) != 1 || read.Contents[0].MIMEType != mcp.AppMIME || !strings.Contains(read.Contents[0].Text, "Greenleaf Market") ||
		strings.Contains(read.Contents[0].Text, "GL-0042") {
		t.Fatalf("resource: %+v, %v", read, err)
	}
	if _, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "ui://molo/wallet/missing"}); err == nil {
		t.Fatal("read a missing card")
	}

	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, _, _ := call(t, viewer, "molo_studio", map[string]any{"action": "widget.list"}); strings.Contains(text, "greenleaf") || !strings.Contains(text, "points") {
		t.Fatalf("viewer list: %s", text)
	}
	for _, args := range []map[string]any{
		{"action": "wallet.show", "id": "greenleaf"},
		{"action": "widget.save", "id": "points", "spec": spec},
		{"action": "widget.preview", "id": "greenleaf", "kind": "wallet"},
	} {
		if text, isErr, _ := call(t, viewer, "molo_studio", args); !isErr || !strings.Contains(text, "capability") {
			t.Fatalf("viewer %v: %s", args["action"], text)
		}
	}
	if _, err := viewer.ReadResource(ctx, &sdk.ReadResourceParams{URI: "ui://molo/wallet/greenleaf"}); err == nil {
		t.Fatal("viewer read a wallet card")
	}
	if read, err := viewer.ReadResource(ctx, &sdk.ReadResourceParams{URI: "ui://molo/widget/points"}); err != nil || len(read.Contents) != 1 {
		t.Fatalf("viewer widget resource: %v", err)
	}
}

func mustJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}
