package widgets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

type Size string

const (
	SizeS Size = "s"
	SizeM Size = "m"
	SizeL Size = "l"
)

type Widget struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Icon        *Icon    `json:"icon,omitempty"`
	Description string   `json:"description,omitempty"`
	Size        Size     `json:"size"`
	Blocks      []Block  `json:"blocks"`
	Refresh     *Refresh `json:"refresh,omitempty"`
}

type Icon struct {
	App  string `json:"app,omitempty"`
	Icon string `json:"icon,omitempty"`
}

type Refresh struct {
	Run   string `json:"run"`
	Every string `json:"every"`
}

type Block struct {
	Text     *Text     `json:"text,omitempty"`
	Stat     *Stat     `json:"stat,omitempty"`
	Progress *Progress `json:"progress,omitempty"`
	Tier     *Tier     `json:"tier,omitempty"`
	List     *List     `json:"list,omitempty"`
	Chart    *Chart    `json:"chart,omitempty"`
	Code     *Code     `json:"code,omitempty"`
	Image    *Icon     `json:"image,omitempty"`
	Button   *Button   `json:"button,omitempty"`
	Row      *Row      `json:"row,omitempty"`
	Divider  *Divider  `json:"divider,omitempty"`
	Updated  *Updated  `json:"updated,omitempty"`
}

type Tone string

const (
	ToneDefault Tone = ""
	ToneMuted   Tone = "muted"
	ToneAccent  Tone = "accent"
	ToneAgent   Tone = "agent"
	ToneOK      Tone = "ok"
	ToneWarn    Tone = "warn"
	ToneDanger  Tone = "danger"
)

var tones = []Tone{ToneDefault, ToneMuted, ToneAccent, ToneAgent, ToneOK, ToneWarn, ToneDanger}

type Text struct {
	MD   Value `json:"md"`
	Tone Tone  `json:"tone,omitempty"`
}

type Stat struct {
	Label string `json:"label"`
	Value Value  `json:"value"`
	Unit  string `json:"unit,omitempty"`
	Delta *Value `json:"delta,omitempty"`
}

type Progress struct {
	Label string `json:"label"`
	Value Value  `json:"value"`
	Max   Value  `json:"max"`
}

type Tier struct {
	Name     Value  `json:"name"`
	Next     *Value `json:"next,omitempty"`
	Progress *Value `json:"progress,omitempty"`
}

type List struct {
	Items Items `json:"items"`
	Max   int   `json:"max,omitempty"`
}

type ListItem struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Trailing string `json:"trailing,omitempty"`
	Icon     *Icon  `json:"icon,omitempty"`
}

type ChartKind string

const (
	ChartLine  ChartKind = "line"
	ChartBar   ChartKind = "bar"
	ChartSpark ChartKind = "spark"
)

type Chart struct {
	Kind   ChartKind `json:"kind"`
	Series []Series  `json:"series"`
}

type Series struct {
	Name   string `json:"name"`
	Points Points `json:"points"`
}

type Code struct {
	Format  Format `json:"format"`
	Text    Value  `json:"text"`
	Caption string `json:"caption,omitempty"`
	Number  *Value `json:"number,omitempty"`
	ECLevel string `json:"ecLevel,omitempty"`
	Version int    `json:"version,omitempty"`
}

type Button struct {
	Label   string          `json:"label"`
	Run     string          `json:"run"`
	Params  json.RawMessage `json:"params,omitempty"`
	Confirm string          `json:"confirm,omitempty"`
}

type Row struct {
	Blocks []Block `json:"blocks"`
}

type Divider struct{}

type Updated struct {
	At Value  `json:"at"`
	By *Value `json:"by,omitempty"`
}

type Wallet struct {
	Kind    string           `json:"kind"`
	ID      string           `json:"id,omitempty"`
	Program string           `json:"program"`
	Icon    *Icon            `json:"icon,omitempty"`
	Fields  map[string]Value `json:"fields,omitempty"`
	Code    *WalletCode      `json:"code,omitempty"`
	Actions []Action         `json:"actions,omitempty"`
	Refresh *Refresh         `json:"refresh,omitempty"`
}

type WalletCode struct {
	Format  Format `json:"format"`
	Text    Value  `json:"text"`
	ECLevel string `json:"ecLevel,omitempty"`
	Version int    `json:"version,omitempty"`
}

type Action struct {
	Label   string          `json:"label"`
	Run     string          `json:"run"`
	Params  json.RawMessage `json:"params,omitempty"`
	Confirm string          `json:"confirm,omitempty"`
	Input   *ActionInput    `json:"input,omitempty"`
}

type InputKind string

