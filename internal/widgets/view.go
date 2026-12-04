package widgets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/image/draw"
)

const (
	MaxAppIconBytes = 512 << 10
	MaxAppIconSide  = 1024
	iconSide        = 96
)

type AppIcons interface {
	AppIcon(ctx context.Context, pkg string) ([]byte, error)
}

type SVGIcons interface {
	SVGIcon(ctx context.Context, name string) ([]byte, error)
}

type Options struct {
	Data     Data
	AppIcons AppIcons
	SVGIcons SVGIcons
	Width    int
}

type iconView struct {
	img     image.Image
	PNGData string
	SVG     *SVG
}

type mdSpan struct {
	Text               string
	Bold, Italic, Code bool
}

type mdBlock struct {
	Bullet  bool
	Heading bool
	Gap     bool
	Spans   []mdSpan
}

type textView struct {
	Tone  Tone
	Lines []mdBlock
}

type statView struct {
	Label, Value, Unit, Delta string
	DeltaTone                 Tone
}

type progressView struct {
	Label, Text string
	Frac        float64
}

type tierView struct {
	Name, Next string
	HasFrac    bool
	Frac       float64
}

type itemView struct {
	Title, Subtitle, Trailing string
	Icon                      *iconView
}

type seriesView struct {
	Name   string
	Points []float64
	Color  string
}

type chartView struct {
	Kind     ChartKind
	Series   []seriesView
	Min, Max float64
	Count    int
}

type codeView struct {
	Format          Format
	Matrix          *Matrix
	Quiet           int
	Caption, Number string
	Err             string
}

type buttonView struct {
	Label   string
	Confirm bool
}

type blockView struct {
	Type     string
	Text     *textView
	Stat     *statView
	Progress *progressView
	Tier     *tierView
	List     []itemView
	Chart    *chartView
	Code     *codeView
	Image    *iconView
	Button   *buttonView
	Row      []blockView
	Updated  string
}

type widgetView struct {
	Title, Description string
	Size               Size
	Icon               *iconView
	Blocks             []blockView
}

type fieldView struct {
	Label, Value string
}

type walletView struct {
	Program, Balance, Tier, Number string
	Icon                           *iconView
	Fields                         []fieldView
	Code                           *codeView
	Actions                        []string
}

type resolver struct {
	ctx   context.Context
	opts  Options
	icons map[Icon]*iconView
}

func (r *resolver) icon(ic *Icon) *iconView {
	if ic == nil || validIcon(*ic) != nil {
		return nil
	}
	if v, ok := r.icons[*ic]; ok {
		return v
	}
	v := r.loadIcon(ic)
	if r.icons == nil {
		r.icons = map[Icon]*iconView{}
	}
	r.icons[*ic] = v
	return v
}

func (r *resolver) loadIcon(ic *Icon) *iconView {
	if ic.App != "" {
		if r.opts.AppIcons == nil {
			return nil
		}
		b, err := r.opts.AppIcons.AppIcon(r.ctx, ic.App)
		if err != nil {
			return nil
		}
		img, err := decodeAppIcon(b)
		if err != nil {
			return nil
		}
		var buf bytes.Buffer
		if png.Encode(&buf, img) != nil {
			return nil
		}
		return &iconView{img: img, PNGData: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}
	}
	if r.opts.SVGIcons == nil {
		return nil
	}
	b, err := r.opts.SVGIcons.SVGIcon(r.ctx, strings.TrimPrefix(ic.Icon, "svg:"))
	if err != nil {
		return nil
	}
	s, err := SanitizeSVG(b)
	if err != nil {
		return nil
	}
	return &iconView{SVG: s}
}

func decodeAppIcon(b []byte) (image.Image, error) {
	if len(b) > MaxAppIconBytes {
		return nil, errors.New("app icon is too large")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxAppIconSide || cfg.Height > MaxAppIconSide {
		return nil, fmt.Errorf("app icon is %dx%d", cfg.Width, cfg.Height)
	}
	src, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, iconSide, iconSide))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst, nil
}

