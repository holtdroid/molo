package widgets

import (
	"context"
	"strings"
	"testing"
)

func FuzzSanitizeSVG(f *testing.F) {
	f.Add([]byte(boxSVG))
	f.Add([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="1" cy="1" r="1"/></svg>`))
	f.Add([]byte(`<svg viewBox="0 0 24 24"><script>alert(1)</script></svg>`))
	f.Fuzz(func(t *testing.T, src []byte) {
		s, err := SanitizeSVG(src)
		if err != nil {
			return
		}
		out := s.Bytes()
		again, err := SanitizeSVG(out)
		if err != nil {
			t.Fatalf("output rejected: %v\n%s", err, out)
		}
		if string(again.Bytes()) != string(out) {
			t.Fatalf("not idempotent:\n%s\n%s", out, again.Bytes())
		}
		low := strings.ToLower(string(out))
		for _, bad := range []string{"<script", "href", "url(", "javascript", " on", "style"} {
			if strings.Contains(low, bad) {
				t.Fatalf("output contains %q: %s", bad, out)
			}
		}
	})
}

func FuzzRender(f *testing.F) {
	for _, tc := range corpus {
		if tc.err == "" {
			f.Add([]byte(tc.doc), []byte(`{"d":"+1","note":{"text":"**x**"},"items":[{"title":"a"}],"p":[1,2],"card":"4006381333931","points":5}`))
		}
	}
	f.Fuzz(func(t *testing.T, doc, data []byte) {
		d, err := ParseData(data)
		if err != nil {
			d = nil
		}
		opts := Options{Data: d, AppIcons: fakeAssets{}, SVGIcons: fakeAssets{}}
		ctx := context.Background()
		if w, err := ParseWidget(doc); err == nil {
			if _, err := RenderWidgetHTML(ctx, w, opts); err != nil {
				t.Fatal(err)
			}
			if _, err := RenderWidgetPNG(ctx, w, opts); err != nil {
				t.Fatal(err)
			}
		}
		if c, err := ParseWallet(doc); err == nil {
			if _, err := RenderWalletHTML(ctx, c, opts); err != nil {
				t.Fatal(err)
			}
			if _, err := RenderWalletPNG(ctx, c, opts); err != nil {
				t.Fatal(err)
			}
		}
	})
}