const (
	InputCode   InputKind = "code"
	InputText   InputKind = "text"
	InputNumber InputKind = "number"
	InputPhoto  InputKind = "photo"
)

type ActionInput struct {
	Kind   InputKind `json:"kind"`
	Prompt string    `json:"prompt,omitempty"`
}

const KindWallet = "wallet"

type Value struct {
	Lit any
	Ref string
}

func Lit(v any) Value       { return Value{Lit: v} }
func Ref(path string) Value { return Value{Ref: path} }

func (v Value) IsZero() bool { return v.Lit == nil && v.Ref == "" }

func (v Value) MarshalJSON() ([]byte, error) {
	if v.Ref != "" {
		return json.Marshal(map[string]string{"$": v.Ref})
	}
	return json.Marshal(v.Lit)
}

func (v *Value) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var ref struct {
			Path *string `json:"$"`
		}
		if err := decodeStrict(b, &ref); err != nil || ref.Path == nil {
			return errors.New(`an object value must be a reference {"$": "data.<key>"}`)
		}
		*v = Value{Ref: *ref.Path}
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var lit any
	if err := d.Decode(&lit); err != nil {
		return err
	}
	switch x := lit.(type) {
	case string, bool:
		*v = Value{Lit: x}
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return fmt.Errorf("bad number %s", x)
		}
		*v = Value{Lit: f}
	default:
		return errors.New(`a value is a string, number, boolean or {"$": "data.<key>"}`)
	}
	return nil
}

type Items struct {
	Lit []ListItem
	Ref string
}

func (it Items) MarshalJSON() ([]byte, error) {
	if it.Ref != "" {
		return json.Marshal(map[string]string{"$": it.Ref})
	}
	if it.Lit == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(it.Lit)
}

func (it *Items) UnmarshalJSON(b []byte) error {
	ref, ok, err := parseRef(b)
	if err != nil {
		return err
	}
	if ok {
		*it = Items{Ref: ref}
		return nil
	}
	var lit []ListItem
	if err := decodeStrict(b, &lit); err != nil {
		return err
	}
	*it = Items{Lit: lit}
	return nil
}

type Points struct {
	Lit []float64
	Ref string
}

func (p Points) MarshalJSON() ([]byte, error) {
	if p.Ref != "" {
		return json.Marshal(map[string]string{"$": p.Ref})
	}
	if p.Lit == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(p.Lit)
}

func (p *Points) UnmarshalJSON(b []byte) error {
	ref, ok, err := parseRef(b)
	if err != nil {
		return err
	}
	if ok {
		*p = Points{Ref: ref}
		return nil
	}
	var lit []float64
	if err := decodeStrict(b, &lit); err != nil {
		return err
	}
	*p = Points{Lit: lit}
	return nil
}

func parseRef(b []byte) (string, bool, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return "", false, nil
	}
	var ref struct {
		Path *string `json:"$"`
	}
	if err := decodeStrict(b, &ref); err != nil || ref.Path == nil {
		return "", false, errors.New(`an object here must be a reference {"$": "data.<key>"}`)
	}
	return *ref.Path, true, nil
}

var blockKeys = []string{"text", "stat", "progress", "tier", "list", "chart", "code", "image", "button", "row", "divider", "updated"}

func (b *Block) UnmarshalJSON(data []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return errors.New("a block is an object with exactly one key: its type")
	}
	if len(m) != 1 {
		return fmt.Errorf("a block has exactly one key, its type (one of %s), got %d", strings.Join(blockKeys, ", "), len(m))
	}
	var nb Block
	for k, raw := range m {
		var target any
		switch k {
		case "text":
			nb.Text = new(Text)
			target = nb.Text
		case "stat":
			nb.Stat = new(Stat)
			target = nb.Stat
		case "progress":
			nb.Progress = new(Progress)
			target = nb.Progress
		case "tier":
			nb.Tier = new(Tier)
			target = nb.Tier
		case "list":
			nb.List = new(List)
			target = nb.List
		case "chart":
			nb.Chart = new(Chart)
			target = nb.Chart
		case "code":
			nb.Code = new(Code)
			target = nb.Code
		case "image":
			nb.Image = new(Icon)
			target = nb.Image
		case "button":
			nb.Button = new(Button)
			target = nb.Button
		case "row":
			nb.Row = new(Row)
			target = nb.Row
		case "divider":
			nb.Divider = new(Divider)
			target = nb.Divider
		case "updated":
			nb.Updated = new(Updated)
			target = nb.Updated
		default:
			return fmt.Errorf("unknown block type %q (one of %s)", k, strings.Join(blockKeys, ", "))
		}
		if err := decodeStrict(raw, target); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	*b = nb
	return nil
}