func (r *resolver) code(format Format, text Value, ecLevel string, version int, caption string, number *Value) *codeView {
	cv := &codeView{Format: format, Caption: caption}
	if number != nil {
		cv.Number = r.opts.Data.String(*number)
	}
	m, err := Encode(format, r.opts.Data.String(text), ecLevel, version)
	if err != nil {
		cv.Err = "Code unavailable"
		return cv
	}
	cv.Matrix = m
	switch {
	case m.Linear:
		cv.Quiet = 10
	case format == FormatQR:
		cv.Quiet = 4
	default:
		cv.Quiet = 2
	}
	return cv
}

var chartColors = []string{colorAccent, colorAgent, colorOK}

func (r *resolver) block(b Block) blockView {
	d := r.opts.Data
	v := blockView{Type: b.Type()}
	switch v.Type {
	case "text":
		v.Text = &textView{Tone: b.Text.Tone, Lines: parseMarkdown(d.String(b.Text.MD))}
	case "stat":
		sv := &statView{Label: b.Stat.Label, Value: d.String(b.Stat.Value), Unit: b.Stat.Unit}
		if b.Stat.Delta != nil {
			sv.Delta = d.String(*b.Stat.Delta)
			switch {
			case strings.HasPrefix(sv.Delta, "+"):
				sv.DeltaTone = ToneOK
			case strings.HasPrefix(sv.Delta, "-"), strings.HasPrefix(sv.Delta, "−"):
				sv.DeltaTone = ToneDanger
			default:
				sv.DeltaTone = ToneMuted
			}
		}
		v.Stat = sv
	case "progress":
		val, _ := d.Float(b.Progress.Value)
		maxV, _ := d.Float(b.Progress.Max)
		pv := &progressView{Label: b.Progress.Label, Text: formatScalar(val) + " / " + formatScalar(maxV)}
		if maxV > 0 {
			pv.Frac = clamp01(val / maxV)
		}
		v.Progress = pv
	case "tier":
		tv := &tierView{Name: d.String(b.Tier.Name)}
		if b.Tier.Next != nil {
			tv.Next = d.String(*b.Tier.Next)
		}
		if b.Tier.Progress != nil {
			if f, ok := d.Float(*b.Tier.Progress); ok {
				tv.HasFrac, tv.Frac = true, clamp01(f)
			}
		}
		v.Tier = tv
	case "list":
		for _, it := range d.Items(b.List.Items, b.List.Max) {
			v.List = append(v.List, itemView{Title: it.Title, Subtitle: it.Subtitle, Trailing: it.Trailing, Icon: r.icon(it.Icon)})
		}
	case "chart":
		cv := &chartView{Kind: b.Chart.Kind}
		first := true
		for i, s := range b.Chart.Series {
			if i >= MaxSeries {
				break
			}
			pts := d.Points(s.Points)
			for _, p := range pts {
				if first {
					cv.Min, cv.Max, first = p, p, false
				}
				cv.Min, cv.Max = min(cv.Min, p), max(cv.Max, p)
			}
			cv.Count = max(cv.Count, len(pts))
			cv.Series = append(cv.Series, seriesView{Name: s.Name, Points: pts, Color: chartColors[i]})
		}
		if cv.Kind == ChartBar && cv.Min > 0 {
			cv.Min = 0
		}
		if cv.Max == cv.Min {
			cv.Max = cv.Min + 1
		}
		v.Chart = cv
	case "code":
		v.Code = r.code(b.Code.Format, b.Code.Text, b.Code.ECLevel, b.Code.Version, b.Code.Caption, b.Code.Number)
	case "image":
		v.Image = r.icon(b.Image)
	case "button":
		v.Button = &buttonView{Label: b.Button.Label, Confirm: b.Button.Confirm != ""}
	case "row":
		for _, rb := range b.Row.Blocks {
			if rb.Row == nil {
				v.Row = append(v.Row, r.block(rb))
			}
		}
	case "updated":
		at := d.String(b.Updated.At)
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			at = t.UTC().Format("Jan 2, 15:04 UTC")
		}
		v.Updated = "Updated " + at
		if b.Updated.By != nil {
			if by := d.String(*b.Updated.By); by != "" {
				v.Updated += " · " + by
			}
		}
	}
	return v
}

