package codes

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/aztec"
	"github.com/makiuchi-d/gozxing/datamatrix"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/oned"
	"github.com/makiuchi-d/gozxing/qrcode"
	qrdecoder "github.com/makiuchi-d/gozxing/qrcode/decoder"
	"golang.org/x/image/draw"
)

type Code struct {
	Format   string `json:"format"`
	Text     string `json:"text"`
	BytesB64 string `json:"bytesB64,omitempty"`
	ECLevel  string `json:"ecLevel,omitempty"`
	Version  int    `json:"version,omitempty"`
	Bounds   Bounds `json:"bounds"`
	Node     string `json:"node,omitempty"`
}

type Options struct {
	Region *Bounds
	Images []Image
	Scale  float64
	Budget time.Duration
}

type Result struct {
	Codes   []Code
	Regions int
	Partial bool
}

const (
	DefaultBudget = 1500 * time.Millisecond
	MaxCrops      = 8
	cropPad       = 0.08
	minCropSide   = 48
	frameSide     = 1600
	cropSide      = 1024
)

var ErrBusy = errors.New("the code reader is busy with other screenshots; try again in a moment")

var slots = make(chan struct{}, 2)

type region struct {
	rect   image.Rectangle
	node   string
	invert bool
}

// Scan decodes every code it finds in img within the budget: the whole frame
// (or Region), then crops around Images. Bounds are in device pixels; Scale
// is screenshot pixels per device pixel.
func Scan(ctx context.Context, img image.Image, opts Options) (Result, error) {
	scale := cmp.Or(opts.Scale, 1)
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(opts.Budget, DefaultBudget))
	defer cancel()
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ErrBusy
	}
	regions := plan(img.Bounds(), opts, scale)
	var (
		mu    sync.Mutex
		found []Code
		done  = make(chan struct{})
		count int
	)
	go func() {
		defer func() { <-slots; close(done) }()
		for _, r := range regions {
			if ctx.Err() != nil {
				return
			}
			mu.Lock()
			skip := r.invert && len(found) > 0
			mu.Unlock()
			var codes []Code
			if !skip {
				codes = decodeRegion(ctx, img, r, scale)
			}
			mu.Lock()
			found = append(found, codes...)
			count++
			mu.Unlock()
		}
	}()
	partial := false
	select {
	case <-done:
	case <-ctx.Done():
		partial = true
	}
	mu.Lock()
	snapshot, scanned := slices.Clone(found), count
	mu.Unlock()
	if scanned < len(regions) || ctx.Err() != nil {
		partial = true
	}
	return Result{Codes: merge(snapshot, opts.Images), Regions: scanned, Partial: partial}, nil
}

func plan(frame image.Rectangle, opts Options, scale float64) []region {
	toPx := func(b Bounds, pad float64) image.Rectangle {
		px, py := int(float64(b.W)*pad), int(float64(b.H)*pad)
		return image.Rect(
			int(float64(b.X-px)*scale), int(float64(b.Y-py)*scale),
			int(math.Ceil(float64(b.X+b.W+px)*scale)), int(math.Ceil(float64(b.Y+b.H+py)*scale)),
		).Intersect(frame)
	}
	area := frame
	if opts.Region != nil {
		area = toPx(*opts.Region, 0)
	}
	if area.Empty() {
		return nil
	}
	regions := []region{{rect: area}}
	crops := 0
	for _, im := range opts.Images {
		if crops == MaxCrops {
			break
		}
		r := toPx(im.Bounds, cropPad).Intersect(area)
		if r.Dx() < minCropSide || r.Dy() < minCropSide || r == area {
			continue
		}
		regions = append(regions, region{rect: r, node: im.Ref})
		crops++
	}
	return append(regions, region{rect: area, invert: true})
}

type subImager interface {
	SubImage(r image.Rectangle) image.Image
}

func decodeRegion(ctx context.Context, img image.Image, r region, scale float64) (out []Code) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	src := img
	if s, ok := img.(subImager); ok {
		src = s.SubImage(r.rect)
	}
	limit := cropSide
	if r.node == "" {
		limit = frameSide
	}
	f := 1.0
	if side := max(r.rect.Dx(), r.rect.Dy()); side > limit {
		f = float64(limit) / float64(side)
		dst := image.NewGray(image.Rect(0, 0, max(1, int(float64(r.rect.Dx())*f)), max(1, int(float64(r.rect.Dy())*f))))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, r.rect, draw.Src, nil)
		src = dst
	} else {
		dst := image.NewGray(image.Rect(0, 0, r.rect.Dx(), r.rect.Dy()))
		draw.Draw(dst, dst.Bounds(), src, r.rect.Min, draw.Src)
		src = dst
	}
	lum := gozxing.NewLuminanceSourceFromImage(src)
	if r.invert {
		lum = gozxing.NewInvertedLuminanceSource(lum)
	}
	bmp, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(lum))
	if err != nil {
		return nil
	}
	toDevice := func(p gozxing.ResultPoint) (float64, float64) {
		return (float64(r.rect.Min.X) + p.GetX()/f) / scale, (float64(r.rect.Min.Y) + p.GetY()/f) / scale
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	var results []*gozxing.Result
	if rs, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, hints); err == nil {
		results = append(results, rs...)
	}
	for _, reader := range readers(len(results) == 0, hints) {
		if ctx.Err() != nil {
			break
		}
		if res, err := reader.Decode(bmp, hints); err == nil {
			results = append(results, res)
		}
	}
	for _, res := range results {
		c := convert(res, toDevice)
		c.Node = r.node
		out = append(out, c)
	}
	return out
}

