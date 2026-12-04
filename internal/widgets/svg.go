package widgets

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxSVGBytes    = 4096
	MaxSVGElements = 64
	MaxSVGDepth    = 8
	MaxPathData    = 2048
	MaxSVGPoints   = 1024
	svgNS          = "http://www.w3.org/2000/svg"
)

var (
	svgElements = []string{"svg", "g", "path", "circle", "rect", "line", "polyline", "polygon", "ellipse"}
	svgAttrs    = map[string]func(string) (string, error){
		"d":               checkPath,
		"cx":              checkNumber(false),
		"cy":              checkNumber(false),
		"r":               checkNumber(true),
		"x":               checkNumber(false),
		"y":               checkNumber(false),
		"x1":              checkNumber(false),
		"y1":              checkNumber(false),
		"x2":              checkNumber(false),
		"y2":              checkNumber(false),
		"width":           checkNumber(true),
		"height":          checkNumber(true),
		"rx":              checkNumber(true),
		"ry":              checkNumber(true),
		"points":          checkPoints,
		"transform":       checkTransform,
		"fill":            checkPaint,
		"stroke":          checkPaint,
		"stroke-width":    checkNumber(true),
		"stroke-linecap":  checkEnum("butt", "round", "square"),
		"stroke-linejoin": checkEnum("miter", "round", "bevel"),
		"opacity":         checkOpacity,
	}
	numRe       = regexp.MustCompile(`^[-+]?(?:\d{1,4}(?:\.\d{1,6})?|\.\d{1,6})$`)
	numInRe     = regexp.MustCompile(`[-+]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][-+]?\d+)?`)
	pathRe      = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZz0-9eE.,+\- \t\r\n]*$`)
	pointsRe    = regexp.MustCompile(`^[0-9eE.,+\- \t\r\n]*$`)
	transformRe = regexp.MustCompile(`^(?:\s*(?:matrix|translate|scale|rotate|skewX|skewY)\(\s*[-+]?[0-9.]+(?:\s*[,\s]\s*[-+]?[0-9.]+){0,5}\s*\)\s*,?)+\s*$`)
	paints      = map[string]string{
		"currentColor":  "currentColor",
		"none":          "none",
		"var(--accent)": "var(--accent)",
		"var(--ink)":    "var(--ink)",
		"var(--muted)":  "var(--muted)",
		"--accent":      "var(--accent)",
		"--ink":         "var(--ink)",
		"--muted":       "var(--muted)",
		"currentcolor":  "currentColor",
	}
)

type SVG struct {
	root *svgNode
}

type svgNode struct {
	name     string
	attrs    [][2]string
	children []*svgNode
}

func SanitizeSVG(src []byte) (*SVG, error) {
	if len(src) > MaxSVGBytes {
		return nil, fmt.Errorf("svg is %d bytes, the limit is %d", len(src), MaxSVGBytes)
	}
	d := xml.NewDecoder(bytes.NewReader(src))
	d.Strict = true
	var (
		stack []*svgNode
		root  *svgNode
		count int
	)
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if root != nil && len(stack) == 0 {
				return nil, errors.New("svg: content after the root element")
			}
			n, err := sanitizeElement(t, root == nil)
			if err != nil {
				return nil, err
			}
			count++
			if count > MaxSVGElements {
				return nil, fmt.Errorf("svg has more than %d elements", MaxSVGElements)
			}
			if len(stack) >= MaxSVGDepth {
				return nil, fmt.Errorf("svg nests deeper than %d", MaxSVGDepth)
			}
			if root == nil {
				root = n
			} else {
				p := stack[len(stack)-1]
				if p.name != "svg" && p.name != "g" {
					return nil, fmt.Errorf("svg: <%s> cannot contain <%s>", p.name, n.name)
				}
				p.children = append(p.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("svg: unbalanced end tag")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(bytes.TrimSpace(t)) > 0 {
				return nil, errors.New("svg: text content is not allowed")
			}
		case xml.Comment:
		case xml.ProcInst:
			if t.Target != "xml" || root != nil {
				return nil, fmt.Errorf("svg: processing instruction <?%s?> is not allowed", t.Target)
			}
		case xml.Directive:
			return nil, errors.New("svg: DOCTYPE and entity declarations are not allowed")
		}
	}
	if root == nil {
		return nil, errors.New("svg: no <svg> element")
	}
	if len(stack) != 0 {
		return nil, errors.New("svg: unclosed element")
	}
	return &SVG{root: root}, nil
}

func sanitizeElement(t xml.StartElement, isRoot bool) (*svgNode, error) {
	name := t.Name.Local
	if t.Name.Space != "" {
		return nil, fmt.Errorf("svg: prefixed element <%s:%s> is not allowed", t.Name.Space, name)
	}
	if !slices.Contains(svgElements, name) {
		return nil, fmt.Errorf("svg: element <%s> is not allowed", name)
	}
	if isRoot != (name == "svg") {
		if isRoot {
			return nil, fmt.Errorf("svg: the root element must be <svg>, got <%s>", name)
		}
		return nil, errors.New("svg: nested <svg> is not allowed")
	}
	n := &svgNode{name: name}
	seen := map[string]bool{}
	viewBox := false
	for _, a := range t.Attr {
		key := a.Name.Local
		if a.Name.Space != "" {
			if a.Name.Space == "xmlns" {
				return nil, fmt.Errorf("svg: namespace declaration xmlns:%s is not allowed", key)
			}
			return nil, fmt.Errorf("svg: attribute %s:%s is not allowed", a.Name.Space, key)
		}
		if seen[key] {
			return nil, fmt.Errorf("svg: duplicate attribute %s", key)
		}
		seen[key] = true
		switch {
		case key == "xmlns":
			if !isRoot || a.Value != svgNS {
				return nil, fmt.Errorf("svg: xmlns must be %s on the root", svgNS)
			}
			continue
		case isRoot && (key == "width" || key == "height" || key == "version"):
			continue
		case key == "viewBox":
			if !isRoot {
				return nil, errors.New("svg: viewBox is allowed only on the root")
			}
			if strings.Join(strings.FieldsFunc(a.Value, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' }), " ") != "0 0 24 24" {
				return nil, fmt.Errorf(`svg: viewBox must be "0 0 24 24", got %q`, a.Value)
			}
			viewBox = true
			continue
		case strings.HasPrefix(strings.ToLower(key), "on"):
			return nil, fmt.Errorf("svg: event handler attribute %s is not allowed", key)
		}
		check, ok := svgAttrs[key]
		if !ok {
			return nil, fmt.Errorf("svg: attribute %s on <%s> is not allowed", key, name)
		}
		v, err := check(a.Value)
		if err != nil {
			return nil, fmt.Errorf("svg: <%s %s>: %w", name, key, err)
		}
		n.attrs = append(n.attrs, [2]string{key, v})
	}
	if isRoot && !viewBox {
		return nil, errors.New(`svg: the root needs viewBox="0 0 24 24"`)
	}
	return n, nil
}

func checkNumber(nonNegative bool) func(string) (string, error) {
	return func(s string) (string, error) {
		s = strings.TrimSpace(s)
		if !numRe.MatchString(s) {
			return "", fmt.Errorf("%q is not a plain number", s)
		}
		if nonNegative && strings.HasPrefix(s, "-") {
			return "", fmt.Errorf("%q must not be negative", s)
		}
		if err := checkMagnitudes(s); err != nil {
			return "", err
		}
		return s, nil
	}
}

func checkOpacity(s string) (string, error) {
	s = strings.TrimSpace(s)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !numRe.MatchString(s) || f < 0 || f > 1 {
		return "", fmt.Errorf("%q is not a number from 0 to 1", s)
	}
	return s, nil
}

func checkEnum(values ...string) func(string) (string, error) {
	return func(s string) (string, error) {
		s = strings.TrimSpace(s)
		if !slices.Contains(values, s) {
			return "", fmt.Errorf("%q is not one of %s", s, strings.Join(values, ", "))
		}
		return s, nil
	}
}

func checkPaint(s string) (string, error) {
	v, ok := paints[strings.TrimSpace(s)]
	if !ok {
		return "", fmt.Errorf("%q is not currentColor, none, var(--accent), var(--ink) or var(--muted)", s)
	}
	return v, nil
}

func checkPath(s string) (string, error) {
	if len(s) > MaxPathData {
		return "", fmt.Errorf("path data is %d bytes, the limit is %d", len(s), MaxPathData)
	}
	if !pathRe.MatchString(s) {
		return "", errors.New("path data has characters outside path commands and numbers")
	}
	t := strings.TrimSpace(s)
	if t == "" || (t[0] != 'M' && t[0] != 'm') {
		return "", errors.New("path data must start with M or m")
	}
	if err := checkMagnitudes(t); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(t), " "), nil
}

func checkPoints(s string) (string, error) {
	if len(s) > MaxSVGPoints {
		return "", fmt.Errorf("points is %d bytes, the limit is %d", len(s), MaxSVGPoints)
	}
	if !pointsRe.MatchString(s) {
		return "", errors.New("points has characters other than numbers")
	}
	nums := numInRe.FindAllString(s, -1)
	if len(nums) < 4 || len(nums)%2 != 0 {
		return "", errors.New("points needs an even number of coordinates, at least two pairs")
	}
	if err := checkMagnitudes(s); err != nil {
		return "", err
	}
	return strings.Join(nums, " "), nil
}

func checkTransform(s string) (string, error) {
	if len(s) > 200 || !transformRe.MatchString(s) {
		return "", fmt.Errorf("%q is not a list of matrix/translate/scale/rotate/skewX/skewY", s)
	}
	if err := checkMagnitudes(s); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(s), " "), nil
}

func checkMagnitudes(s string) error {
	for _, n := range numInRe.FindAllString(s, -1) {
		f, err := strconv.ParseFloat(n, 64)
		if err != nil || f > 1000 || f < -1000 {
			return fmt.Errorf("number %s is out of range ±1000", n)
		}
	}
	return nil
}

type Palette struct {
	Current, Accent, Ink, Muted string
}

func (p Palette) paint(v string) string {
	switch v {
	case "currentColor":
		if p.Current != "" {
			return p.Current
		}
	case "var(--accent)":
		if p.Accent != "" {
			return p.Accent
		}
	case "var(--ink)":
		if p.Ink != "" {
			return p.Ink
		}
	case "var(--muted)":
		if p.Muted != "" {
			return p.Muted
		}
	}
	return v
}

func (s *SVG) Bytes() []byte { return s.Render(Palette{}) }

func (s *SVG) Render(p Palette) []byte {
	var b bytes.Buffer
	writeNode(&b, s.root, p)
	return b.Bytes()
}

func writeNode(b *bytes.Buffer, n *svgNode, p Palette) {
	b.WriteString("<" + n.name)
	if n.name == "svg" {
		b.WriteString(` xmlns="` + svgNS + `" viewBox="0 0 24 24"`)
	}
	for _, a := range n.attrs {
		v := a[1]
		if a[0] == "fill" || a[0] == "stroke" {
			v = p.paint(v)
		}
		b.WriteString(" " + a[0] + `="`)
		_ = xml.EscapeText(b, []byte(v))
		b.WriteString(`"`)
	}
	if len(n.children) == 0 {
		b.WriteString("/>")
		return
	}
	b.WriteString(">")
	for _, c := range n.children {
		writeNode(b, c, p)
	}
	b.WriteString("</" + n.name + ">")
}
