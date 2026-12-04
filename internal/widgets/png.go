package widgets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

const (
	BaseWidth    = 360
	MaxPNGHeight = 2400
	pad          = 16.0
	gap          = 12.0
	kappa        = 0.5522847498
)

type painter struct {
	img   *image.RGBA
	s     float64
	fs    *fontSet
	facec map[faceKey][2]font.Face
}

func newPainter(width int) (*painter, error) {
	if width == 0 {
		width = BaseWidth
	}
	if width != BaseWidth && width != 2*BaseWidth {
		return nil, fmt.Errorf("png width is %d or %d, got %d", BaseWidth, 2*BaseWidth, width)
	}
	fs, err := fonts()
	if err != nil {
		return nil, err
	}
	return &painter{s: float64(width) / BaseWidth, fs: fs, facec: map[faceKey][2]font.Face{}}, nil
}

func (p *painter) begin(h float64) {
	p.img = image.NewRGBA(image.Rect(0, 0, int(math.Round(BaseWidth*p.s)), int(math.Ceil(h*p.s))))
}

func (p *painter) encode() ([]byte, error) {
	var b bytes.Buffer
	if err := png.Encode(&b, p.img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func parseHex(s string) color.RGBA {
	var c color.RGBA
	c.A = 0xff
	if len(s) == 7 && s[0] == '#' {
		_, _ = fmt.Sscanf(s[1:], "%02x%02x%02x", &c.R, &c.G, &c.B)
	}
	return c
}

func (p *painter) fill(minX, minY, maxX, maxY float64, col string, path func(z *vector.Rasterizer, ox, oy float64)) {
	if p.img == nil {
		return
	}
	x0, y0 := int(math.Floor(minX*p.s)), int(math.Floor(minY*p.s))
	x1, y1 := int(math.Ceil(maxX*p.s)), int(math.Ceil(maxY*p.s))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	r := image.Rect(x0, y0, x1, y1).Intersect(p.img.Bounds())
	if r.Empty() {
		return
	}
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	path(z, float64(r.Min.X), float64(r.Min.Y))
	z.Draw(p.img, r, image.NewUniform(parseHex(col)), image.Point{})
}

func (p *painter) roundRect(x, y, w, h, r float64, col string) {
	r = min(r, w/2, h/2)
	p.fill(x, y, x+w, y+h, col, func(z *vector.Rasterizer, ox, oy float64) {
		pt := func(px, py float64) (float32, float32) { return float32(px*p.s - ox), float32(py*p.s - oy) }
		k := r * kappa
		z.MoveTo(pt(x+r, y))
		z.LineTo(pt(x+w-r, y))
		z.CubeTo(fl6(pt, x+w-r+k, y, x+w, y+r-k, x+w, y+r))
		z.LineTo(pt(x+w, y+h-r))
		z.CubeTo(fl6(pt, x+w, y+h-r+k, x+w-r+k, y+h, x+w-r, y+h))
		z.LineTo(pt(x+r, y+h))
		z.CubeTo(fl6(pt, x+r-k, y+h, x, y+h-r+k, x, y+h-r))
		z.LineTo(pt(x, y+r))
		z.CubeTo(fl6(pt, x, y+r-k, x+r-k, y, x+r, y))
		z.ClosePath()
	})
}

func fl6(pt func(float64, float64) (float32, float32), a, b, c, d, e, f float64) (float32, float32, float32, float32, float32, float32) {
	x1, y1 := pt(a, b)
	x2, y2 := pt(c, d)
	x3, y3 := pt(e, f)
	return x1, y1, x2, y2, x3, y3
}

func (p *painter) circle(cx, cy, r float64, col string) {
	p.roundRect(cx-r, cy-r, 2*r, 2*r, r, col)
}

func (p *painter) segment(x1, y1, x2, y2, width float64, col string) {
	dx, dy := x2-x1, y2-y1
	l := math.Hypot(dx, dy)
	if l == 0 {
		return
	}
	nx, ny := -dy/l*width/2, dx/l*width/2
	p.fill(min(x1, x2)-width, min(y1, y2)-width, max(x1, x2)+width, max(y1, y2)+width, col, func(z *vector.Rasterizer, ox, oy float64) {
		pt := func(px, py float64) (float32, float32) { return float32(px*p.s - ox), float32(py*p.s - oy) }
		z.MoveTo(pt(x1+nx, y1+ny))
		z.LineTo(pt(x2+nx, y2+ny))
		z.LineTo(pt(x2-nx, y2-ny))
		z.LineTo(pt(x1-nx, y1-ny))
		z.ClosePath()
	})
}

func (p *painter) polyline(pts [][2]float64, width float64, col string) {
	for i := range pts {
		p.circle(pts[i][0], pts[i][1], width/2, col)
		if i > 0 {
			p.segment(pts[i-1][0], pts[i-1][1], pts[i][0], pts[i][1], width, col)
		}
	}
}

type run struct {
	text string
	st   textStyle
}

func (p *painter) faces(st textStyle) [2]font.Face { return p.fs.face(p.facec, st.w, st.size*p.s) }

func (p *painter) width(st textStyle, s string) float64 {
	return float64(p.fs.measure(p.faces(st), s)) / 64 / p.s
}

func (p *painter) drawText(x, y, lh float64, st textStyle, s string) {
	if p.img == nil || s == "" {
		return
	}
	pair := p.faces(st)
	m := pair[0].Metrics()
	asc, desc := float64(m.Ascent)/64/p.s, float64(m.Descent)/64/p.s
	base := y + (lh-(asc+desc))/2 + asc
	d := font.Drawer{Dst: p.img, Src: image.NewUniform(parseHex(st.color)), Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(x * p.s * 64)), Y: fixed.Int26_6(math.Round(base * p.s * 64))}}
	for _, r := range s {
		d.Face = pair[p.fs.script(r)]
		d.DrawString(string(r))
	}
}

