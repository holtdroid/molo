package widgets

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/boombuler/barcode"
	bbaztec "github.com/boombuler/barcode/aztec"
	bbpdf417 "github.com/boombuler/barcode/pdf417"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/datamatrix"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
)

type Format string

const (
	FormatQR         Format = "qr"
	FormatAztec      Format = "aztec"
	FormatDataMatrix Format = "datamatrix"
	FormatPDF417     Format = "pdf417"
	FormatEAN8       Format = "ean8"
	FormatEAN13      Format = "ean13"
	FormatUPCA       Format = "upca"
	FormatUPCE       Format = "upce"
	FormatCode39     Format = "code39"
	FormatCode93     Format = "code93"
	FormatCode128    Format = "code128"
	FormatITF        Format = "itf"
	FormatCodabar    Format = "codabar"
)

type formatSpec struct {
	linear  bool
	zxing   gozxing.BarcodeFormat
	writer  func() gozxing.Writer
	charset string
	digits  []int
}

const digits = "0123456789"

var formats = map[Format]formatSpec{
	FormatQR:         {zxing: gozxing.BarcodeFormat_QR_CODE, writer: func() gozxing.Writer { return qrcode.NewQRCodeWriter() }},
	FormatAztec:      {},
	FormatDataMatrix: {zxing: gozxing.BarcodeFormat_DATA_MATRIX, writer: datamatrix.NewDataMatrixWriter},
	FormatPDF417:     {},
	FormatEAN8:       {linear: true, zxing: gozxing.BarcodeFormat_EAN_8, writer: oned.NewEAN8Writer, charset: digits, digits: []int{7, 8}},
	FormatEAN13:      {linear: true, zxing: gozxing.BarcodeFormat_EAN_13, writer: oned.NewEAN13Writer, charset: digits, digits: []int{12, 13}},
	FormatUPCA:       {linear: true, zxing: gozxing.BarcodeFormat_UPC_A, writer: oned.NewUPCAWriter, charset: digits, digits: []int{11, 12}},
	FormatUPCE:       {linear: true, zxing: gozxing.BarcodeFormat_UPC_E, writer: oned.NewUPCEWriter, charset: digits, digits: []int{7, 8}},
	FormatCode39:     {linear: true, zxing: gozxing.BarcodeFormat_CODE_39, writer: oned.NewCode39Writer, charset: digits + "ABCDEFGHIJKLMNOPQRSTUVWXYZ-. $/+%"},
	FormatCode93:     {linear: true, zxing: gozxing.BarcodeFormat_CODE_93, writer: oned.NewCode93Writer},
	FormatCode128:    {linear: true, zxing: gozxing.BarcodeFormat_CODE_128, writer: oned.NewCode128Writer},
	FormatITF:        {linear: true, zxing: gozxing.BarcodeFormat_ITF, writer: oned.NewITFWriter, charset: digits},
	FormatCodabar:    {linear: true, zxing: gozxing.BarcodeFormat_CODABAR, writer: oned.NewCodaBarWriter, charset: digits + "-$:/.+ABCD"},
}

func FormatNames() []string {
	names := make([]string, 0, len(formats))
	for f := range formats {
		names = append(names, string(f))
	}
	slices.Sort(names)
	return names
}

type Matrix struct {
	W, H   int
	Bits   []bool
	Linear bool
}

func (m *Matrix) At(x, y int) bool { return m.Bits[y*m.W+x] }

