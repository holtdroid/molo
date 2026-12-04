package widgets

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files")

const boxSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M3 7l9-4 9 4v10l-9 4-9-4z"/><path d="M3 7l9 4 9-4M12 11v10" stroke="var(--accent)"/></svg>`

type fakeAssets struct{}

func (fakeAssets) AppIcon(_ context.Context, pkg string) ([]byte, error) {
	if pkg != "com.example.greenleaf" {
		return nil, errors.New("not installed")
	}
	img := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for y := range 48 {
		for x := range 48 {
			c := color.NRGBA{0x0E, 0x7A, 0x45, 0xff}
			if (x-24)*(x-24)+(y-24)*(y-24) < 12*12 {
				c = color.NRGBA{0xE4, 0xF5, 0xEC, 0xff}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (fakeAssets) SVGIcon(_ context.Context, name string) ([]byte, error) {
	if name == "box" {
		return []byte(boxSVG), nil
	}
	return nil, errors.New("no such icon")
}

func fixture(t *testing.T, name string) ([]byte, Options) {
	t.Helper()
	doc, err := os.ReadFile(filepath.Join("testdata", "fixtures", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{AppIcons: fakeAssets{}, SVGIcons: fakeAssets{}}
	if raw, err := os.ReadFile(filepath.Join("testdata", "fixtures", name+".data.json")); err == nil {
		if opts.Data, err = ParseData(raw); err != nil {
			t.Fatal(err)
		}
	}
	return doc, opts
}

func render(t *testing.T, name string, width int) (html, pngBytes []byte) {
	t.Helper()
	doc, opts := fixture(t, name)
	opts.Width = width
	ctx := context.Background()
	kind, err := Kind(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateSchema(doc); err != nil {
		t.Fatalf("%s: schema: %v", name, err)
	}
	if kind == KindWallet {
		c, err := ParseWallet(doc)
		if err != nil {
			t.Fatal(err)
		}
		if html, err = RenderWalletHTML(ctx, c, opts); err != nil {
			t.Fatal(err)
		}
		if pngBytes, err = RenderWalletPNG(ctx, c, opts); err != nil {
			t.Fatal(err)
		}
		return html, pngBytes
	}
	w, err := ParseWidget(doc)
	if err != nil {
		t.Fatal(err)
	}
	if html, err = RenderWidgetHTML(ctx, w, opts); err != nil {
		t.Fatal(err)
	}
	if pngBytes, err = RenderWidgetPNG(ctx, w, opts); err != nil {
		t.Fatal(err)
	}
	return html, pngBytes
}

func TestGolden(t *testing.T) {
	cases := []struct {
		name  string
		width int
	}{
		{"greenleaf", 360},
		{"greenleaf", 720},
		{"parcelo", 360},
		{"showcase", 360},
		{"wallet-greenleaf", 360},
		{"wallet-greenleaf", 720},
		{"wallet-parcelo", 360},
	}
	for _, tc := range cases {
		suffix := ""
		if tc.width == 720 {
			suffix = "@2x"
		}
		t.Run(tc.name+suffix, func(t *testing.T) {
			html, got := render(t, tc.name, tc.width)
			htmlPath := filepath.Join("testdata", "golden", tc.name+".html")
			pngPath := filepath.Join("testdata", "golden", tc.name+suffix+".png")
			if *update {
				if err := os.MkdirAll(filepath.Dir(htmlPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(htmlPath, html, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(pngPath, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			wantHTML, err := os.ReadFile(htmlPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(html, wantHTML) {
				t.Errorf("%s differs; run go test ./internal/widgets -update", htmlPath)
			}
			want, err := os.ReadFile(pngPath)
			if err != nil {
				t.Fatal(err)
			}
			comparePNG(t, pngPath, got, want)
		})
	}
}

func comparePNG(t *testing.T, path string, got, want []byte) {
	t.Helper()
	a, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	b, err := png.Decode(bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	if a.Bounds() != b.Bounds() {
		t.Fatalf("%s: size %v, golden %v; run go test ./internal/widgets -update", path, a.Bounds(), b.Bounds())
	}
	diff := 0
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			r1, g1, b1, a1 := a.At(x, y).RGBA()
			r2, g2, b2, a2 := b.At(x, y).RGBA()
			if far(r1, r2) || far(g1, g2) || far(b1, b2) || far(a1, a2) {
				diff++
			}
		}
	}
	if limit := r.Dx() * r.Dy() / 500; diff > limit {
		t.Errorf("%s: %d pixels differ (limit %d); run go test ./internal/widgets -update", path, diff, limit)
	}
}

func far(a, b uint32) bool {
	d := int(a) - int(b)
	return d > 0x0800 || d < -0x0800
}

func TestHTMLEscapesUntrustedText(t *testing.T) {
	w := &Widget{
		ID: "x", Title: `<script>alert(1)</script>`, Size: SizeM, Description: `" onmouseover="x`,
		Blocks: []Block{
			{Text: &Text{MD: Ref("data.md")}},
			{Stat: &Stat{Label: "a</style><script>", Value: Ref("data.v")}},
			{List: &List{Items: Items{Ref: "data.items"}}},
		},
	}
	data := Data{
		"md":    "<img src=x onerror=alert(1)> [link](javascript:alert(1)) **<b>**",
		"v":     "</div><iframe>",
		"items": []any{map[string]any{"title": "<svg onload=alert(1)>", "icon": map[string]any{"app": "javascript:alert(1)"}}},
	}
	html, err := RenderWidgetHTML(context.Background(), w, Options{Data: data})
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, bad := range []string{"<script", "<img", "<iframe", "<svg onload", "</style><script", `" onmouseover`, "<b>"} {
		if strings.Contains(s, bad) {
			t.Errorf("output contains %q", bad)
		}
	}
	if !strings.Contains(s, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("title was not escaped")
	}
	if _, err := RenderWidgetPNG(context.Background(), w, Options{Data: data}); err != nil {
		t.Fatal(err)
	}
}

func TestPNGWidth(t *testing.T) {
	w := &Widget{ID: "x", Title: "T", Size: SizeS, Blocks: []Block{{Divider: &Divider{}}}}
	if _, err := RenderWidgetPNG(context.Background(), w, Options{Width: 500}); err == nil {
		t.Fatal("expected an error for width 500")
	}
	b, err := RenderWidgetPNG(context.Background(), w, Options{Width: 720})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 720 {
		t.Fatalf("width %d", img.Bounds().Dx())
	}
}

func TestOversizedAppIconIsDropped(t *testing.T) {
	r := &resolver{ctx: context.Background(), opts: Options{AppIcons: bigIcon{}}}
	if v := r.icon(&Icon{App: "com.example.big"}); v != nil {
		t.Fatal("expected the oversized icon to be dropped")
	}
}

type bigIcon struct{}

func (bigIcon) AppIcon(context.Context, string) ([]byte, error) {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 2000, 10)))
	return b.Bytes(), nil
}

func TestLimitsRenderConcurrently(t *testing.T) {
	text := strings.Repeat("Сорок два word ", MaxText/16)
	items := make([]ListItem, MaxListItems)
	for i := range items {
		items[i] = ListItem{Title: strings.Repeat("x", MaxLabel), Subtitle: "s", Trailing: strings.Repeat("9", MaxShort)}
	}
	blocks := []Block{{Text: &Text{MD: Lit(text)}}}
	for len(blocks) < MaxBlocks {
		blocks = append(blocks, Block{List: &List{Items: Items{Lit: items}}})
	}
	w := &Widget{ID: "big", Title: strings.Repeat("T", MaxTitle), Size: SizeL, Blocks: blocks}
	if err := w.Validate(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			b, err := RenderWidgetPNG(context.Background(), w, Options{})
			if err == nil {
				var img image.Image
				if img, err = png.Decode(bytes.NewReader(b)); err == nil && img.Bounds().Dy() != MaxPNGHeight {
					err = errors.New("height was not capped")
				}
			}
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestLongUnbrokenTextRendersQuickly(t *testing.T) {
	cell := `{"text":{"md":{"$":"data.x"}}}`
	row := `{"row":{"blocks":[` + cell + `,` + cell + `,` + cell + `,` + cell + `]}}`
	blocks := make([]string, 6)
	for i := range blocks {
		blocks[i] = row
	}
	w, err := ParseWidget([]byte(`{"id":"a","title":"t","size":"m","blocks":[` + strings.Join(blocks, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseWallet([]byte(`{"kind":"wallet","program":"p","fields":{"a":{"$":"data.x"},"b":{"$":"data.x"},"c":{"$":"data.x"},"d":{"$":"data.x"},"e":{"$":"data.x"},"f":{"$":"data.x"},"balance":{"$":"data.x"},"tier":{"$":"data.x"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Data: Data{"x": strings.Repeat("Ж", MaxResolvedString)}}
	start := time.Now()
	if _, err := RenderWidgetPNG(context.Background(), w, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderWalletPNG(context.Background(), c, opts); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("rendering took %s", d)
	}
}

func TestExtremeNumbersStayFinite(t *testing.T) {
	w, err := ParseWidget([]byte(`{"id":"a","title":"t","size":"m","blocks":[{"chart":{"kind":"line","series":[{"points":[1.7e308,-1.7e308,0]}]}},{"chart":{"kind":"bar","series":[{"points":{"$":"data.p"}}]}},{"progress":{"label":"p","value":{"$":"data.nan"},"max":1}},{"tier":{"name":"t","progress":{"$":"data.nan"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Data: Data{"p": []any{1.7e308, -1.7e308}, "nan": "NaN"}}
	html, err := RenderWidgetHTML(context.Background(), w, opts)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(html); strings.Contains(s, "NaN") || strings.Contains(s, "Inf") {
		t.Fatalf("non-finite number in the output:\n%s", s)
	}
	if _, err := RenderWidgetPNG(context.Background(), w, opts); err != nil {
		t.Fatal(err)
	}
}

type countingIcons struct{ calls *int }

func (c countingIcons) AppIcon(ctx context.Context, pkg string) ([]byte, error) {
	*c.calls++
	return fakeAssets{}.AppIcon(ctx, pkg)
}

func TestRepeatedIconsLoadOnce(t *testing.T) {
	items := make([]ListItem, MaxListItems)
	for i := range items {
		items[i] = ListItem{Title: "x", Icon: &Icon{App: "com.example.greenleaf"}}
	}
	w := &Widget{ID: "a", Title: "t", Size: SizeM, Icon: &Icon{App: "com.example.greenleaf"}, Blocks: []Block{{List: &List{Items: Items{Lit: items}}}, {List: &List{Items: Items{Lit: items}}}}}
	calls := 0
	if _, err := RenderWidgetHTML(context.Background(), w, Options{AppIcons: countingIcons{&calls}}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("app icon loaded %d times", calls)
	}
}
