package mcp

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/contract"
)

var (
	errSelector = errors.New("bad selector")
	errNoMatch  = errors.New("no element matches")
)

type matchKind int

const (
	matchText matchKind = iota
	matchTextContains
	matchTextRegex
	matchID
	matchDesc
	matchDescContains
	matchRole
	matchRef
	matchNth
	matchNear
	matchAt
)

type part struct {
	kind  matchKind
	value string
	re    *regexp.Regexp
	name  *part
	nth   int
	near  *Selector
	x, y  int
}

// Selector is the native subset of docs/mcp.md §2.1: parts joined by >>,
// each narrowing the matches of the one before.
type Selector struct {
	raw   string
	parts []part
}

func (s Selector) String() string { return s.raw }

func ParseSelector(raw string) (Selector, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Selector{}, fmt.Errorf("%w: empty", errSelector)
	}
	sel := Selector{raw: raw}
	for _, seg := range splitChain(raw) {
		p, err := parsePart(strings.TrimSpace(seg))
		if err != nil {
			return Selector{}, err
		}
		sel.parts = append(sel.parts, p)
	}
	if sel.parts[0].kind == matchNth || sel.parts[0].kind == matchNear {
		return Selector{}, fmt.Errorf("%w: %q needs an element selector before it", errSelector, raw)
	}
	return sel, nil
}

func splitChain(raw string) []string {
	var out []string
	depth, start := 0, 0
	inRegex := false
	for i := 0; i < len(raw); i++ {
		switch {
		case raw[i] == '[':
			depth++
		case raw[i] == ']' && depth > 0:
			depth--
		case raw[i] == '/' && depth == 0 && (strings.HasSuffix(raw[start:i], "=") || inRegex):
			inRegex = !inRegex
		case depth == 0 && !inRegex && strings.HasPrefix(raw[i:], ">>"):
			out = append(out, raw[start:i])
			start = i + 2
			i++
		}
	}
	return append(out, raw[start:])
}

var (
	refRe  = regexp.MustCompile(`^e[0-9]+$`)
	roleRe = regexp.MustCompile(`^([a-z]+)(?:\[name(~?=)(.*)\])?$`)
)

var roles = []string{"button", "textbox", "checkbox", "switch", "image", "link", "tab", "list", "item"}

func parsePart(s string) (part, error) {
	if s == "" {
		return part{}, fmt.Errorf("%w: empty part around >>", errSelector)
	}
	if refRe.MatchString(s) {
		return part{kind: matchRef, value: s}, nil
	}
	key, val, ok := strings.Cut(s, "=")
	if !ok || strings.ContainsAny(key, " \"'") {
		return part{kind: matchText, value: unquote(s)}, nil
	}
	contains := strings.HasSuffix(key, "~")
	key = strings.TrimSuffix(key, "~")
	switch key {
	case "text":
		if contains {
			return part{kind: matchTextContains, value: unquote(val)}, nil
		}
		if re, ok, err := regex(val); ok {
			return part{kind: matchTextRegex, re: re}, err
		}
		return part{kind: matchText, value: unquote(val)}, nil
	case "id":
		return part{kind: matchID, value: unquote(val)}, nil
	case "desc":
		if contains {
			return part{kind: matchDescContains, value: unquote(val)}, nil
		}
		return part{kind: matchDesc, value: unquote(val)}, nil
	case "role":
		m := roleRe.FindStringSubmatch(val)
		if m == nil || !slices.Contains(roles, m[1]) {
			return part{}, fmt.Errorf("%w: role %q; roles: %s", errSelector, val, strings.Join(roles, ", "))
		}
		p := part{kind: matchRole, value: m[1]}
		switch m[2] {
		case "~=":
			p.name = &part{kind: matchTextContains, value: unquote(m[3])}
		case "=":
			p.name = &part{kind: matchText, value: unquote(m[3])}
		}
		return p, nil
	case "nth":
		n, err := strconv.Atoi(val)
		if err != nil {
			return part{}, fmt.Errorf("%w: nth=%q is not a number", errSelector, val)
		}
		return part{kind: matchNth, nth: n}, nil
	case "near":
		near, err := ParseSelector(val)
		if err != nil {
			return part{}, err
		}
		return part{kind: matchNear, near: &near}, nil
	case "at":
		xs, ys, ok := strings.Cut(val, ",")
		x, errX := strconv.Atoi(strings.TrimSpace(xs))
		y, errY := strconv.Atoi(strings.TrimSpace(ys))
		if !ok || errX != nil || errY != nil || x < 0 || y < 0 {
			return part{}, fmt.Errorf("%w: at=%q, want at=x,y in device pixels", errSelector, val)
		}
		return part{kind: matchAt, x: x, y: y}, nil
	case "css", "xpath":
		return part{}, fmt.Errorf("%w: %s= selectors are not supported yet; use text=, id=, desc= or role=", errSelector, key)
	}
	return part{kind: matchText, value: unquote(s)}, nil
}