func (p *painter) ellipsize(st textStyle, s string, w float64) string {
	if p.width(st, s) <= w {
		return s
	}
	r := []rune(s)
	return string(r[:p.fit(st, r, w-p.width(st, "…"))]) + "…"
}

func (p *painter) fit(st textStyle, r []rune, w float64) int {
	pair := p.faces(st)
	limit := fixed.Int26_6(math.Floor(w * p.s * 64))
	var acc fixed.Int26_6
	for i, c := range r {
		a, _ := pair[p.fs.script(c)].GlyphAdvance(c)
		if acc+a > limit {
			return i
		}
		acc += a
	}
	return len(r)
}

func (p *painter) layout(runs []run, w float64) [][]run {
	var lines [][]run
	var line []run
	x := 0.0
	push := func(t string, st textStyle) {
		if n := len(line); n > 0 && line[n-1].st == st {
			line[n-1].text += t
		} else {
			line = append(line, run{t, st})
		}
	}
	newline := func() {
		if len(line) > 0 {
			lines = append(lines, line)
		}
		line, x = nil, 0
	}
	for _, rn := range runs {
		for _, tok := range splitWords(rn.text) {
			tw := p.width(rn.st, strings.TrimRight(tok, " "))
			if x > 0 && x+tw > w {
				newline()
				tok = strings.TrimLeft(tok, " ")
				tw = p.width(rn.st, strings.TrimRight(tok, " "))
			}
			for tw > w && tok != "" {
				r := []rune(tok)
				n := max(1, p.fit(rn.st, r, w-x))
				push(string(r[:n]), rn.st)
				newline()
				tok = string(r[n:])
				tw = p.width(rn.st, strings.TrimRight(tok, " "))
			}
			if tok == "" {
				continue
			}
			push(tok, rn.st)
			x += p.width(rn.st, tok)
		}
	}
	newline()
	return lines
}

