package widgets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/aztec"
	"github.com/makiuchi-d/gozxing/datamatrix"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func matrixImage(m *Matrix, quiet, mod int) image.Image {
	h := m.H
	if m.Linear {
		h = 40
	}
	w := (m.W + 2*quiet) * mod
	img := image.NewGray(image.Rect(0, 0, w, (h+2*quiet)*mod))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := range h {
		for x := range m.W {
			my := y
			if m.Linear {
				my = 0
			}
			if !m.At(x, my) {
				continue
			}
			for dy := range mod {
				for dx := range mod {
					img.SetGray((x+quiet)*mod+dx, (y+quiet)*mod+dy, color.Gray{})
				}
			}
		}
	}
	return img
}

func TestEncodeRoundTrip(t *testing.T) {
	cases := []struct {
		format Format
		text   string
		want   string
		reader gozxing.Reader
	}{
		{FormatQR, "https://example.dev/c/42 — привет", "", qrcode.NewQRCodeReader()},
		{FormatAztec, "Greenleaf 12480", "", aztec.NewAztecReader()},
		{FormatDataMatrix, "PK-7731-0042", "", datamatrix.NewDataMatrixReader()},
		{FormatEAN8, "9638507", "96385074", oned.NewEAN8Reader()},
		{FormatEAN13, "4006381333931", "", oned.NewEAN13Reader()},
		{FormatEAN13, "290000001234", "2900000012349", oned.NewEAN13Reader()},
		{FormatUPCA, "03600029145", "036000291452", oned.NewUPCAReader()},
		{FormatUPCE, "0123456", "01234565", oned.NewUPCEReader()},
		{FormatCode39, "GL-2026", "", oned.NewCode39Reader()},
		{FormatCode93, "Parcelo 42", "", oned.NewCode93Reader()},
		{FormatCode128, "Greenleaf/2026?x=1", "", oned.NewCode128Reader()},
		{FormatITF, "12345678", "", oned.NewITFReader()},
		{FormatCodabar, "A40156B", "40156", oned.NewCodaBarReader()},
	}
	for _, tc := range cases {
		t.Run(string(tc.format)+" "+tc.text, func(t *testing.T) {
			m, err := Encode(tc.format, tc.text, "", 0)
			if err != nil {
				t.Fatal(err)
			}
			quiet := 4
			if m.Linear {
				quiet = 10
			}
			bmp, err := gozxing.NewBinaryBitmapFromImage(matrixImage(m, quiet, 4))
			if err != nil {
				t.Fatal(err)
			}
			hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_PURE_BARCODE: true}
			res, err := tc.reader.Decode(bmp, hints)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.want
			if want == "" {
				want = tc.text
			}
			if got := strings.Trim(res.GetText(), "ABCD"); got != strings.Trim(want, "ABCD") && res.GetText() != want {
				t.Fatalf("decoded %q, want %q", res.GetText(), want)
			}
		})
	}
}

func TestEncodePDF417(t *testing.T) {
	m, err := Encode(FormatPDF417, "Greenleaf boarding 42", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if m.Linear || m.W <= m.H || len(m.Bits) != m.W*m.H {
		t.Fatalf("unexpected pdf417 matrix %dx%d", m.W, m.H)
	}
}

func TestEncodeQROptions(t *testing.T) {
	low, err := Encode(FormatQR, "hello", "L", 0)
	if err != nil {
		t.Fatal(err)
	}
	v10, err := Encode(FormatQR, "hello", "H", 10)
	if err != nil {
		t.Fatal(err)
	}
	if low.W != 21 || v10.W != 57 {
		t.Fatalf("sizes %d and %d, want 21 and 57", low.W, v10.W)
	}
	if _, err := Encode(FormatQR, strings.Repeat("x", 500), "H", 1); err == nil {
		t.Fatal("expected data too big for version 1")
	}
}

func TestEncodeErrors(t *testing.T) {
	cases := []struct {
		format Format
		text   string
		msg    string
	}{
		{"nope", "1", "unknown code format"},
		{FormatEAN13, "", "empty"},
		{FormatEAN13, "12345", "takes 12 digits"},
		{FormatEAN13, "400638133393A", "only the characters"},
		{FormatEAN13, "4006381333932", "ean13"},
		{FormatITF, "123", "even number"},
		{FormatCode39, "lower", "only the characters"},
		{FormatCode128, "привет", "printable ASCII"},
		{FormatCode128, strings.Repeat("1", 81), "limit is 80"},
		{FormatQR, strings.Repeat("1", 1025), "limit is 1024"},
		{FormatQR, "\xff", "UTF-8"},
	}
	for _, tc := range cases {
		_, err := Encode(tc.format, tc.text, "", 0)
		if err == nil || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s %q: got %v, want an error with %q", tc.format, tc.text, err, tc.msg)
		}
	}
}

func TestCodePNG(t *testing.T) {
	cases := []struct {
		format Format
		text   string
		reader gozxing.Reader
		err    string
	}{
		{FormatQR, "https://example.dev/pay?id=42", qrcode.NewQRCodeReader(), ""},
		{FormatDataMatrix, "PK-7731-0042", datamatrix.NewDataMatrixReader(), ""},
		{FormatEAN13, "4006381333931", oned.NewEAN13Reader(), ""},
		{FormatCode128, "Greenleaf/2026", oned.NewCode128Reader(), ""},
		{FormatEAN13, "12", nil, "digits"},
		{"nope", "x", nil, "unknown code format"},
	}
	for _, tc := range cases {
		t.Run(string(tc.format)+" "+tc.text, func(t *testing.T) {
			data, err := CodePNG(tc.format, tc.text, "")
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() < 300 || b.Dx() > 1000 {
				t.Fatalf("width %d", b.Dx())
			}
			bmp, err := gozxing.NewBinaryBitmapFromImage(img)
			if err != nil {
				t.Fatal(err)
			}
			res, err := tc.reader.Decode(bmp, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true})
			if err != nil {
				t.Fatal(err)
			}
			if res.GetText() != tc.text {
				t.Fatalf("decoded %q", res.GetText())
			}
		})
	}
}
