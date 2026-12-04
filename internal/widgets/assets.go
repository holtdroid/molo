package widgets

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// CodeAsset is a code block drawn by the server, so that every client shows
// the same modules: an SVG, or the reason it can't be drawn.
type CodeAsset struct {
	SVG    string `json:"svg,omitempty"`
	Error  string `json:"error,omitempty"`
	Number string `json:"number,omitempty"`
}

// Codes draws the codes of a definition with its data, keyed by where they
// sit: "blocks.3", "blocks.2.1" (a row's child) or "code" on a wallet card.
func Codes(kind, id string, spec []byte, data Data) map[string]CodeAsset {
	out := map[string]CodeAsset{}
	doc, err := Parse(kind, id, spec)
	if err != nil {
		return out
	}
	r := &resolver{ctx: context.Background(), opts: Options{Data: data}}
	add := func(key string, cv *codeView) {
		a := CodeAsset{Error: cv.Err, Number: cv.Number}
		if cv.Matrix != nil {
			a.SVG = string(codeSVG(cv))
		}
		out[key] = a
	}
	switch d := doc.(type) {
	case *Widget:
		for i, b := range d.Blocks {
			if b.Code != nil {
				add("blocks."+strconv.Itoa(i), r.code(b.Code.Format, b.Code.Text, b.Code.ECLevel, b.Code.Version, b.Code.Caption, b.Code.Number))
			}
			if b.Row == nil {
				continue
			}
			for j, rb := range b.Row.Blocks {
				if rb.Code != nil {
					add("blocks."+strconv.Itoa(i)+"."+strconv.Itoa(j), r.code(rb.Code.Format, rb.Code.Text, rb.Code.ECLevel, rb.Code.Version, rb.Code.Caption, rb.Code.Number))
				}
			}
		}
	case *Wallet:
		if d.Code != nil {
			add("code", r.code(d.Code.Format, d.Code.Text, d.Code.ECLevel, d.Code.Version, "", nil))
		}
	}
	return out
}

// IconRefs lists the svg:<name> icons and app packages a definition and its
// data refer to.
func IconRefs(spec []byte, data Data) (svgs, apps []string) {
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if s, ok := x["icon"].(string); ok {
				if name, ok := strings.CutPrefix(s, "svg:"); ok && slugRe.MatchString(name) && !slices.Contains(svgs, name) {
					svgs = append(svgs, name)
				}
			}
			if s, ok := x["app"].(string); ok && packageRe.MatchString(s) && !slices.Contains(apps, s) {
				apps = append(apps, s)
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	var doc any
	_ = json.Unmarshal(spec, &doc)
	walk(doc)
	walk(map[string]any(data))
	slices.Sort(svgs)
	slices.Sort(apps)
	return svgs, apps
}

// IconSVG is a stored icon sanitized again, with its palette tokens left as
// currentColor and var(--accent|--ink|--muted) for the client to set.
func (s *Store) IconSVG(ctx context.Context, name string) (string, error) {
	b, err := s.SVGIcon(ctx, name)
	if err != nil {
		return "", err
	}
	clean, err := SanitizeSVG(b)
	if err != nil {
		return "", err
	}
	return string(clean.Bytes()), nil
}