func regex(v string) (*regexp.Regexp, bool, error) {
	if !strings.HasPrefix(v, "/") {
		return nil, false, nil
	}
	end := strings.LastIndex(v, "/")
	if end == 0 {
		return nil, false, nil
	}
	flags := v[end+1:]
	expr := v[1:end]
	if strings.Contains(flags, "i") {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, true, fmt.Errorf("%w: %w", errSelector, err)
	}
	return re, true, nil
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

// Target is where a selector points: a node of the tree or bare coordinates.
type Target struct {
	Node *contract.IndexedUINode
	X, Y int
}

func (t Target) Bounds() []int {
	if t.Node == nil {
		return nil
	}
	n := t.Node.Node
	return []int{n.X, n.Y, n.W, n.H}
}

func (t Target) Describe() string {
	if t.Node == nil {
		return fmt.Sprintf("(%d,%d)", t.X, t.Y)
	}
	return describe(*t.Node)
}

// Resolve finds the selector's first match on the screen.
func (s Selector) Resolve(h contract.UIHierarchy) (Target, error) {
	all := s.Match(h)
	if len(all) == 0 {
		if last := s.parts[len(s.parts)-1]; last.kind == matchAt {
			return Target{X: last.x, Y: last.y}, nil
		}
		return Target{}, fmt.Errorf("%w %s%s", errNoMatch, s.raw, hint(h, s))
	}
	n := all[0]
	x, y := contract.NodeCenter(n.Node)
	return Target{Node: &n, X: x, Y: y}, nil
}

func (s Selector) Match(h contract.UIHierarchy) []contract.IndexedUINode {
	nodes := contract.CompactUINodes(h)
	var cur []contract.IndexedUINode
	for i, p := range s.parts {
		switch p.kind {
		case matchAt:
			if i > 0 {
				return cur
			}
			return nil
		case matchNth:
			idx := p.nth
			if idx < 0 {
				idx += len(cur)
			}
			if idx < 0 || idx >= len(cur) {
				return nil
			}
			cur = cur[idx : idx+1]
			continue
		case matchNear:
			anchor := p.near.Match(h)
			if len(anchor) == 0 || len(cur) == 0 {
				return nil
			}
			ax, ay := contract.NodeCenter(anchor[0].Node)
			best := slices.MinFunc(cur, func(a, b contract.IndexedUINode) int {
				return int(dist(a, ax, ay) - dist(b, ax, ay))
			})
			cur = []contract.IndexedUINode{best}
			continue
		}
		scope := nodes
		if i > 0 {
			scope = within(h, nodes, cur)
		}
		cur = filter(scope, p)
	}
	return cur
}

func dist(n contract.IndexedUINode, x, y int) float64 {
	cx, cy := contract.NodeCenter(n.Node)
	return math.Hypot(float64(cx-x), float64(cy-y))
}

func within(h contract.UIHierarchy, nodes, parents []contract.IndexedUINode) []contract.IndexedUINode {
	in := map[int]bool{}
	for _, p := range parents {
		in[p.RawIndex] = true
	}
	var out []contract.IndexedUINode
	for _, n := range nodes {
		for a := n.Node.Parent; a >= 0 && a < len(h.Nodes); a = h.Nodes[a].Parent {
			if in[a] {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

func filter(nodes []contract.IndexedUINode, p part) []contract.IndexedUINode {
	pick := func(pred func(contract.UINode) bool) []contract.IndexedUINode {
		var out []contract.IndexedUINode
		for _, n := range nodes {
			if pred(n.Node) {
				out = append(out, n)
			}
		}
		return out
	}
	lower := strings.ToLower(strings.TrimSpace(p.value))
	switch p.kind {
	case matchRef:
		for _, n := range nodes {
			if n.Ref == p.value {
				return []contract.IndexedUINode{n}
			}
		}
		return nil
	case matchText:
		if out := pick(func(n contract.UINode) bool { return n.Text == p.value }); len(out) > 0 {
			return out
		}
		if out := pick(func(n contract.UINode) bool { return strings.EqualFold(strings.TrimSpace(n.Text), lower) }); len(out) > 0 {
			return out
		}
		return pick(func(n contract.UINode) bool { return strings.EqualFold(strings.TrimSpace(n.Description), lower) })
	case matchTextContains:
		return pick(func(n contract.UINode) bool { return strings.Contains(strings.ToLower(n.Text), lower) })
	case matchTextRegex:
		return pick(func(n contract.UINode) bool { return p.re.MatchString(n.Text) })
	case matchID:
		return pick(func(n contract.UINode) bool {
			return n.ResourceID == p.value || strings.HasSuffix(n.ResourceID, ":id/"+p.value)
		})
	case matchDesc:
		return pick(func(n contract.UINode) bool { return strings.EqualFold(strings.TrimSpace(n.Description), lower) })
	case matchDescContains:
		return pick(func(n contract.UINode) bool { return strings.Contains(strings.ToLower(n.Description), lower) })
	case matchRole:
		return pick(func(n contract.UINode) bool {
			if role(n) != p.value {
				return false
			}
			if p.name == nil {
				return true
			}
			name := strings.ToLower(strings.TrimSpace(n.Text + " " + n.Description))
			if p.name.kind == matchTextContains {
				return strings.Contains(name, strings.ToLower(p.name.value))
			}
			return strings.EqualFold(strings.TrimSpace(n.Text), p.name.value) || strings.EqualFold(strings.TrimSpace(n.Description), p.name.value)
		})
	}
	return nil
}

func role(n contract.UINode) string {
	cls := n.Class
	if _, base, ok := strings.CutLast(cls, "."); ok {
		cls = base
	}
	switch {
	case strings.Contains(cls, "EditText"), strings.HasSuffix(cls, "AutoCompleteTextView"):
		return "textbox"
	case strings.Contains(cls, "CheckBox"):
		return "checkbox"
	case strings.Contains(cls, "Switch"), strings.Contains(cls, "ToggleButton"):
		return "switch"
	case strings.HasSuffix(cls, "Button"), cls == "FloatingActionButton":
		return "button"
	case strings.Contains(cls, "ImageView"):
		return "image"
	case strings.Contains(cls, "Tab"):
		return "tab"
	case strings.Contains(cls, "RecyclerView"), strings.Contains(cls, "ListView"), strings.Contains(cls, "ScrollView"):
		return "list"
	case n.Clickable && n.Text != "":
		return "button"
	}
	return ""
}

func describe(n contract.IndexedUINode) string {
	var b strings.Builder
	b.WriteString(n.Ref)
	if n.Node.Text != "" {
		fmt.Fprintf(&b, " text=%q", n.Node.Text)
	}
	if n.Node.Description != "" && n.Node.Description != n.Node.Text {
		fmt.Fprintf(&b, " desc=%q", n.Node.Description)
	}
	if n.Node.ResourceID != "" {
		_, short, _ := strings.Cut(n.Node.ResourceID, ":id/")
		if short == "" {
			short = n.Node.ResourceID
		}
		fmt.Fprintf(&b, " id=%s", short)
	}
	return b.String()
}

// hint lists elements whose text, description or id shares a word with the
// selector, so the agent can correct it.
func hint(h contract.UIHierarchy, s Selector) string {
	var words []string
	for _, p := range s.parts {
		for w := range strings.FieldsSeq(strings.ToLower(p.value)) {
			if len([]rune(w)) >= 3 {
				words = append(words, w)
			}
		}
	}
	var near []string
	for _, n := range contract.CompactUINodes(h) {
		hay := strings.ToLower(n.Node.Text + " " + n.Node.Description + " " + n.Node.ResourceID)
		for _, w := range words {
			if strings.Contains(hay, w) {
				near = append(near, describe(n))
				break
			}
		}
		if len(near) == 5 {
			break
		}
	}
	if len(near) == 0 {
		return "; take molo_look ui for the current screen"
	}
	return "; similar: " + strings.Join(near, ", ")
}