func (b Block) Type() string {
	switch {
	case b.Text != nil:
		return "text"
	case b.Stat != nil:
		return "stat"
	case b.Progress != nil:
		return "progress"
	case b.Tier != nil:
		return "tier"
	case b.List != nil:
		return "list"
	case b.Chart != nil:
		return "chart"
	case b.Code != nil:
		return "code"
	case b.Image != nil:
		return "image"
	case b.Button != nil:
		return "button"
	case b.Row != nil:
		return "row"
	case b.Divider != nil:
		return "divider"
	case b.Updated != nil:
		return "updated"
	}
	return ""
}

func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after the JSON value")
	}
	return nil
}

func Kind(b []byte) (string, error) {
	var k struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return "", err
	}
	if k.Kind == "" {
		return "widget", nil
	}
	return k.Kind, nil
}

func ParseWidget(b []byte) (*Widget, error) {
	if len(b) > MaxDocumentBytes {
		return nil, fmt.Errorf("widget is %d bytes, the limit is %d", len(b), MaxDocumentBytes)
	}
	var w Widget
	if err := decodeStrict(b, &w); err != nil {
		return nil, fmt.Errorf("widget: %w", err)
	}
	if err := w.Validate(); err != nil {
		return nil, err
	}
	return &w, nil
}

func ParseWallet(b []byte) (*Wallet, error) {
	if len(b) > MaxDocumentBytes {
		return nil, fmt.Errorf("wallet card is %d bytes, the limit is %d", len(b), MaxDocumentBytes)
	}
	var w Wallet
	if err := decodeStrict(b, &w); err != nil {
		return nil, fmt.Errorf("wallet card: %w", err)
	}
	if err := w.Validate(); err != nil {
		return nil, err
	}
	return &w, nil
}

type Data map[string]any

func ParseData(b []byte) (Data, error) {
	if len(b) > MaxDataBytes {
		return nil, fmt.Errorf("widget data is %d bytes, the limit is %d", len(b), MaxDataBytes)
	}
	var d Data
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("widget data: %w", err)
	}
	return d, nil
}

func (d Data) lookup(path string) (any, bool) {
	rest, ok := strings.CutPrefix(path, "data.")
	if !ok {
		return nil, false
	}
	var cur any = map[string]any(d)
	for k := range strings.SplitSeq(rest, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[k]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func (d Data) resolve(v Value) any {
	if v.Ref == "" {
		return v.Lit
	}
	x, _ := d.lookup(v.Ref)
	return x
}

func (d Data) String(v Value) string {
	return clampRunes(formatScalar(d.resolve(v)), MaxResolvedString)
}

func (d Data) Float(v Value) (float64, bool) {
	var f float64
	switch x := d.resolve(v).(type) {
	case float64:
		f = x
	case json.Number:
		var err error
		if f, err = x.Float64(); err != nil {
			return 0, false
		}
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func (d Data) Items(it Items, limit int) []ListItem {
	var items []ListItem
	if it.Ref == "" {
		items = it.Lit
	} else if raw, ok := d.lookup(it.Ref); ok {
		b, err := json.Marshal(raw)
		if err == nil {
			var parsed []ListItem
			if json.Unmarshal(b, &parsed) == nil {
				items = parsed
			}
		}
	}
	if limit <= 0 || limit > MaxListItems {
		limit = MaxListItems
	}
	items = slices.Clone(items[:min(len(items), limit)])
	for i := range items {
		items[i].Title = clampRunes(items[i].Title, MaxLabel)
		items[i].Subtitle = clampRunes(items[i].Subtitle, MaxLabel)
		items[i].Trailing = clampRunes(items[i].Trailing, MaxShort)
		if items[i].Icon != nil && validIcon(*items[i].Icon) != nil {
			items[i].Icon = nil
		}
	}
	return items
}

func (d Data) Points(p Points) []float64 {
	var pts []float64
	if p.Ref == "" {
		pts = p.Lit
	} else if raw, ok := d.lookup(p.Ref); ok {
		if arr, ok := raw.([]any); ok {
			for _, x := range arr {
				if f, ok := x.(float64); ok {
					pts = append(pts, f)
				}
			}
		}
	}
	if len(pts) > MaxStoredPoints {
		pts = pts[len(pts)-MaxStoredPoints:]
	}
	out := make([]float64, 0, len(pts))
	for _, f := range pts {
		if !math.IsNaN(f) {
			out = append(out, max(-MaxPointValue, min(MaxPointValue, f)))
		}
	}
	return out
}

func formatScalar(x any) string {
	switch v := x.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return ""
}

func clampRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
