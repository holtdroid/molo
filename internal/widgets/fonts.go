package widgets

import (
	"embed"
	"fmt"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/*.ttf
var fontFS embed.FS

type weight int

const (
	regular  weight = 400
	semibold weight = 600
	bold     weight = 700
)

type faceKey struct {
	w    weight
	size float64
}

type fontSet struct {
	fonts map[weight][2]*sfnt.Font
}

var fonts = sync.OnceValues(func() (*fontSet, error) {
	fs := &fontSet{fonts: map[weight][2]*sfnt.Font{}}
	for _, w := range []weight{regular, semibold, bold} {
		var pair [2]*sfnt.Font
		for i, script := range []string{"latin", "cyrillic"} {
			b, err := fontFS.ReadFile(fmt.Sprintf("fonts/onest-%s-%d.ttf", script, w))
			if err != nil {
				return nil, err
			}
			f, err := opentype.Parse(b)
			if err != nil {
				return nil, fmt.Errorf("onest %s %d: %w", script, w, err)
			}
			pair[i] = f
		}
		fs.fonts[w] = pair
	}
	return fs, nil
})

func (fs *fontSet) face(cache map[faceKey][2]font.Face, w weight, size float64) [2]font.Face {
	k := faceKey{w, size}
	if f, ok := cache[k]; ok {
		return f
	}
	var pair [2]font.Face
	for i, f := range fs.fonts[w] {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic(err)
		}
		pair[i] = face
	}
	cache[k] = pair
	return pair
}

type textStyle struct {
	w     weight
	size  float64
	color string
}

func (fs *fontSet) script(r rune) int {
	if i, err := fs.fonts[regular][0].GlyphIndex(nil, r); err == nil && i != 0 {
		return 0
	}
	if i, err := fs.fonts[regular][1].GlyphIndex(nil, r); err == nil && i != 0 {
		return 1
	}
	return 0
}

func (fs *fontSet) measure(pair [2]font.Face, s string) fixed.Int26_6 {
	var w fixed.Int26_6
	for _, r := range s {
		a, _ := pair[fs.script(r)].GlyphAdvance(r)
		w += a
	}
	return w
}
