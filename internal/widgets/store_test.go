package widgets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/studio"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	st, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(st, d, nil)
}

const pointsSpec = `{"title":"Greenleaf points","icon":{"icon":"svg:box"},"size":"m","blocks":[
 {"stat":{"label":"Balance","value":{"$":"data.balance"},"unit":"pts"}},
 {"row":{"blocks":[{"code":{"format":"qr","text":{"$":"data.card"}}},{"button":{"label":"Sync","run":"gl-sync"}}]}},
 {"list":{"items":{"$":"data.items"}}}],
 "refresh":{"run":"gl-sync","every":"6h"}}`

const cardSpec = `{"kind":"wallet","program":"Greenleaf Market","icon":{"app":"com.example.greenleaf"},
 "fields":{"balance":{"$":"data.points"},"number":{"$":"data.card"}},
 "code":{"format":"ean13","text":{"$":"data.card"}},
 "actions":[{"label":"Activate promos","run":"gl-promos"},{"label":"Scan","run":"gl-scan","input":{"kind":"code"}}]}`

func TestStore(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	s.AppIcons = fakeAssets{}

	if _, err := s.Save(DocWidget, "points", []byte(`{"title":"","size":"m","blocks":[]}`), "Claude", ""); err == nil {
		t.Fatal("saved an invalid widget")
	} else if ve, ok := errors.AsType[*ValidationError](err); !ok || len(ve.Problems) < 2 {
		t.Fatalf("validation = %v", err)
	}
	for _, tt := range []struct{ kind, id, spec string }{
		{DocWidget, "Bad id", pointsSpec},
		{DocWidget, "other", strings.Replace(pointsSpec, `{"title"`, `{"id":"points","title"`, 1)},
		{DocWallet, "points", pointsSpec},
		{DocWidget, "points", cardSpec},
		{"tile", "points", pointsSpec},
	} {
		if _, err := s.Save(tt.kind, tt.id, []byte(tt.spec), "Claude", ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("save %s %s: %v", tt.kind, tt.id, err)
		}
	}
	if _, err := s.SaveIcon("box", []byte(`<svg viewBox="0 0 24 24" onload="x()"><path d="M0 0"/></svg>`), "Claude", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unsafe icon: %v", err)
	}
	if _, err := s.SaveIcon("box", []byte(boxSVG), "Claude", "box icon"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.Save(DocWidget, "points", []byte(pointsSpec), "Claude", "points widget")
	if err != nil || !saved.Changed || saved.Rev == "" {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	if again, err := s.Save(DocWidget, "points", []byte(pointsSpec), "Claude", ""); err != nil || again.Changed {
		t.Fatalf("resave = %+v, %v", again, err)
	}
	if _, err := s.Save(DocWallet, "greenleaf", []byte(cardSpec), "Claude", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetData(ctx, DocWidget, "missing", json.RawMessage(`{}`), "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("data for a missing widget: %v", err)
	}
	if _, err := s.SetData(ctx, DocWidget, "points", json.RawMessage(`[1]`), "x"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("array data: %v", err)
	}
	big := `{"x":"` + strings.Repeat("a", MaxDataBytes) + `"}`
	if _, err := s.SetData(ctx, DocWidget, "points", json.RawMessage(big), "x"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("big data: %v", err)
	}
	if _, err := s.SetData(ctx, DocWidget, "points", json.RawMessage(`{"balance":1200,"card":"GL-1","items":[{"title":"Dairy x2"}]}`), "gl-sync · owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PatchData(ctx, DocWallet, "greenleaf", json.RawMessage(`{"points":10,"card":"4006381333931","extra":{"a":1,"b":2}}`), "x"); err != nil {
		t.Fatal(err)
	}
	d, err := s.PatchData(ctx, DocWallet, "greenleaf", json.RawMessage(`{"points":20,"extra":{"a":null}}`), "y")
	if err != nil || d["points"] != 20.0 || d["card"] != "4006381333931" || len(d["extra"].(map[string]any)) != 1 {
		t.Fatalf("patched = %+v, %v", d, err)
	}

	list, err := s.List(ctx, "")
	if err != nil || len(list) != 2 || list[0].ID != "points" || list[1].Kind != DocWallet || list[1].Title != "Greenleaf Market" || list[1].UpdatedBy != "y" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if wallets, _ := s.List(ctx, DocWallet); len(wallets) != 1 {
		t.Fatalf("wallets = %+v", wallets)
	}
	it, err := s.Get(ctx, DocWidget, "points")
	if err != nil || it.Data["balance"] != 1200.0 || !bytes.Contains(it.Spec, []byte(`"id": "points"`)) {
		t.Fatalf("get = %+v, %v", it, err)
	}

	html, err := s.Render(ctx, DocWidget, "points", "html", 0)
	if err != nil || !bytes.Contains(html, []byte("1200")) || !bytes.Contains(html, []byte("<svg")) {
		t.Fatalf("html: %v", err)
	}
	if png, err := s.Render(ctx, DocWallet, "greenleaf", "png", 720); err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("png: %v", err)
	}

	codes := Codes(DocWidget, "points", it.Spec, it.Data)
	if c := codes["blocks.1.0"]; !strings.HasPrefix(c.SVG, "<svg") {
		t.Fatalf("codes = %+v", codes)
	}
	card, _ := s.Get(ctx, DocWallet, "greenleaf")
	if c := Codes(DocWallet, "greenleaf", card.Spec, card.Data)["code"]; c.SVG == "" {
		t.Fatalf("card code = %+v", c)
	}
	if c := Codes(DocWallet, "greenleaf", card.Spec, Data{"card": "123"})["code"]; c.SVG != "" || c.Error == "" {
		t.Fatalf("bad ean13 = %+v", c)
	}
	svgs, apps := IconRefs(it.Spec, Data{"items": []any{map[string]any{"title": "x", "icon": map[string]any{"app": "com.example.parcelo"}}}})
	if strings.Join(svgs, ",") != "box" || strings.Join(apps, ",") != "com.example.parcelo" {
		t.Fatalf("refs = %v %v", svgs, apps)
	}
	if svg, err := s.IconSVG(ctx, "box"); err != nil || !strings.Contains(svg, "var(--accent)") {
		t.Fatalf("icon = %q, %v", svg, err)
	}

	if err := s.Delete(ctx, DocWidget, "points", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, DocWidget, "points"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	if err := s.Delete(ctx, DocWidget, "points", "owner"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := s.Save(DocWidget, "points", []byte(pointsSpec), "Claude", ""); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.Get(ctx, DocWidget, "points"); len(it.Data) != 0 {
		t.Fatalf("data survived the delete: %+v", it.Data)
	}
}

func TestRenderSpecPreview(t *testing.T) {
	s := newStore(t)
	out, err := s.RenderSpec(context.Background(), "", "", []byte(cardSpec), Data{"points": "1 200", "card": "4006381333931"}, "html", 0)
	if err != nil || !bytes.Contains(out, []byte("1 200")) {
		t.Fatalf("preview: %v", err)
	}
	if _, err := s.RenderSpec(context.Background(), "", "x", []byte(`{"title":"x"}`), nil, "png", 0); err == nil {
		t.Fatal("rendered an invalid spec")
	}
}

func TestConcurrentPatchesKeepEveryKey(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.Save(DocWallet, "greenleaf", []byte(cardSpec), "Claude", ""); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := s.PatchData(ctx, DocWallet, "greenleaf", json.RawMessage(fmt.Sprintf(`{"k%d":%d}`, i, i)), "test"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	it, err := s.Get(ctx, DocWallet, "greenleaf")
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Data) != 20 {
		t.Fatalf("data has %d keys, want 20: %v", len(it.Data), it.Data)
	}
}