func readers(withQR bool, hints map[gozxing.DecodeHintType]any) []gozxing.Reader {
	list := []gozxing.Reader{
		datamatrix.NewDataMatrixReader(),
		aztec.NewAztecReader(),
		oned.NewMultiFormatUPCEANReader(hints),
		oned.NewCode128Reader(),
		oned.NewCode39Reader(),
		oned.NewCode93Reader(),
		oned.NewITFReader(),
		oned.NewCodaBarReader(),
	}
	if withQR {
		list = append([]gozxing.Reader{qrcode.NewQRCodeReader()}, list...)
	}
	return list
}

var formats = map[gozxing.BarcodeFormat]string{
	gozxing.BarcodeFormat_QR_CODE:     "qr",
	gozxing.BarcodeFormat_AZTEC:       "aztec",
	gozxing.BarcodeFormat_DATA_MATRIX: "datamatrix",
	gozxing.BarcodeFormat_PDF_417:     "pdf417",
	gozxing.BarcodeFormat_EAN_8:       "ean8",
	gozxing.BarcodeFormat_EAN_13:      "ean13",
	gozxing.BarcodeFormat_UPC_A:       "upca",
	gozxing.BarcodeFormat_UPC_E:       "upce",
	gozxing.BarcodeFormat_CODE_39:     "code39",
	gozxing.BarcodeFormat_CODE_93:     "code93",
	gozxing.BarcodeFormat_CODE_128:    "code128",
	gozxing.BarcodeFormat_ITF:         "itf",
	gozxing.BarcodeFormat_CODABAR:     "codabar",
}

func convert(res *gozxing.Result, toDevice func(gozxing.ResultPoint) (float64, float64)) Code {
	c := Code{Format: cmp.Or(formats[res.GetBarcodeFormat()], fmt.Sprint(res.GetBarcodeFormat())), Text: res.GetText()}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range res.GetResultPoints() {
		if p == nil {
			continue
		}
		x, y := toDevice(p)
		minX, minY, maxX, maxY = math.Min(minX, x), math.Min(minY, y), math.Max(maxX, x), math.Max(maxY, y)
	}
	if !math.IsInf(minX, 0) {
		c.Bounds = Bounds{int(minX), int(minY), max(1, int(math.Ceil(maxX-minX))), max(1, int(math.Ceil(maxY-minY)))}
	}
	meta := res.GetResultMetadata()
	if ec, ok := meta[gozxing.ResultMetadataType_ERROR_CORRECTION_LEVEL].(string); ok {
		c.ECLevel = ec
	}
	if c.Format == "qr" {
		c.Version = qrVersion(c.ECLevel, len(res.GetRawBytes()))
		c.Bounds = finderToEdges(c.Bounds, c.Version)
	}
	if segs, ok := meta[gozxing.ResultMetadataType_BYTE_SEGMENTS].([][]byte); ok && len(segs) > 0 {
		raw := bytes.Join(segs, nil)
		if !utf8.Valid(raw) || !bytes.Contains([]byte(c.Text), raw) {
			c.BytesB64 = base64.StdEncoding.EncodeToString(raw)
		}
	}
	return c
}

func finderToEdges(b Bounds, version int) Bounds {
	if version == 0 {
		return b
	}
	span := float64(17 + 4*version - 7)
	px, py := int(math.Round(3.5*float64(b.W)/span)), int(math.Round(3.5*float64(b.H)/span))
	return Bounds{b.X - px, b.Y - py, b.W + 2*px, b.H + 2*py}
}

func qrVersion(ecLevel string, dataCodewords int) int {
	level, err := qrdecoder.ErrorCorrectionLevel_ValueOf(ecLevel)
	if err != nil || dataCodewords == 0 {
		return 0
	}
	for n := 1; n <= 40; n++ {
		v, err := qrdecoder.Version_GetVersionForNumber(n)
		if err != nil {
			return 0
		}
		if v.GetTotalCodewords()-v.GetECBlocksForLevel(level).GetTotalECCodewords() == dataCodewords {
			return n
		}
	}
	return 0
}

func merge(found []Code, images []Image) []Code {
	out := []Code{}
	for _, c := range found {
		if i := slices.IndexFunc(out, func(o Code) bool { return o.Format == c.Format && o.Text == c.Text && near(o.Bounds, c.Bounds) }); i >= 0 {
			if out[i].Node == "" {
				out[i].Node = c.Node
			}
			continue
		}
		out = append(out, c)
	}
	for i := range out {
		if out[i].Node != "" {
			continue
		}
		cx, cy := out[i].Bounds.X+out[i].Bounds.W/2, out[i].Bounds.Y+out[i].Bounds.H/2
		best := -1
		for j, im := range images {
			if im.Ref != "" && im.Bounds.contains(cx, cy) && (best < 0 || im.Bounds.area() < images[best].Bounds.area()) {
				best = j
			}
		}
		if best >= 0 {
			out[i].Node = images[best].Ref
		}
	}
	slices.SortStableFunc(out, func(a, b Code) int {
		return cmp.Or(cmp.Compare(a.Bounds.Y, b.Bounds.Y), cmp.Compare(a.Bounds.X, b.Bounds.X))
	})
	return out
}

func near(a, b Bounds) bool {
	ax, ay := a.X+a.W/2, a.Y+a.H/2
	bx, by := b.X+b.W/2, b.Y+b.H/2
	tol := max(a.W, a.H, b.W, b.H, 16)
	return abs(ax-bx) <= tol && abs(ay-by) <= tol
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