func newWidgetView(ctx context.Context, w *Widget, opts Options) *widgetView {
	r := &resolver{ctx: ctx, opts: opts}
	v := &widgetView{Title: w.Title, Description: w.Description, Size: w.Size, Icon: r.icon(w.Icon)}
	for _, b := range w.Blocks {
		v.Blocks = append(v.Blocks, r.block(b))
	}
	return v
}

var camelRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func fieldLabel(k string) string {
	s := strings.ReplaceAll(camelRe.ReplaceAllString(k, "$1 $2"), "_", " ")
	s = strings.ToLower(s)
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func newWalletView(ctx context.Context, c *Wallet, opts Options) *walletView {
	r := &resolver{ctx: ctx, opts: opts}
	d := opts.Data
	v := &walletView{Program: c.Program, Icon: r.icon(c.Icon)}
	for _, k := range sortedKeys(c.Fields) {
		val := d.String(c.Fields[k])
		switch k {
		case "balance":
			v.Balance = val
		case "tier":
			v.Tier = val
		case "number":
			v.Number = val
		default:
			if val != "" {
				v.Fields = append(v.Fields, fieldView{Label: fieldLabel(k), Value: val})
			}
		}
	}
	if c.Code != nil {
		v.Code = r.code(c.Code.Format, c.Code.Text, c.Code.ECLevel, c.Code.Version, "", nil)
	}
	for _, a := range c.Actions {
		v.Actions = append(v.Actions, a.Label)
	}
	return v
}

func clamp01(f float64) float64 {
	return max(0, min(1, f))
}

var mdInlineRe = regexp.MustCompile("\\*\\*[^*\n]+\\*\\*|`[^`\n]+`|\\*[^*\\s][^*\n]*\\*")

func parseMarkdown(s string) []mdBlock {
	var out []mdBlock
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, mdBlock{Spans: parseInline(strings.Join(para, " "))})
			para = nil
		}
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			flush()
			if len(out) > 0 && !out[len(out)-1].Gap {
				out = append(out, mdBlock{Gap: true})
			}
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			flush()
			out = append(out, mdBlock{Bullet: true, Spans: parseInline(strings.TrimSpace(t[2:]))})
		case strings.HasPrefix(t, "#"):
			flush()
			out = append(out, mdBlock{Heading: true, Spans: parseInline(strings.TrimSpace(strings.TrimLeft(t, "#")))})
		default:
			para = append(para, t)
		}
	}
	flush()
	for len(out) > 0 && out[len(out)-1].Gap {
		out = out[:len(out)-1]
	}
	return out
}

func parseInline(s string) []mdSpan {
	var spans []mdSpan
	last := 0
	for _, m := range mdInlineRe.FindAllStringIndex(s, -1) {
		if m[0] > last {
			spans = append(spans, mdSpan{Text: s[last:m[0]]})
		}
		tok := s[m[0]:m[1]]
		switch {
		case strings.HasPrefix(tok, "**"):
			spans = append(spans, mdSpan{Text: tok[2 : len(tok)-2], Bold: true})
		case strings.HasPrefix(tok, "`"):
			spans = append(spans, mdSpan{Text: tok[1 : len(tok)-1], Code: true})
		default:
			spans = append(spans, mdSpan{Text: tok[1 : len(tok)-1], Italic: true})
		}
		last = m[1]
	}
	if last < len(s) {
		spans = append(spans, mdSpan{Text: s[last:]})
	}
	return spans
}
