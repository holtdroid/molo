package widgets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxDocumentBytes  = 32 << 10
	MaxDataBytes      = 64 << 10
	MaxTitle          = 80
	MaxDescription    = 280
	MaxLabel          = 80
	MaxShort          = 24
	MaxText           = 2000
	MaxBlocks         = 32
	MaxRowBlocks      = 4
	MaxListItems      = 20
	MaxSeries         = 3
	MaxPoints         = 60
	MaxStoredPoints   = 90
	MaxPointValue     = 1e12
	MaxCodeText       = 1024
	MaxLinearCodeText = 80
	MaxParamsBytes    = 2048
	MaxConfirm        = 200
	MaxWalletFields   = 8
	MaxActions        = 4
	MaxResolvedString = 2000
	MinRefresh        = 15 * time.Minute
	MaxRefresh        = 7 * 24 * time.Hour
)

var (
	slugRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	refRe     = regexp.MustCompile(`^data(\.[A-Za-z_][A-Za-z0-9_]{0,63}){1,8}$`)
	packageRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	fieldRe   = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,31}$`)
	mdLinkRe  = regexp.MustCompile(`!?\[[^\]]*\]\(|<[A-Za-z/!?]|\]\s*\[|(?i)\b(?:https?|javascript|data|file):`)
)

type Problem struct {
	Path string `json:"path"`
	Msg  string `json:"message"`
}

type ValidationError struct {
	Problems []Problem `json:"problems"`
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Path + ": " + p.Msg
	}
	return "invalid widget: " + strings.Join(parts, "; ")
}

type checker struct {
	problems []Problem
}

func (c *checker) add(path, format string, args ...any) {
	c.problems = append(c.problems, Problem{Path: path, Msg: fmt.Sprintf(format, args...)})
}

func (c *checker) err() error {
	if len(c.problems) == 0 {
		return nil
	}
	return &ValidationError{Problems: c.problems}
}

func (c *checker) str(path, s string, limit int, required bool) {
	if required && strings.TrimSpace(s) == "" {
		c.add(path, "is required")
		return
	}
	if !utf8.ValidString(s) {
		c.add(path, "is not valid UTF-8")
		return
	}
	if n := utf8.RuneCountInString(s); n > limit {
		c.add(path, "is %d characters, the limit is %d", n, limit)
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 && r != '\n' && r != '\t' }) {
		c.add(path, "contains control characters")
	}
}

func (c *checker) slug(path, s, what string) {
	if !slugRe.MatchString(s) {
		c.add(path, "%s must match %s, got %q", what, slugRe, s)
	}
}

func (c *checker) value(path string, v Value, limit int, required bool) {
	switch {
	case v.Ref != "":
		if !refRe.MatchString(v.Ref) {
			c.add(path, `reference must look like "data.<key>[.<key>…]" (up to 8 keys), got %q`, v.Ref)
		}
	case v.Lit == nil:
		if required {
			c.add(path, "is required")
		}
	default:
		if s, ok := v.Lit.(string); ok {
			c.str(path, s, limit, required)
		}
	}
}

func (c *checker) optValue(path string, v *Value, limit int) {
	if v != nil {
		c.value(path, *v, limit, false)
	}
}

func (c *checker) ref(path, ref string) {
	if !refRe.MatchString(ref) {
		c.add(path, `reference must look like "data.<key>[.<key>…]" (up to 8 keys), got %q`, ref)
	}
}

func validIcon(ic Icon) error {
	switch {
	case ic.App != "" && ic.Icon != "":
		return errors.New(`an icon is either {"app": "<package>"} or {"icon": "svg:<name>"}, not both`)
	case ic.App != "":
		if len(ic.App) > 255 || !packageRe.MatchString(ic.App) {
			return fmt.Errorf("app must be a package name like com.example.app, got %q", ic.App)
		}
	case ic.Icon != "":
		name, ok := strings.CutPrefix(ic.Icon, "svg:")
		if !ok || !slugRe.MatchString(name) {
			return fmt.Errorf(`icon must be "svg:<name>" with a name matching %s, got %q`, slugRe, ic.Icon)
		}
	default:
		return errors.New(`an icon needs "app" or "icon"`)
	}
	return nil
}

func (c *checker) icon(path string, ic *Icon) {
	if ic == nil {
		return
	}
	if err := validIcon(*ic); err != nil {
		c.add(path, "%v", err)
	}
}

func (c *checker) refresh(path string, r *Refresh) {
	if r == nil {
		return
	}
	c.slug(path+".run", r.Run, "script slug")
	d, err := parseEvery(r.Every)
	switch {
	case err != nil:
		c.add(path+".every", "must be a duration like 30m, 6h or 1d, got %q", r.Every)
	case d < MinRefresh || d > MaxRefresh:
		c.add(path+".every", "must be between %s and 7d, got %s", MinRefresh, r.Every)
	}
}

func parseEvery(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, err
		}
		if n < 0 || n > 3650 {
			return 0, fmt.Errorf("%d days is out of range", n)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

func (c *checker) params(path string, p json.RawMessage) {
	if len(p) == 0 {
		return
	}
	if len(p) > MaxParamsBytes {
		c.add(path, "is %d bytes, the limit is %d", len(p), MaxParamsBytes)
		return
	}
	if t := bytes.TrimSpace(p); len(t) == 0 || t[0] != '{' {
		c.add(path, "must be a JSON object")
	}
}

func (c *checker) code(path string, format Format, text Value, ecLevel string, version int) {
	spec, ok := formats[format]
	if !ok {
		c.add(path+".format", "unknown format %q (one of %s)", format, strings.Join(FormatNames(), ", "))
		return
	}
	if ecLevel != "" && (format != FormatQR || !slices.Contains([]string{"L", "M", "Q", "H"}, ecLevel)) {
		c.add(path+".ecLevel", "is L, M, Q or H and only for qr")
	}
	if version != 0 && (format != FormatQR || version < 1 || version > 40) {
		c.add(path+".version", "is 1..40 and only for qr")
	}
	limit := MaxCodeText
	if spec.linear {
		limit = MaxLinearCodeText
	}
	before := len(c.problems)
	c.value(path+".text", text, limit, true)
	if s, ok := text.Lit.(string); ok && text.Ref == "" && len(c.problems) == before {
		if _, err := Encode(format, s, ecLevel, version); err != nil {
			c.add(path+".text", "%v", err)
		}
	} else if text.Ref == "" && text.Lit != nil {
		if _, isStr := text.Lit.(string); !isStr {
			c.add(path+".text", "must be a string")
		}
	}
}

func (w *Widget) Validate() error {
	c := &checker{}
	c.slug("id", w.ID, "widget id")
	c.str("title", w.Title, MaxTitle, true)
	c.str("description", w.Description, MaxDescription, false)
	c.icon("icon", w.Icon)
	if !slices.Contains([]Size{SizeS, SizeM, SizeL}, w.Size) {
		c.add("size", `is "s", "m" or "l", got %q`, w.Size)
	}
	if len(w.Blocks) == 0 {
		c.add("blocks", "needs at least one block")
	}
	total := 0
	for i, b := range w.Blocks {
		total++
		if b.Row != nil {
			total += len(b.Row.Blocks)
		}
		c.block(fmt.Sprintf("blocks[%d]", i), b, false)
	}
	if total > MaxBlocks {
		c.add("blocks", "has %d blocks counting rows, the limit is %d", total, MaxBlocks)
	}
	c.refresh("refresh", w.Refresh)
	return c.err()
}

func (c *checker) block(path string, b Block, inRow bool) {
	t := b.Type()
	p := path + "." + t
	switch t {
	case "text":
		c.value(p+".md", b.Text.MD, MaxText, true)
		if _, ok := b.Text.MD.Lit.(string); !ok && b.Text.MD.Ref == "" && b.Text.MD.Lit != nil {
			c.add(p+".md", "must be a string")
		}
		if s, ok := b.Text.MD.Lit.(string); ok && mdLinkRe.MatchString(s) {
			c.add(p+".md", "links, images, URLs and HTML are not allowed in text")
		}
		if !slices.Contains(tones, b.Text.Tone) {
			c.add(p+".tone", "unknown tone %q", b.Text.Tone)
		}
	case "stat":
		c.str(p+".label", b.Stat.Label, MaxLabel, true)
		c.value(p+".value", b.Stat.Value, MaxShort, true)
		c.str(p+".unit", b.Stat.Unit, MaxShort, false)
		c.optValue(p+".delta", b.Stat.Delta, MaxShort)
	case "progress":
		c.str(p+".label", b.Progress.Label, MaxLabel, true)
		c.value(p+".value", b.Progress.Value, MaxShort, true)
		c.value(p+".max", b.Progress.Max, MaxShort, true)
		c.numeric(p+".value", b.Progress.Value)
		c.numeric(p+".max", b.Progress.Max)
		if f, ok := b.Progress.Max.Lit.(float64); ok && f <= 0 {
			c.add(p+".max", "must be positive")
		}
	case "tier":
		c.value(p+".name", b.Tier.Name, MaxLabel, true)
		c.optValue(p+".next", b.Tier.Next, MaxLabel)
		if b.Tier.Progress != nil {
			c.value(p+".progress", *b.Tier.Progress, MaxShort, false)
			c.numeric(p+".progress", *b.Tier.Progress)
			if f, ok := b.Tier.Progress.Lit.(float64); ok && (f < 0 || f > 1) {
				c.add(p+".progress", "is a fraction from 0 to 1")
			}
		}
	case "list":
		if b.List.Max < 0 || b.List.Max > MaxListItems {
			c.add(p+".max", "is 0..%d", MaxListItems)
		}
		if b.List.Items.Ref != "" {
			c.ref(p+".items", b.List.Items.Ref)
		} else {
			if len(b.List.Items.Lit) > MaxListItems {
				c.add(p+".items", "has %d items, the limit is %d", len(b.List.Items.Lit), MaxListItems)
			}
			for i, it := range b.List.Items.Lit {
				ip := fmt.Sprintf("%s.items[%d]", p, i)
				c.str(ip+".title", it.Title, MaxLabel, true)
				c.str(ip+".subtitle", it.Subtitle, MaxLabel, false)
				c.str(ip+".trailing", it.Trailing, MaxShort, false)
				c.icon(ip+".icon", it.Icon)
			}
		}
	case "chart":
		if !slices.Contains([]ChartKind{ChartLine, ChartBar, ChartSpark}, b.Chart.Kind) {
			c.add(p+".kind", `is "line", "bar" or "spark", got %q`, b.Chart.Kind)
		}
		if n := len(b.Chart.Series); n == 0 || n > MaxSeries {
			c.add(p+".series", "needs 1..%d series, got %d", MaxSeries, n)
		}
		for i, s := range b.Chart.Series {
			sp := fmt.Sprintf("%s.series[%d]", p, i)
			c.str(sp+".name", s.Name, MaxShort, false)
			if s.Points.Ref != "" {
				c.ref(sp+".points", s.Points.Ref)
			} else if len(s.Points.Lit) > MaxPoints {
				c.add(sp+".points", "has %d points, the limit is %d", len(s.Points.Lit), MaxPoints)
			}
		}
	case "code":
		c.code(p, b.Code.Format, b.Code.Text, b.Code.ECLevel, b.Code.Version)
		c.str(p+".caption", b.Code.Caption, MaxLabel, false)
		c.optValue(p+".number", b.Code.Number, MaxLabel)
	case "image":
		c.icon(p, b.Image)
	case "button":
		c.str(p+".label", b.Button.Label, MaxShort+16, true)
		c.slug(p+".run", b.Button.Run, "script slug")
		c.params(p+".params", b.Button.Params)
		c.str(p+".confirm", b.Button.Confirm, MaxConfirm, false)
	case "row":
		if inRow {
			c.add(p, "rows cannot be nested")
			return
		}
		if n := len(b.Row.Blocks); n == 0 || n > MaxRowBlocks {
			c.add(p+".blocks", "needs 1..%d blocks, got %d", MaxRowBlocks, n)
		}
		for i, rb := range b.Row.Blocks {
			c.block(fmt.Sprintf("%s.blocks[%d]", p, i), rb, true)
		}
	case "divider":
	case "updated":
		c.value(p+".at", b.Updated.At, MaxLabel, true)
		c.optValue(p+".by", b.Updated.By, MaxLabel)
	default:
		c.add(path, "empty block")
	}
}

func (c *checker) numeric(path string, v Value) {
	if v.Ref != "" || v.Lit == nil {
		return
	}
	if _, ok := v.Lit.(float64); !ok {
		c.add(path, "must be a number")
	}
}

func (w *Wallet) Validate() error {
	c := &checker{}
	if w.Kind != KindWallet {
		c.add("kind", `must be "wallet", got %q`, w.Kind)
	}
	if w.ID != "" {
		c.slug("id", w.ID, "card id")
	}
	c.str("program", w.Program, MaxTitle, true)
	c.icon("icon", w.Icon)
	if len(w.Fields) > MaxWalletFields {
		c.add("fields", "has %d fields, the limit is %d", len(w.Fields), MaxWalletFields)
	}
	for _, k := range sortedKeys(w.Fields) {
		if !fieldRe.MatchString(k) {
			c.add("fields", "field name %q must match %s", k, fieldRe)
		}
		c.value("fields."+k, w.Fields[k], MaxLabel, true)
	}
	if w.Code != nil {
		c.code("code", w.Code.Format, w.Code.Text, w.Code.ECLevel, w.Code.Version)
	}
	if len(w.Actions) > MaxActions {
		c.add("actions", "has %d actions, the limit is %d", len(w.Actions), MaxActions)
	}
	for i, a := range w.Actions {
		ap := fmt.Sprintf("actions[%d]", i)
		c.str(ap+".label", a.Label, MaxShort+16, true)
		c.slug(ap+".run", a.Run, "script slug")
		c.params(ap+".params", a.Params)
		c.str(ap+".confirm", a.Confirm, MaxConfirm, false)
		if a.Input != nil {
			if !slices.Contains([]InputKind{InputCode, InputText, InputNumber, InputPhoto}, a.Input.Kind) {
				c.add(ap+".input.kind", `is "code", "text", "number" or "photo", got %q`, a.Input.Kind)
			}
			c.str(ap+".input.prompt", a.Input.Prompt, MaxLabel, false)
		}
	}
	c.refresh("refresh", w.Refresh)
	return c.err()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