func splitWords(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' && (i+1 == len(s) || s[i+1] != ' ') {
			out = append(out, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func (p *painter) paragraph(x, y, w, lh float64, runs []run) float64 {
	lines := p.layout(runs, w)
	for i, l := range lines {
		cx := x
		for _, r := range l {
			p.drawText(cx, y+float64(i)*lh, lh, r.st, r.text)
			cx += p.width(r.st, r.text)
		}
	}
	return float64(len(lines)) * lh
}

func (p *painter) plain(x, y, w, lh float64, st textStyle, s string) float64 {
	if s == "" {
		return 0
	}
	return p.paragraph(x, y, w, lh, []run{{s, st}})
}

var (
	stBody     = textStyle{regular, 15, colorInk}
	stMeta     = textStyle{regular, 13, colorMuted}
	stTitle    = textStyle{semibold, 17, colorInk}
	stBig      = textStyle{bold, 28, colorInk}
	stStrong   = textStyle{semibold, 15, colorInk}
	stOnAccent = textStyle{semibold, 15, colorOnAccent}
)

func (p *painter) icon(ic *iconView, x, y, size, radius float64) {
	p.iconWith(ic, x, y, size, radius, lightPalette)
}

func (p *painter) iconWith(ic *iconView, x, y, size, radius float64, pal Palette) {
	if ic == nil {
		p.roundRect(x, y, size, size, radius, colorSurface2)
		return
	}
	if p.img == nil {
		return
	}
	px := int(math.Round(size * p.s))
	at := image.Pt(int(math.Round(x*p.s)), int(math.Round(y*p.s)))
	dst := image.Rectangle{Min: at, Max: at.Add(image.Pt(px, px))}
	if ic.SVG != nil {
		tile := image.NewRGBA(image.Rect(0, 0, px, px))
		svgIcon, err := oksvg.ReadIconStream(bytes.NewReader(ic.SVG.Render(pal)))
		if err != nil {
			p.roundRect(x, y, size, size, radius, colorSurface2)
			return
		}
		svgIcon.SetTarget(0, 0, float64(px), float64(px))
		scanner := rasterx.NewScannerGV(px, px, tile, tile.Bounds())
		svgIcon.Draw(rasterx.NewDasher(px, px, scanner), 1)
		draw.Draw(p.img, dst, tile, image.Point{}, draw.Over)
		return
	}
	tile := image.NewRGBA(image.Rect(0, 0, px, px))
	draw.ApproxBiLinear.Scale(tile, tile.Bounds(), ic.img, ic.img.Bounds(), draw.Src, nil)
	mask := image.NewAlpha(tile.Bounds())
	mp := &painter{s: p.s, fs: p.fs, facec: p.facec}
	mp.img = image.NewRGBA(tile.Bounds())
	mp.roundRect(0, 0, size, size, radius, "#FFFFFF")
	draw.Draw(mask, mask.Bounds(), mp.img, image.Point{}, draw.Src)
	draw.DrawMask(p.img, dst, tile, image.Point{}, mask, image.Point{}, draw.Over)
}

func (p *painter) bar(x, y, w, frac float64, col string) {
	p.roundRect(x, y, w, 8, 4, colorSurface2)
	if frac > 0 {
		p.roundRect(x, y, max(8, w*frac), 8, 4, col)
	}
}

func spansToRuns(spans []mdSpan, base textStyle) []run {
	out := make([]run, 0, len(spans))
	for _, s := range spans {
		st := base
		if s.Bold {
			st.w = semibold
		}
		out = append(out, run{s.Text, st})
	}
	return out
}

func (p *painter) code(c *codeView, x, y, w float64, inverse bool) float64 {
	h := 0.0
	if c.Matrix == nil {
		p.roundRect(x, y, w, 36, 12, colorDangerBg)
		p.drawText(x+12, y, 36, textStyle{regular, 13, colorDanger}, c.Err)
		h = 36
	} else {
		m := c.Matrix
		tw := m.W + 2*c.Quiet
		th := m.H + 2*c.Quiet
		var boxW, boxH float64
		if m.Linear {
			boxW, boxH = w, 72
		} else {
			side := min(w, 200)
			if c.Format == FormatPDF417 {
				side = w
			}
			boxW = side
			boxH = side * float64(th) / float64(tw)
		}
		mod := math.Floor(boxW * p.s / float64(tw))
		if mod >= 1 {
			boxW = mod * float64(tw) / p.s
			if !m.Linear {
				boxH = mod * float64(th) / p.s
			}
		} else {
			mod = boxW * p.s / float64(tw)
		}
		bx := x + (w-boxW)/2
		p.roundRect(bx, y, boxW, boxH, 0, "#FFFFFF")
		if p.img != nil {
			p.modules(c, bx, y, boxH, mod)
		}
		h = boxH
	}
	numSt, capSt := stStrong, stMeta
	if inverse {
		numSt.color, capSt.color = colorInk, colorMuted
	}
	if c.Number != "" {
		h += 6
		nw := min(p.width(numSt, c.Number), w)
		p.drawText(x+(w-nw)/2, y+h, 21, numSt, p.ellipsize(numSt, c.Number, w))
		h += 21
	}
	if c.Caption != "" {
		h += 6
		cw := min(p.width(capSt, c.Caption), w)
		p.drawText(x+(w-cw)/2, y+h, 18, capSt, p.ellipsize(capSt, c.Caption, w))
		h += 18
	}
	return h
}

func (p *painter) modules(c *codeView, bx, by, boxH, mod float64) {
	m := c.Matrix
	ox, oy := bx*p.s, by*p.s
	black := image.NewUniform(color.RGBA{0, 0, 0, 0xff})
	rowH := mod
	if m.Linear {
		rowH = boxH * p.s
	}
	integral := mod == math.Floor(mod)
	var z *vector.Rasterizer
	if !integral {
		z = vector.NewRasterizer(p.img.Bounds().Dx(), p.img.Bounds().Dy())
	}
	for y := range m.H {
		yy := oy
		if !m.Linear {
			yy += float64(y+c.Quiet) * mod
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
			x0 := ox + float64(x+c.Quiet)*mod
			x1 := x0 + float64(run)*mod
			if integral {
				r := image.Rect(int(math.Round(x0)), int(math.Round(yy)), int(math.Round(x1)), int(math.Round(yy+rowH)))
				draw.Draw(p.img, r, black, image.Point{}, draw.Src)
			} else {
				z.MoveTo(float32(x0), float32(yy))
				z.LineTo(float32(x1), float32(yy))
				z.LineTo(float32(x1), float32(yy+rowH))
				z.LineTo(float32(x0), float32(yy+rowH))
				z.ClosePath()
			}
			x += run
		}
	}
	if z != nil {
		z.Draw(p.img, p.img.Bounds(), black, image.Point{})
	}
}

func (p *painter) chart(c *chartView, x, y, w float64) float64 {
	h := chartHeight(c.Kind)
	sx := w / chartW
	if c.Kind != ChartSpark {
		p.roundRect(x, y+h-1, w, 1, 0, colorBorder)
	}
	if c.Kind == ChartBar {
		for _, r := range c.bars(h) {
			p.roundRect(x+r.x*sx, y+r.y, r.w*sx, r.h, 2, r.color)
		}
	} else {
		for _, s := range c.Series {
			pts := c.line(s.Points, h)
			for i := range pts {
				pts[i][0] = x + pts[i][0]*sx
				pts[i][1] += y
			}
			p.polyline(pts, 2, s.Color)
		}
	}
	named := false
	for _, s := range c.Series {
		named = named || s.Name != ""
	}
	if !named || c.Kind == ChartSpark {
		return h
	}
	lx := x
	for _, s := range c.Series {
		p.circle(lx+4, y+h+4+9, 4, s.Color)
		p.drawText(lx+12, y+h+4, 18, stMeta, s.Name)
		lx += 12 + p.width(stMeta, s.Name) + 12
	}
	return h + 4 + 18
}

func (p *painter) block(b *blockView, x, y, w float64) float64 {
	switch b.Type {
	case "text":
		st := stBody
		st.color = toneColor(b.Text.Tone)
		h := 0.0
		for _, l := range b.Text.Lines {
			switch {
			case l.Gap:
				h += 8
			case l.Bullet:
				p.drawText(x+2, y+h, 21, st, "•")
				h += p.paragraph(x+16, y+h, w-16, 21, spansToRuns(l.Spans, st))
			case l.Heading:
				hs := st
				hs.w = semibold
				h += p.paragraph(x, y+h, w, 21, spansToRuns(l.Spans, hs))
			default:
				h += p.paragraph(x, y+h, w, 21, spansToRuns(l.Spans, st))
			}
		}
		return h
	case "stat":
		s := b.Stat
		p.drawText(x, y, 18, stMeta, p.ellipsize(stMeta, s.Label, w))
		unitW := 0.0
		if s.Unit != "" {
			unitW = 4 + p.width(textStyle{regular, 15, colorMuted}, s.Unit)
		}
		val := p.ellipsize(stBig, s.Value, max(w-unitW, 20))
		p.drawText(x, y+18, 34, stBig, val)
		if s.Unit != "" {
			vw := p.width(stBig, val)
			p.drawText(x+vw+4, y+18+6.5, 34-6.5, textStyle{regular, 15, colorMuted}, s.Unit)
		}
		h := 18 + 34.0
		if s.Delta != "" {
			p.drawText(x, y+h, 18, textStyle{regular, 13, toneColor(s.DeltaTone)}, p.ellipsize(stMeta, s.Delta, w))
			h += 18
		}
		return h
	case "progress":
		pr := b.Progress
		tw := p.width(stMeta, pr.Text)
		p.drawText(x, y, 21, stBody, p.ellipsize(stBody, pr.Label, w-tw-8))
		p.drawText(x+w-tw, y, 21, stMeta, pr.Text)
		p.bar(x, y+27, w, pr.Frac, colorAccent)
		return 35
	case "tier":
		t := b.Tier
		pillSt := textStyle{semibold, 15, colorAccent}
		name := p.ellipsize(pillSt, t.Name, w-24)
		pw := p.width(pillSt, name) + 24
		p.roundRect(x, y, pw, 28, 14, colorAccentBg)
		p.drawText(x+12, y, 28, pillSt, name)
		if t.Next != "" && pw+8 < w {
			p.drawText(x+pw+8, y, 28, stMeta, p.ellipsize(stMeta, "Next: "+t.Next, w-pw-8))
		}
		if t.HasFrac {
			p.bar(x, y+36, w, t.Frac, colorAccent)
			return 44
		}
		return 28
	case "list":
		h := 0.0
		for i, it := range b.List {
			rowH := 44.0
			if it.Subtitle != "" {
				rowH = 52
			}
			if i > 0 {
				p.roundRect(x, y+h, w, 1, 0, colorBorder)
			}
			tx := x
			if it.Icon != nil {
				p.icon(it.Icon, x, y+h+(rowH-24)/2, 24, 6)
				tx += 36
			}
			trW := 0.0
			if it.Trailing != "" {
				trW = p.width(stStrong, it.Trailing)
				p.drawText(x+w-trW, y+h, rowH, stStrong, it.Trailing)
				trW += 12
			}
			avail := max(w-(tx-x)-trW, 20)
			if it.Subtitle != "" {
				p.drawText(tx, y+h+5, 21, stBody, p.ellipsize(stBody, it.Title, avail))
				p.drawText(tx, y+h+26, 18, stMeta, p.ellipsize(stMeta, it.Subtitle, avail))
			} else {
				p.drawText(tx, y+h, rowH, stBody, p.ellipsize(stBody, it.Title, avail))
			}
			h += rowH
		}
		return h
	case "chart":
		return p.chart(b.Chart, x, y, w)
	case "code":
		return p.code(b.Code, x, y, w, false)
	case "image":
		p.icon(b.Image, x, y, 48, 12)
		return 48
	case "button":
		p.roundRect(x, y, w, 44, 12, colorAccent)
		label := p.ellipsize(stOnAccent, b.Button.Label, w-24)
		lw := p.width(stOnAccent, label)
		p.drawText(x+(w-lw)/2, y, 44, stOnAccent, label)
		return 44
	case "row":
		n := float64(len(b.Row))
		if n == 0 {
			return 0
		}
		cw := (w - gap*(n-1)) / n
		h := 0.0
		for i := range b.Row {
			h = max(h, p.block(&b.Row[i], x+float64(i)*(cw+gap), y, cw))
		}
		return h
	case "divider":
		p.roundRect(x, y, w, 1, 0, colorBorder)
		return 1
	case "updated":
		return p.plain(x, y, w, 18, stMeta, b.Updated)
	}
	return 0
}

func (p *painter) header(v *widgetView, x, y, w float64) float64 {
	tx := x
	if v.Icon != nil {
		p.icon(v.Icon, x, y, 24, 6)
		tx += 36
	}
	h := p.plain(tx, y, w-(tx-x), 22, stTitle, v.Title)
	if v.Description != "" {
		h += 2 + p.plain(tx, y+h+2, w-(tx-x), 18, stMeta, v.Description)
	}
	if v.Icon != nil {
		h = max(h, 24)
	}
	return h
}

func (p *painter) widget(v *widgetView) float64 {
	w := BaseWidth - 2*pad
	total := pad
	if p.img != nil {
		p.roundRect(0, 0, BaseWidth, float64(p.img.Bounds().Dy())/p.s, 16, colorBorder)
		p.roundRect(1, 1, BaseWidth-2, float64(p.img.Bounds().Dy())/p.s-2, 15, colorSurface)
	}
	total += p.header(v, pad, total, w)
	for i := range v.Blocks {
		total += gap
		total += p.block(&v.Blocks[i], pad, total, w)
	}
	return total + pad
}

func (p *painter) wallet(v *walletView) float64 {
	w := BaseWidth - 2*pad
	cardH := p.dry(func() float64 { return p.walletCard(v, w) })
	if p.img != nil {
		p.roundRect(0, 0, BaseWidth, cardH, 16, colorAccent)
		p.walletCard(v, w)
	}
	total := cardH
	for i, a := range v.Actions {
		if i == 0 {
			total += gap
		} else {
			total += 8
		}
		p.roundRect(0, total, BaseWidth, 44, 12, colorAccentBg)
		st := textStyle{semibold, 15, colorAccent}
		label := p.ellipsize(st, a, BaseWidth-24)
		p.drawText((BaseWidth-p.width(st, label))/2, total, 44, st, label)
		total += 44
	}
	return total
}

func (p *painter) walletCard(v *walletView, w float64) float64 {
	white := textStyle{semibold, 17, colorOnAccent}
	soft := textStyle{regular, 13, colorAccentBg}
	y := pad
	tx := pad
	if v.Icon != nil {
		p.iconWith(v.Icon, pad, y, 24, 6, onAccentPalette)
		tx += 36
	}
	y += max(p.plain(tx, y, w-(tx-pad), 22, white, v.Program), 24)
	if v.Balance != "" {
		y += gap
		p.drawText(pad, y, 18, soft, "Balance")
		big := textStyle{bold, 28, colorOnAccent}
		p.drawText(pad, y+18, 34, big, p.ellipsize(big, v.Balance, w))
		y += 52
	}
	if v.Tier != "" || len(v.Fields) > 0 {
		y += gap
		rowH := 0.0
		if v.Tier != "" {
			st := textStyle{semibold, 15, colorAccent}
			name := p.ellipsize(st, v.Tier, w-24)
			pw := p.width(st, name) + 24
			p.roundRect(pad, y, pw, 28, 14, colorSurface)
			p.drawText(pad+12, y, 28, st, name)
			rowH = 28
		}
		if len(v.Fields) > 0 {
			if rowH > 0 {
				y += rowH + gap
			}
			colW := (w - gap) / 2
			for i, f := range v.Fields {
				cx := pad + float64(i%2)*(colW+gap)
				cy := y + float64(i/2)*(18+21+8)
				p.drawText(cx, cy, 18, soft, p.ellipsize(soft, f.Label, colW))
				val := textStyle{regular, 15, colorOnAccent}
				p.drawText(cx, cy+18, 21, val, p.ellipsize(val, f.Value, colW))
			}
			rows := (len(v.Fields) + 1) / 2
			rowH = float64(rows)*(18+21) + float64(rows-1)*8
		}
		y += rowH
	}
	if v.Code != nil {
		y += gap
		inner := p.dry(func() float64 { return p.code(v.Code, 0, 0, w-24, true) })
		p.roundRect(pad, y, w, inner+24, 12, colorSurface)
		p.code(v.Code, pad+12, y+12, w-24, true)
		y += inner + 24
	}
	if v.Number != "" {
		y += gap
		st := textStyle{semibold, 15, colorOnAccent}
		y += p.plain(pad, y, w, 21, st, v.Number)
	}
	return y + pad
}

func (p *painter) dry(f func() float64) float64 {
	img := p.img
	p.img = nil
	defer func() { p.img = img }()
	return f()
}

func renderPNG(width int, measure func(*painter) float64) ([]byte, error) {
	p, err := newPainter(width)
	if err != nil {
		return nil, err
	}
	h := min(measure(p), MaxPNGHeight)
	if h <= 0 {
		return nil, errors.New("nothing to render")
	}
	p.begin(h)
	measure(p)
	return p.encode()
}

func RenderWidgetPNG(ctx context.Context, w *Widget, opts Options) ([]byte, error) {
	if err := w.Validate(); err != nil {
		return nil, err
	}
	v := newWidgetView(ctx, w, opts)
	return renderPNG(opts.Width, func(p *painter) float64 { return p.widget(v) })
}

func RenderWalletPNG(ctx context.Context, c *Wallet, opts Options) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	v := newWalletView(ctx, c, opts)
	return renderPNG(opts.Width, func(p *painter) float64 { return p.wallet(v) })
}
