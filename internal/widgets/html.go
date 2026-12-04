package widgets

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
)

//go:embed templates/widgets.html.tmpl
var templateFS embed.FS

var (
	dataURLRe = regexp.MustCompile(`^data:image/png;base64,[A-Za-z0-9+/=]+$`)
	htmlTmpl  = template.Must(template.New("widgets").Funcs(template.FuncMap{
		"svg": func(s *SVG) template.HTML {
			return template.HTML(s.Render(htmlPalette)) //nolint:gosec
		},
		"svgOnAccent": func(s *SVG) template.HTML {
			return template.HTML(s.Render(onAccentPalette)) //nolint:gosec
		},
		"dataURL": func(s string) template.URL {
			if !dataURLRe.MatchString(s) {
				return ""
			}
			return template.URL(s) //nolint:gosec
		},
		"pct":      func(f float64) string { return strconv.FormatFloat(clamp01(f)*100, 'f', 1, 64) + "%" },
		"codeSVG":  codeSVG,
		"chartSVG": chartSVG,
		"legend": func(c *chartView) bool {
			for _, s := range c.Series {
				if s.Name != "" {
					return c.Kind != ChartSpark
				}
			}
			return false
		},
	}).ParseFS(templateFS, "templates/widgets.html.tmpl"))
)

func RenderWidgetHTML(ctx context.Context, w *Widget, opts Options) ([]byte, error) {
	if err := w.Validate(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := htmlTmpl.ExecuteTemplate(&b, "widget", newWidgetView(ctx, w, opts)); err != nil {
		return nil, fmt.Errorf("render widget: %w", err)
	}
	return b.Bytes(), nil
}

func RenderWalletHTML(ctx context.Context, c *Wallet, opts Options) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := htmlTmpl.ExecuteTemplate(&b, "wallet", newWalletView(ctx, c, opts)); err != nil {
		return nil, fmt.Errorf("render wallet card: %w", err)
	}
	return b.Bytes(), nil
}

func codeSVG(c *codeView) template.HTML {
	m := c.Matrix
	w, h := m.W+2*c.Quiet, m.H+2*c.Quiet
	var b strings.Builder
	if m.Linear {
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d 1" width="100%%" height="72" preserveAspectRatio="none" shape-rendering="crispEdges" role="img" aria-label="%s"><path fill="#000000" d="`, w, c.Format)
	} else {
		mod := max(2, 200/max(w, h))
		if c.Format == FormatPDF417 {
			mod = 2
		}
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges" role="img" aria-label="%s"><path fill="#000000" d="`, w, h, w*mod, h*mod, c.Format)
	}
	for y := range m.H {
		oy := y
		if !m.Linear {
			oy += c.Quiet
		}
		for x := 0; x < m.W; {
			if !m.At(x, y) {
				x++
				continue
			}
			run := 1
			for x+run < m.W && m.At(x+run, y) {
				run++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x+c.Quiet, oy, run, run)
			x += run
		}
	}
	b.WriteString(`"/></svg>`)
	return template.HTML(b.String()) //nolint:gosec
}

const (
	chartW     = 320.0
	chartH     = 96.0
	chartSpark = 32.0
)

func chartHeight(k ChartKind) float64 {
	if k == ChartSpark {
		return chartSpark
	}
	return chartH
}

func (c *chartView) y(v, h float64) float64 {
	return h - 2 - (v-c.Min)/(c.Max-c.Min)*(h-4)
}

func ff(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func chartSVG(c *chartView) template.HTML {
	h := chartHeight(c.Kind)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" preserveAspectRatio="none" aria-hidden="true">`, ff(chartW), ff(h))
	if c.Kind != ChartSpark {
		fmt.Fprintf(&b, `<line x1="0" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1" vector-effect="non-scaling-stroke"/>`, ff(h-0.5), ff(chartW), ff(h-0.5), colorBorder)
	}
	if c.Kind == ChartBar {
		for _, r := range c.bars(h) {
			fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s"/>`, ff(r.x), ff(r.y), ff(r.w), ff(r.h), r.color)
		}
	} else {
		for _, s := range c.Series {
			pts := c.line(s.Points, h)
			if len(pts) == 0 {
				continue
			}
			var p strings.Builder
			for i, pt := range pts {
				if i > 0 {
					p.WriteByte(' ')
				}
				p.WriteString(ff(pt[0]) + "," + ff(pt[1]))
			}
			fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`, p.String(), s.Color)
		}
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String()) //nolint:gosec
}

func (c *chartView) line(points []float64, h float64) [][2]float64 {
	var out [][2]float64
	n := len(points)
	for i, v := range points {
		x := chartW / 2
		if n > 1 {
			x = 2 + float64(i)/float64(n-1)*(chartW-4)
		}
		out = append(out, [2]float64{x, c.y(v, h)})
	}
	return out
}

type barRect struct {
	x, y, w, h float64
	color      string
}

func (c *chartView) bars(h float64) []barRect {
	if c.Count == 0 || len(c.Series) == 0 {
		return nil
	}
	slot := chartW / float64(c.Count)
	bw := slot * 0.7 / float64(len(c.Series))
	base := c.y(max(c.Min, min(0, c.Max)), h)
	var out []barRect
	for si, s := range c.Series {
		for i, v := range s.Points {
			x := float64(i)*slot + slot*0.15 + float64(si)*bw
			y := c.y(v, h)
			top, bottom := min(y, base), max(y, base)
			out = append(out, barRect{x: x, y: top, w: bw, h: max(bottom-top, 1), color: s.Color})
		}
	}
	return out
}
