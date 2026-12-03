package codes

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/datamatrix"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
)

type placed struct {
	format gozxing.BarcodeFormat
	text   string
	at     image.Point
	w, h   int
	ec     string
}

func render(t *testing.T, w, h int, codes []placed, dark bool) *image.RGBA {
	t.Helper()
	bg, fg := color.White, color.Black
	if dark {
		bg, fg = color.Black, color.White
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	for _, c := range codes {
		var writer gozxing.Writer
		hints := map[gozxing.EncodeHintType]any{}
		switch c.format {
		case gozxing.BarcodeFormat_QR_CODE:
			writer = qrcode.NewQRCodeWriter()
			hints[gozxing.EncodeHintType_ERROR_CORRECTION] = c.ec
			hints[gozxing.EncodeHintType_MARGIN] = 0
		case gozxing.BarcodeFormat_EAN_13:
			writer = oned.NewEAN13Writer()
		case gozxing.BarcodeFormat_CODE_128:
			writer = oned.NewCode128Writer()
		case gozxing.BarcodeFormat_DATA_MATRIX:
			writer = datamatrix.NewDataMatrixWriter()
		}
		m, err := writer.Encode(c.text, c.format, c.w, c.h, hints)
		if err != nil {
			t.Fatal(err)
		}
		for y := range m.GetHeight() {
			for x := range m.GetWidth() {
				if m.Get(x, y) {
					img.Set(c.at.X+x, c.at.Y+y, fg)
				}
			}
		}
	}
	return img
}

func TestScan(t *testing.T) {
	qrA := placed{format: gozxing.BarcodeFormat_QR_CODE, text: "https://example.dev/promo?code=SPRING", at: image.Pt(100, 200), w: 400, h: 400, ec: "M"}
	qrB := placed{format: gozxing.BarcodeFormat_QR_CODE, text: "WIFI:T:WPA;S:molo;P:secret;;", at: image.Pt(600, 1400), w: 380, h: 380, ec: "H"}
	ean := placed{format: gozxing.BarcodeFormat_EAN_13, text: "4006381333931", at: image.Pt(140, 900), w: 600, h: 200}
	c128 := placed{format: gozxing.BarcodeFormat_CODE_128, text: "MOLO-128-XYZ", at: image.Pt(140, 1800), w: 700, h: 180}
	dm := placed{format: gozxing.BarcodeFormat_DATA_MATRIX, text: "datamatrix payload", at: image.Pt(300, 600), w: 240, h: 240}
	tests := []struct {
		name    string
		codes   []placed
		dark    bool
		opts    Options
		want    []string
		version int
		ec      string
	}{
		{"one qr", []placed{qrA}, false, Options{}, []string{"qr:" + qrA.text}, 0, "M"},
		{"two qr", []placed{qrA, qrB}, false, Options{}, []string{"qr:" + qrA.text, "qr:" + qrB.text}, 0, ""},
		{"ean13", []placed{ean}, false, Options{}, []string{"ean13:" + ean.text}, 0, ""},
		{"code128", []placed{c128}, false, Options{}, []string{"code128:" + c128.text}, 0, ""},
		{"datamatrix in an image node", []placed{dm, qrA}, false, Options{Images: []Image{{Ref: "e2", Bounds: Bounds{300, 600, 240, 240}}}}, []string{"datamatrix:" + dm.text, "qr:" + qrA.text}, 0, ""},
		{"datamatrix in a region", []placed{dm}, false, Options{Region: &Bounds{250, 550, 340, 340}}, []string{"datamatrix:" + dm.text}, 0, ""},
		{"dark mode qr", []placed{qrA}, true, Options{}, []string{"qr:" + qrA.text}, 0, ""},
		{"region keeps one", []placed{qrA, qrB}, false, Options{Region: &Bounds{550, 1350, 500, 500}}, []string{"qr:" + qrB.text}, 0, "H"},
		{"crops find a barcode next to a qr", []placed{qrA, c128}, false, Options{Images: []Image{{Ref: "e4", Bounds: Bounds{140, 1800, 700, 180}}}}, []string{"qr:" + qrA.text, "code128:" + c128.text}, 0, ""},
		{"nothing", nil, false, Options{}, nil, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := render(t, 1080, 2340, tt.codes, tt.dark)
			tt.opts.Budget = 10 * time.Second
			res, err := Scan(context.Background(), img, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Code{}
			for _, c := range res.Codes {
				got[c.Format+":"+c.Text] = c
			}
			if len(got) != len(tt.want) {
				t.Fatalf("codes = %+v, want %v", res.Codes, tt.want)
			}
			for _, w := range tt.want {
				if _, ok := got[w]; !ok {
					t.Fatalf("missing %s in %+v", w, res.Codes)
				}
			}
			if res.Partial {
				t.Fatalf("partial with a 10 s budget")
			}
			if tt.ec != "" && res.Codes[0].ECLevel != tt.ec {
				t.Fatalf("ecLevel = %q, want %q", res.Codes[0].ECLevel, tt.ec)
			}
		})
	}
}

func TestScanQRDetails(t *testing.T) {
	qr := placed{format: gozxing.BarcodeFormat_QR_CODE, text: "hello", at: image.Pt(200, 300), w: 420, h: 420, ec: "L"}
	img := render(t, 1080, 2340, []placed{qr}, false)
	res, err := Scan(context.Background(), img, Options{Budget: 10 * time.Second, Images: []Image{{Ref: "e7", Bounds: Bounds{180, 280, 460, 460}}}})
	if err != nil || len(res.Codes) != 1 {
		t.Fatalf("codes %+v, err %v", res.Codes, err)
	}
	c := res.Codes[0]
	if c.Version != 1 || c.ECLevel != "L" || c.Node != "e7" || c.BytesB64 != "" {
		t.Fatalf("code %+v, want version 1, L, node e7", c)
	}
	if abs(c.Bounds.X-200) > 12 || abs(c.Bounds.Y-300) > 12 || abs(c.Bounds.W-420) > 24 || abs(c.Bounds.H-420) > 24 {
		t.Fatalf("bounds %+v, want about 200,300 420×420", c.Bounds)
	}
}

func TestScanScale(t *testing.T) {
	qr := placed{format: gozxing.BarcodeFormat_QR_CODE, text: "half", at: image.Pt(100, 100), w: 200, h: 200, ec: "M"}
	img := render(t, 540, 1170, []placed{qr}, false)
	res, err := Scan(context.Background(), img, Options{Scale: 0.5, Budget: 10 * time.Second})
	if err != nil || len(res.Codes) != 1 {
		t.Fatalf("codes %+v, err %v", res.Codes, err)
	}
	if b := res.Codes[0].Bounds; abs(b.X-200) > 16 || abs(b.W-400) > 32 {
		t.Fatalf("bounds %+v, want device pixels around x=200 w=400", b)
	}
}

func TestScanBudget(t *testing.T) {
	img := render(t, 1080, 2340, nil, false)
	res, err := Scan(context.Background(), img, Options{Budget: time.Nanosecond})
	if err != nil && !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if err == nil && !res.Partial {
		t.Fatalf("a spent budget gave a complete result: %+v", res)
	}
}

func TestImages(t *testing.T) {
	h := contract.UIHierarchy{Nodes: []contract.UINode{
		{Parent: -1, Class: "android.widget.FrameLayout", W: 1080, H: 2340},
		{Parent: 0, Class: "android.widget.ImageView", ResourceID: "com.shop:id/qr", Package: "com.shop", Description: "Your QR", X: 270, Y: 600, W: 540, H: 540},
		{Parent: 0, Class: "androidx.appcompat.widget.AppCompatImageButton", Package: "com.shop", X: 10, Y: 10, W: 96, H: 96},
		{Parent: 0, Class: "android.view.View", Package: "com.shop", X: 0, Y: 1300, W: 1080, H: 400},
		{Parent: 0, Class: "android.view.View", Package: "com.shop", X: 0, Y: 1800, W: 20, H: 20},
		{Parent: 0, Class: "android.widget.TextView", Text: "Balance", Package: "com.shop", X: 0, Y: 1900, W: 1080, H: 200},
		{Parent: 0, Class: "android.widget.ImageView", Package: "com.android.systemui", X: 0, Y: 0, W: 1080, H: 80},
	}}
	got := Images(h)
	want := []Image{
		{Class: "View", Bounds: Bounds{0, 1300, 1080, 400}},
		{Ref: "e1", Class: "ImageView", ID: "qr", Desc: "Your QR", Bounds: Bounds{270, 600, 540, 540}},
		{Class: "AppCompatImageButton", Bounds: Bounds{10, 10, 96, 96}},
	}
	if len(got) != len(want) {
		t.Fatalf("images = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("image %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
