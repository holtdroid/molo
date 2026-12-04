package widgets

import (
	"strings"
	"testing"
)

func TestSanitizeSVGAccepts(t *testing.T) {
	src := `<?xml version="1.0"?>
<!-- comment -->
<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0,0,24,24">
  <g transform="translate(1 1) rotate(45, 12, 12)" opacity="0.8">
    <circle cx="12" cy="12" r="4" fill="var(--accent)"/>
    <rect x="2" y="2" width="4" height="4" rx="1" fill="--muted"/>
    <line x1="0" y1="0" x2="24" y2="24" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
    <polyline points="1,1 2,2 3,1" fill="none" stroke="var(--ink)"/>
    <polygon points="1 1 5 1 3 4"/>
    <ellipse cx="12" cy="12" rx="3" ry="2"/>
    <path d="M3 7l9-4 9 4v10l-9 4-9-4z" stroke-linejoin="round"/>
  </g>
</svg>`
	s, err := SanitizeSVG([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out := string(s.Bytes())
	want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g transform="translate(1 1) rotate(45, 12, 12)" opacity="0.8"><circle cx="12" cy="12" r="4" fill="var(--accent)"/><rect x="2" y="2" width="4" height="4" rx="1" fill="var(--muted)"/><line x1="0" y1="0" x2="24" y2="24" stroke="currentColor" stroke-width="2" stroke-linecap="round"/><polyline points="1 1 2 2 3 1" fill="none" stroke="var(--ink)"/><polygon points="1 1 5 1 3 4"/><ellipse cx="12" cy="12" rx="3" ry="2"/><path d="M3 7l9-4 9 4v10l-9 4-9-4z" stroke-linejoin="round"/></g></svg>`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	again, err := SanitizeSVG(s.Bytes())
	if err != nil || string(again.Bytes()) != out {
		t.Fatalf("sanitizing the output again changed it: %v", err)
	}
	colored := string(s.Render(Palette{Current: "#000000", Accent: "#3B4FD8"}))
	if !strings.Contains(colored, `fill="#3B4FD8"`) || !strings.Contains(colored, `stroke="#000000"`) || !strings.Contains(colored, `fill="var(--muted)"`) {
		t.Fatalf("palette not applied: %s", colored)
	}
}

func TestSanitizeSVGRejects(t *testing.T) {
	const open = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`
	huge := "M0 0" + strings.Repeat("l1 1", 600)
	many := strings.Repeat(`<circle cx="1" cy="1" r="1"/>`, 70)
	deep := strings.Repeat("<g>", 9) + strings.Repeat("</g>", 9)
	cases := map[string]string{
		"script":             open + `<script>alert(1)</script></svg>`,
		"attr out of range":  open + `<circle cx="1" cy="1" r="9999"/></svg>`,
		"foreignObject":      open + `<foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject></svg>`,
		"xlink href":         `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 24 24"><use xlink:href="#a"/></svg>`,
		"prefixed attr":      open + `<path xlink:href="javascript:alert(1)" d="M0 0"/></svg>`,
		"href":               open + `<path href="https://example.dev/x" d="M0 0"/></svg>`,
		"use":                open + `<use href="#a"/></svg>`,
		"image":              open + `<image href="data:image/png;base64,AAAA"/></svg>`,
		"a":                  open + `<a href="javascript:alert(1)"><path d="M0 0"/></a></svg>`,
		"onload":             `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" onload="alert(1)"/>`,
		"onclick upper":      open + `<path d="M0 0" ONCLICK="alert(1)"/></svg>`,
		"style attr":         open + `<path d="M0 0" style="fill:url(https://example.dev/x)"/></svg>`,
		"style element":      open + `<style>path{fill:url(#x)}</style></svg>`,
		"css url fill":       open + `<path d="M0 0" fill="url(https://example.dev/x)"/></svg>`,
		"url fill local":     open + `<path d="M0 0" fill="url(#grad)"/></svg>`,
		"javascript in d":    open + `<path d="javascript:alert(1)"/></svg>`,
		"hex color":          open + `<path d="M0 0" fill="#ff0000"/></svg>`,
		"gradient":           open + `<linearGradient id="g"/></svg>`,
		"filter":             open + `<filter id="f"/></svg>`,
		"text":               open + `<text>hello</text></svg>`,
		"char data":          open + `hello</svg>`,
		"doctype entity":     `<!DOCTYPE svg [<!ENTITY x "<script>alert(1)</script>">]>` + open + `&x;</svg>`,
		"external entity":    `<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]>` + open + `</svg>`,
		"undefined entity":   open + `<path d="M0 0" fill="&nbsp;"/></svg>`,
		"numeric entity js":  open + `<path d="&#106;avascript:alert(1)"/></svg>`,
		"entity in paint":    open + `<path d="M0 0" fill="u&#114;l(#x)"/></svg>`,
		"processing instr":   open + `<?xml-stylesheet href="x.css"?></svg>`,
		"wrong viewBox":      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 1000"/>`,
		"no viewBox":         `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"viewBox on child":   open + `<g viewBox="0 0 24 24"/></svg>`,
		"wrong namespace":    `<svg xmlns="http://www.w3.org/1999/xhtml" viewBox="0 0 24 24"/>`,
		"nested svg":         open + `<svg viewBox="0 0 24 24"/></svg>`,
		"root not svg":       `<g/>`,
		"two roots":          open + `</svg><svg viewBox="0 0 24 24"/>`,
		"huge path":          open + `<path d="` + huge + `"/></svg>`,
		"too many elements":  open + many + `</svg>`,
		"too deep":           open + deep + `</svg>`,
		"too big":            open + strings.Repeat(" ", MaxSVGBytes) + `</svg>`,
		"huge coordinate":    open + `<circle cx="1e9" cy="1" r="1"/></svg>`,
		"huge path number":   open + `<path d="M0 0L99999 1"/></svg>`,
		"negative radius":    open + `<circle cx="1" cy="1" r="-1"/></svg>`,
		"opacity range":      open + `<g opacity="2"/></svg>`,
		"bad transform":      open + `<g transform="url(#x)"/></svg>`,
		"child in path":      open + `<path d="M0 0"><circle r="1"/></path></svg>`,
		"duplicate attr":     open + `<path d="M0 0" d="M1 1"/></svg>`,
		"unclosed":           open + `<g>`,
		"cdata script":       open + `<![CDATA[<script>alert(1)</script>]]></svg>`,
		"empty":              ``,
		"odd points":         open + `<polygon points="1 2 3"/></svg>`,
		"path not starting":  open + `<path d="L1 1"/></svg>`,
		"id attr":            open + `<path id="a" d="M0 0"/></svg>`,
		"class attr":         open + `<path class="a" d="M0 0"/></svg>`,
		"xml:base":           open + `<g xml:base="https://example.dev/"/></svg>`,
		"xmlns redeclared":   open + `<g xmlns="http://www.w3.org/1999/xhtml"/></svg>`,
		"mask":               open + `<mask id="m"/></svg>`,
		"animate":            open + `<animate attributeName="href" to="javascript:alert(1)"/></svg>`,
		"set":                open + `<set attributeName="onmouseover" to="alert(1)"/></svg>`,
		"stroke linecap bad": open + `<path d="M0 0" stroke-linecap="url(#x)"/></svg>`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if s, err := SanitizeSVG([]byte(src)); err == nil {
				t.Fatalf("accepted: %s", s.Bytes())
			}
		})
	}
}
