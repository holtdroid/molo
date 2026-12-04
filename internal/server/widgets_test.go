package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/vars"
	"github.com/holtdroid/molo/internal/widgets"
)

const walletCard = `{"kind":"wallet","program":"Greenleaf Market","icon":{"icon":"svg:leaf"},
"fields":{"balance":{"$":"data.points"},"number":{"$":"data.card"}},
"code":{"format":"qr","text":{"$":"data.card"}},
"actions":[{"label":"Activate promos","run":"gl-promos","params":{"all":true}},{"label":"Add receipt","run":"gl-promos","input":{"kind":"number"}},{"label":"Photo","run":"gl-promos","input":{"kind":"photo"}}],
"refresh":{"run":"gl-sync","every":"6h"}}`

func TestWidgetsAPI(t *testing.T) {
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/widgets", nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodGet, "/api/v1/prompts", nil), http.StatusUnauthorized)
	anon.expect(anon.do(http.MethodGet, "/api/v1/icons/app/com.example.greenleaf", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)
	b.expect(b.do(http.MethodPut, "/api/v1/variables/CARD", map[string]any{"kind": "secret", "value": secretValue}), http.StatusOK)

	ctx := context.Background()
	w := h.app.opts.Widgets
	if _, err := w.SaveIcon("leaf", []byte(`<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8" fill="var(--accent)"/></svg>`), "Claude", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Save(widgets.DocWallet, "greenleaf", []byte(walletCard), "Claude", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Save(widgets.DocWidget, "points", []byte(`{"title":"Points","size":"s","blocks":[{"row":{"blocks":[{"stat":{"label":"Balance","value":12}},{"button":{"label":"Sync","run":"gl-sync"}}]}}]}`), "Claude", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.PatchData(ctx, widgets.DocWallet, "greenleaf", json.RawMessage(`{"points":1200,"card":"GL-`+secretValue+`"}`), "gl-sync"); err != nil {
		t.Fatal(err)
	}

	rec := b.do(http.MethodGet, "/api/v1/widgets", nil)
	b.expect(rec, http.StatusOK)
	list := decode[[]WidgetView](t, rec)
	if len(list) != 2 || list[0].ID != "points" || list[1].Kind != widgets.DocWallet {
		t.Fatalf("list = %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), secretValue) {
		t.Fatalf("list leaks the secret: %s", rec.Body)
	}
	card := list[1]
	if card.Data["card"] != "GL-"+vars.Masked || !strings.HasPrefix(card.Codes["code"].SVG, "<svg") || !strings.Contains(card.Icons["svg:leaf"], "var(--accent)") {
		t.Fatalf("card = %+v", card)
	}
	raw := widgets.Codes(widgets.DocWallet, "greenleaf", []byte(walletCard), widgets.Data{"card": "GL-" + secretValue})
	if card.Codes["code"].SVG != raw["code"].SVG {
		t.Fatal("the owner's card code is not drawn from the unmasked number")
	}
	rec = b.do(http.MethodGet, "/api/v1/widgets?kind=wallet", nil)
	b.expect(rec, http.StatusOK)
	if got := decode[[]WidgetView](t, rec); len(got) != 1 {
		t.Fatalf("wallets = %s", rec.Body)
	}
	b.expect(b.do(http.MethodGet, "/api/v1/widgets/wallet/missing", nil), http.StatusNotFound)
	b.expect(b.do(http.MethodGet, "/api/v1/widgets/tile/points", nil), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodGet, "/api/v1/widgets/widget/points", nil), http.StatusOK)

	run := func(kind, id string, body map[string]any) *bytes.Buffer {
		rec := b.do(http.MethodPost, "/api/v1/widgets/"+kind+"/"+id+"/run", body)
		return rec.Body
	}
	for _, tt := range []struct {
		kind   string
		body   map[string]any
		status int
		text   string
	}{
		{"wallet", map[string]any{"action": 7}, http.StatusUnprocessableEntity, "action is 0 to 2"},
		{"wallet", map[string]any{"action": 1}, http.StatusUnprocessableEntity, "needs input"},
		{"wallet", map[string]any{"action": 1, "input": "twelve"}, http.StatusUnprocessableEntity, "number"},
		{"wallet", map[string]any{"action": 2, "input": "x"}, http.StatusUnprocessableEntity, "photo"},
		{"wallet", map[string]any{"action": 0}, http.StatusNotFound, "not saved"},
		{"wallet", map[string]any{"action": -1}, http.StatusNotFound, "gl-sync"},
		{"widget", map[string]any{"action": -1}, http.StatusUnprocessableEntity, "no refresh"},
	} {
		id := "greenleaf"
		if tt.kind == "widget" {
			id = "points"
		}
		rec := b.do(http.MethodPost, "/api/v1/widgets/"+tt.kind+"/"+id+"/run", tt.body)
		if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.text) {
			t.Fatalf("run %v: %d %s", tt.body, rec.Code, rec.Body)
		}
	}
	if res, err := h.app.opts.Widgets.Save(widgets.DocWidget, "points", []byte(`{"title":"Points","size":"s","blocks":[{"button":{"label":"Sync","run":"gl-sync"}}]}`), "x", ""); err != nil || !res.Changed {
		t.Fatalf("resave: %+v %v", res, err)
	}
	st := h.app.Studio
	if res, err := st.Save(studio.SaveInput{Slug: "gl-sync", Files: map[string]string{"main.ts": "export const meta = { name: \"Greenleaf sync\" }\n// Reads the card\nexport async function run() {}\n"}, Note: "sync"}); err != nil || !res.Saved {
		t.Fatalf("script: %+v %v", res, err)
	}
	if body := run("widget", "points", map[string]any{"action": 0}); !strings.Contains(body.String(), "pass device") {
		t.Fatalf("no device: %s", body)
	}
	rec = b.do(http.MethodPost, "/api/v1/devices", map[string]any{"name": "Pixel"})
	b.expect(rec, http.StatusCreated)
	rec = b.do(http.MethodPost, "/api/v1/widgets/widget/points/run", map[string]any{"action": 0})
	b.expect(rec, http.StatusCreated)
	if r := decode[runs.Run](t, rec); r.Slug != "gl-sync" || r.StartedBy != "owner" || !strings.HasPrefix(r.ID, "r_") {
		t.Fatalf("run = %s", rec.Body)
	}

	rec = b.do(http.MethodGet, "/api/v1/prompts", nil)
	b.expect(rec, http.StatusOK)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("prompts = %s", rec.Body)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/prompts/q_missing", map[string]any{"cancel": true}), http.StatusNotFound)
	if rec := b.do(http.MethodPost, "/api/v1/prompts/q_missing", map[string]any{"image": make([]byte, 3<<20)}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not a PNG or JPEG") {
		t.Fatalf("a 3 MiB picture: %d %.200s", rec.Code, rec.Body)
	}
	b.expect(b.do(http.MethodGet, "/api/v1/icons/app/com.example.greenleaf", nil), http.StatusNotFound)
	b.expect(b.do(http.MethodGet, "/api/v1/icons/app/not-a-package", nil), http.StatusNotFound)

	b.expect(b.do(http.MethodDelete, "/api/v1/widgets/wallet/greenleaf", nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/widgets/wallet/greenleaf", nil), http.StatusNotFound)
}

func TestDecodeCode(t *testing.T) {
	m, err := widgets.Encode(widgets.FormatQR, "GL-0042", "M", 0)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewGray(image.Rect(0, 0, (m.W+8)*8, (m.H+8)*8))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := range m.H {
		for x := range m.W {
			if m.At(x, y) {
				for dy := range 8 {
					for dx := range 8 {
						img.SetGray((x+4)*8+dx, (y+4)*8+dy, color.Gray{})
					}
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if text, err := decodeCode(context.Background(), buf.Bytes()); err != nil || text != "GL-0042" {
		t.Fatalf("decode = %q, %v", text, err)
	}
}