func Encode(format Format, text, ecLevel string, version int) (*Matrix, error) {
	spec, ok := formats[format]
	if !ok {
		return nil, fmt.Errorf("unknown code format %q", format)
	}
	if text == "" {
		return nil, errors.New("code text is empty")
	}
	limit := MaxCodeText
	if spec.linear {
		limit = MaxLinearCodeText
	}
	if len(text) > limit {
		return nil, fmt.Errorf("%s text is %d bytes, the limit is %d", format, len(text), limit)
	}
	if spec.linear {
		if strings.ContainsFunc(text, func(r rune) bool { return r > 0x7e || r < 0x20 }) {
			return nil, fmt.Errorf("%s takes printable ASCII only", format)
		}
		if spec.charset != "" && strings.Trim(text, spec.charset) != "" {
			return nil, fmt.Errorf("%s takes only the characters %q", format, spec.charset)
		}
		if spec.digits != nil && !slices.Contains(spec.digits, len(text)) {
			return nil, fmt.Errorf("%s takes %d digits, or %d with the check digit; got %d", format, spec.digits[0], spec.digits[1], len(text))
		}
		if format == FormatITF && len(text)%2 != 0 {
			return nil, errors.New("itf takes an even number of digits")
		}
	} else if !utf8.ValidString(text) {
		return nil, fmt.Errorf("%s text is not valid UTF-8", format)
	}
	switch format {
	case FormatAztec:
		bc, err := bbaztec.Encode([]byte(text), 23, 0)
		if err != nil {
			return nil, fmt.Errorf("aztec: %w", err)
		}
		return fromBarcode(bc, false), nil
	case FormatPDF417:
		bc, err := bbpdf417.Encode(text, 4)
		if err != nil {
			return nil, fmt.Errorf("pdf417: %w", err)
		}
		return fromBarcode(bc, false), nil
	}
	hints := map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_MARGIN: 0}
	if format == FormatQR {
		hints[gozxing.EncodeHintType_CHARACTER_SET] = "UTF-8"
		hints[gozxing.EncodeHintType_ERROR_CORRECTION] = cmp.Or(ecLevel, "M")
		if version != 0 {
			hints[gozxing.EncodeHintType_QR_VERSION] = version
		}
	}
	bm, err := spec.writer().Encode(text, spec.zxing, 0, 0, hints)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", format, cleanZXingError(err))
	}
	m := &Matrix{W: bm.GetWidth(), H: bm.GetHeight(), Linear: spec.linear}
	if spec.linear {
		m.H = 1
	}
	m.Bits = make([]bool, m.W*m.H)
	for y := range m.H {
		for x := range m.W {
			m.Bits[y*m.W+x] = bm.Get(x, y)
		}
	}
	return m, nil
}

func fromBarcode(bc barcode.Barcode, linear bool) *Matrix {
	b := bc.Bounds()
	m := &Matrix{W: b.Dx(), H: b.Dy(), Linear: linear}
	m.Bits = make([]bool, m.W*m.H)
	for y := range m.H {
		for x := range m.W {
			r, _, _, _ := bc.At(b.Min.X+x, b.Min.Y+y).RGBA()
			m.Bits[y*m.W+x] = r < 0x8000
		}
	}
	return m
}

func cleanZXingError(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, "Exception: "); i >= 0 {
		s = s[i+len("Exception: "):]
	}
	return s
}

// CodePNG draws the code black on white with a quiet zone, about 720 pixels
// wide, for a device's camera to read.
func CodePNG(format Format, text, ecLevel string) ([]byte, error) {
	m, err := Encode(format, text, ecLevel, 0)
	if err != nil {
		return nil, err
	}
	quiet := 4
	if m.Linear {
		quiet = 10
	}
	scale := max(1, 720/(m.W+2*quiet))
	w := (m.W + 2*quiet) * scale
	h := (m.H + 2*quiet) * scale
	if m.Linear {
		h = max(w/3, 160)
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := range h {
		my := y/scale - quiet
		if m.Linear {
			my = 0
			if y < quiet*scale/2 || y >= h-quiet*scale/2 {
				continue
			}
		}
		if my < 0 || my >= m.H {
			continue
		}
		for x := range w {
			mx := x/scale - quiet
			if mx >= 0 && mx < m.W && m.At(mx, my) {
				img.Pix[y*img.Stride+x] = 0
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
