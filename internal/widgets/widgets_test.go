package widgets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func widgetDoc(blocks string) string {
	return `{"id":"w","title":"T","size":"m","blocks":[` + blocks + `]}`
}

func walletDoc(extra string) string {
	return `{"kind":"wallet","program":"P"` + extra + `}`
}

var long81 = strings.Repeat("a", 81)

var corpus = []struct {
	name string
	doc  string
	err  string
}{
	{"minimal", widgetDoc(`{"divider":{}}`), ""},
	{"all scalar values", widgetDoc(`{"stat":{"label":"L","value":12.5,"unit":"pts","delta":{"$":"data.d"}}},{"stat":{"label":"L","value":true}}`), ""},
	{"text ref", widgetDoc(`{"text":{"md":{"$":"data.note.text"},"tone":"agent"}}`), ""},
	{"progress", widgetDoc(`{"progress":{"label":"L","value":3,"max":7}}`), ""},
	{"tier", widgetDoc(`{"tier":{"name":"Gold","next":"Platinum","progress":0.5}}`), ""},
	{"list literal", widgetDoc(`{"list":{"items":[{"title":"A","subtitle":"B","trailing":"C","icon":{"app":"com.example.a"}}],"max":5}}`), ""},
	{"list ref", widgetDoc(`{"list":{"items":{"$":"data.items"}}}`), ""},
	{"chart", widgetDoc(`{"chart":{"kind":"bar","series":[{"name":"a","points":[1,2]},{"points":{"$":"data.p"}}]}}`), ""},
	{"code", widgetDoc(`{"code":{"format":"qr","text":"hello","caption":"c","number":"123","ecLevel":"H","version":3}}`), ""},
	{"code ref", widgetDoc(`{"code":{"format":"ean13","text":{"$":"data.card"}}}`), ""},
	{"image app", widgetDoc(`{"image":{"app":"com.example.app"}}`), ""},
	{"image svg", widgetDoc(`{"image":{"icon":"svg:box"}}`), ""},
	{"button", widgetDoc(`{"button":{"label":"Go","run":"my-script","params":{"a":1},"confirm":"Sure?"}}`), ""},
	{"row", widgetDoc(`{"row":{"blocks":[{"stat":{"label":"a","value":1}},{"divider":{}}]}}`), ""},
	{"updated", widgetDoc(`{"updated":{"at":"2026-12-04T09:30:00Z","by":"script"}}`), ""},
	{"refresh", `{"id":"w","title":"T","size":"s","blocks":[{"divider":{}}],"refresh":{"run":"sync","every":"1d"}}`, ""},
	{"wallet", walletDoc(`,"id":"card","icon":{"icon":"svg:card"},"fields":{"balance":{"$":"data.points"},"cardNo":"1"},"code":{"format":"ean13","text":"4006381333931"},"actions":[{"label":"A","run":"a","input":{"kind":"code","prompt":"p"}}],"refresh":{"run":"sync","every":"6h"}`), ""},

	{"unknown field", `{"id":"w","title":"T","size":"m","blocks":[{"divider":{}}],"x":1}`, `unknown field "x"`},
	{"unknown block", widgetDoc(`{"video":{}}`), `unknown block type "video"`},
	{"two keys", widgetDoc(`{"divider":{},"text":{"md":"a"}}`), "exactly one key"},
	{"empty block", widgetDoc(`{}`), "exactly one key"},
	{"unknown block field", widgetDoc(`{"stat":{"label":"a","value":1,"color":"red"}}`), `unknown field "color"`},
	{"bad id", `{"id":"W!","title":"T","size":"m","blocks":[{"divider":{}}]}`, "widget id must match"},
	{"missing title", `{"id":"w","title":"","size":"m","blocks":[{"divider":{}}]}`, "title: is required"},
	{"long title", `{"id":"w","title":"` + long81 + `","size":"m","blocks":[{"divider":{}}]}`, "the limit is 80"},
	{"bad size", `{"id":"w","title":"T","size":"xl","blocks":[{"divider":{}}]}`, `size: is "s", "m" or "l"`},
	{"no blocks", `{"id":"w","title":"T","size":"m","blocks":[]}`, "at least one block"},
	{"too many blocks", widgetDoc(strings.TrimSuffix(strings.Repeat(`{"divider":{}},`, 33), ",")), "the limit is 32"},
	{"bad ref", widgetDoc(`{"stat":{"label":"a","value":{"$":"secrets.token"}}}`), "reference must look like"},
	{"ref extra key", widgetDoc(`{"stat":{"label":"a","value":{"$":"data.a","x":1}}}`), "must be a reference"},
	{"array value", widgetDoc(`{"stat":{"label":"a","value":[1]}}`), "a value is a string"},
	{"null value", widgetDoc(`{"stat":{"label":"a","value":null}}`), "a value is a string"},
	{"long stat value", widgetDoc(`{"stat":{"label":"a","value":"` + strings.Repeat("9", 25) + `"}}`), "the limit is 24"},
	{"md link", widgetDoc(`{"text":{"md":"see [here](https://example.dev)"}}`), "links, images, URLs and HTML"},
	{"md image", widgetDoc(`{"text":{"md":"![x](y)"}}`), "links, images, URLs and HTML"},
	{"md html", widgetDoc(`{"text":{"md":"<b>x</b>"}}`), "links, images, URLs and HTML"},
	{"md url", widgetDoc(`{"text":{"md":"go to javascript:alert(1)"}}`), "links, images, URLs and HTML"},
	{"md number", widgetDoc(`{"text":{"md":5}}`), "must be a string"},
	{"md too long", widgetDoc(`{"text":{"md":"` + strings.Repeat("a", 2001) + `"}}`), "the limit is 2000"},
	{"bad tone", widgetDoc(`{"text":{"md":"a","tone":"pink"}}`), `unknown tone "pink"`},
	{"progress string", widgetDoc(`{"progress":{"label":"L","value":"3","max":7}}`), "must be a number"},
	{"progress zero max", widgetDoc(`{"progress":{"label":"L","value":3,"max":0}}`), "must be positive"},
	{"tier fraction", widgetDoc(`{"tier":{"name":"G","progress":1.5}}`), "fraction from 0 to 1"},
	{"list too many", widgetDoc(`{"list":{"items":[` + strings.TrimSuffix(strings.Repeat(`{"title":"a"},`, 21), ",") + `]}}`), "the limit is 20"},
	{"list max", widgetDoc(`{"list":{"items":[],"max":21}}`), "is 0..20"},
	{"list no title", widgetDoc(`{"list":{"items":[{"subtitle":"a"}]}}`), "title: is required"},
	{"chart kind", widgetDoc(`{"chart":{"kind":"pie","series":[{"points":[1]}]}}`), `is "line", "bar" or "spark"`},
	{"chart series", widgetDoc(`{"chart":{"kind":"line","series":[{"points":[1]},{"points":[1]},{"points":[1]},{"points":[1]}]}}`), "needs 1..3 series"},
	{"chart points", widgetDoc(`{"chart":{"kind":"line","series":[{"points":[` + strings.TrimSuffix(strings.Repeat("1,", 61), ",") + `]}]}}`), "the limit is 60"},
	{"chart string points", widgetDoc(`{"chart":{"kind":"line","series":[{"points":["1"]}]}}`), "cannot unmarshal"},
	{"code format", widgetDoc(`{"code":{"format":"maxicode","text":"a"}}`), `unknown format "maxicode"`},
	{"code ec for ean", widgetDoc(`{"code":{"format":"ean13","text":"4006381333931","ecLevel":"H"}}`), "only for qr"},
	{"code version", widgetDoc(`{"code":{"format":"qr","text":"a","version":41}}`), "is 1..40"},
	{"code checksum", widgetDoc(`{"code":{"format":"ean13","text":"4006381333932"}}`), "ean13"},
	{"code number text", widgetDoc(`{"code":{"format":"qr","text":5}}`), "must be a string"},
	{"image both", widgetDoc(`{"image":{"app":"com.example.a","icon":"svg:a"}}`), "not both"},
	{"image bad app", widgetDoc(`{"image":{"app":"javascript:alert(1)"}}`), "package name"},
	{"image bad svg", widgetDoc(`{"image":{"icon":"https://example.dev/a.svg"}}`), `icon must be "svg:<name>"`},
	{"image empty", widgetDoc(`{"image":{}}`), `needs "app" or "icon"`},
	{"button run", widgetDoc(`{"button":{"label":"Go","run":"../x"}}`), "script slug must match"},
	{"button params array", widgetDoc(`{"button":{"label":"Go","run":"x","params":[1]}}`), "must be a JSON object"},
	{"nested row", widgetDoc(`{"row":{"blocks":[{"row":{"blocks":[{"divider":{}}]}}]}}`), "rows cannot be nested"},
	{"row too wide", widgetDoc(`{"row":{"blocks":[{"divider":{}},{"divider":{}},{"divider":{}},{"divider":{}},{"divider":{}}]}}`), "needs 1..4 blocks"},
	{"divider value", widgetDoc(`{"divider":{"x":1}}`), `unknown field "x"`},
	{"updated no at", widgetDoc(`{"updated":{}}`), "at: is required"},
	{"refresh too often", `{"id":"w","title":"T","size":"s","blocks":[{"divider":{}}],"refresh":{"run":"sync","every":"1m"}}`, "must be between"},
	{"refresh days overflow", `{"id":"w","title":"T","size":"s","blocks":[{"divider":{}}],"refresh":{"run":"sync","every":"213503982336d"}}`, "must be a duration"},
	{"refresh bad", `{"id":"w","title":"T","size":"s","blocks":[{"divider":{}}],"refresh":{"run":"sync","every":"often"}}`, "must be a duration"},
	{"control chars", `{"id":"w","title":"a\u0007b","size":"m","blocks":[{"divider":{}}]}`, "control characters"},
	{"wallet kind", `{"kind":"wallet","program":"","fields":{}}`, "program: is required"},
	{"wallet field name", walletDoc(`,"fields":{"Bad-Name":"x"}`), "field name"},
	{"wallet many fields", walletDoc(`,"fields":{"a":"1","b":"1","c":"1","d":"1","e":"1","f":"1","g":"1","h":"1","i":"1"}`), "the limit is 8"},
	{"wallet input", walletDoc(`,"actions":[{"label":"A","run":"a","input":{"kind":"voice"}}]`), `is "code", "text", "number" or "photo"`},
	{"wallet actions", walletDoc(`,"actions":[` + strings.TrimSuffix(strings.Repeat(`{"label":"A","run":"a"},`, 5), ",") + `]`), "the limit is 4"},
	{"wallet code", walletDoc(`,"code":{"format":"upca","text":"123"}`), "takes 11 digits"},
	{"wallet unknown", walletDoc(`,"color":"red"`), `unknown field "color"`},
}

func parseAny(doc string) error {
	kind, err := Kind([]byte(doc))
	if err != nil {
		return err
	}
	if kind == KindWallet {
		_, err = ParseWallet([]byte(doc))
	} else {
		_, err = ParseWidget([]byte(doc))
	}
	return err
}

func TestParseAndValidate(t *testing.T) {
	for _, tc := range corpus {
		t.Run(tc.name, func(t *testing.T) {
			err := parseAny(tc.doc)
			switch {
			case tc.err == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.err != "" && err == nil:
				t.Fatalf("expected an error with %q", tc.err)
			case tc.err != "" && !strings.Contains(err.Error(), tc.err):
				t.Fatalf("error %q does not mention %q", err, tc.err)
			}
		})
	}
}

var goOnly = map[string]bool{
	"md link": true, "md image": true, "md html": true, "md url": true,
	"code checksum": true, "code ec for ean": true, "code version": false,
	"wallet code": true, "control chars": true, "button params array": false,
	"too many blocks": false, "refresh too often": true, "refresh days overflow": true, "refresh bad": false,
	"image bad app": false, "chart string points": false,
}

func TestSchemaAgreesWithGo(t *testing.T) {
	for _, tc := range corpus {
		t.Run(tc.name, func(t *testing.T) {
			schemaErr := ValidateSchema([]byte(tc.doc))
			if tc.err == "" && schemaErr != nil {
				t.Fatalf("schema rejects a valid document: %v", schemaErr)
			}
			if tc.err != "" && schemaErr == nil && !goOnly[tc.name] {
				t.Fatalf("schema accepts a document Go rejects with %q", tc.err)
			}
		})
	}
	for _, f := range []string{"greenleaf", "parcelo", "showcase", "wallet-greenleaf", "wallet-parcelo"} {
		doc, err := os.ReadFile(filepath.Join("testdata", "fixtures", f+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateSchema(doc); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestSchemaCoversGoTypes(t *testing.T) {
	var s struct {
		Defs map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(Schema(), &s); err != nil {
		t.Fatal(err)
	}
	types := map[string]any{
		"widget": Widget{}, "wallet": Wallet{}, "icon": Icon{}, "refresh": Refresh{}, "block": Block{},
		"text": Text{}, "stat": Stat{}, "progress": Progress{}, "tier": Tier{}, "list": List{}, "listItem": ListItem{},
		"chart": Chart{}, "series": Series{}, "code": Code{}, "button": Button{}, "row": Row{}, "divider": Divider{},
		"updated": Updated{}, "action": Action{},
	}
	for def, v := range types {
		var want []string
		rt := reflect.TypeOf(v)
		for f := range rt.Fields() {
			want = append(want, strings.Split(f.Tag.Get("json"), ",")[0])
		}
		var got []string
		for k := range s.Defs[def].Properties {
			got = append(got, k)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("$defs/%s has %v, Go type has %v", def, got, want)
		}
	}
	var formatsInSchema struct {
		Enum []string `json:"enum"`
	}
	var full struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(Schema(), &full); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(full.Defs["format"], &formatsInSchema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(formatsInSchema.Enum, FormatNames()) {
		t.Errorf("schema formats %v, Go formats %v", formatsInSchema.Enum, FormatNames())
	}
}

func TestRoundTripJSON(t *testing.T) {
	for _, f := range []string{"greenleaf", "parcelo", "showcase"} {
		doc, err := os.ReadFile(filepath.Join("testdata", "fixtures", f+".json"))
		if err != nil {
			t.Fatal(err)
		}
		w, err := ParseWidget(doc)
		if err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		w2, err := ParseWidget(out)
		if err != nil {
			t.Fatalf("%s: re-parse: %v\n%s", f, err, out)
		}
		out2, err := json.Marshal(w2)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != string(out2) {
			t.Errorf("%s: round trip changed the widget", f)
		}
		if err := ValidateSchema(out); err != nil {
			t.Errorf("%s: marshalled widget fails the schema: %v", f, err)
		}
	}
}

func TestValidationErrorIsStructured(t *testing.T) {
	err := parseAny(widgetDoc(`{"stat":{"label":"","value":{"$":"nope"}}}`))
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) != 2 {
		t.Fatalf("got %v", err)
	}
	if ve.Problems[0].Path != "blocks[0].stat.label" || ve.Problems[1].Path != "blocks[0].stat.value" {
		t.Fatalf("paths %+v", ve.Problems)
	}
}

func TestDataResolution(t *testing.T) {
	d, err := ParseData([]byte(`{"a":{"b":7.5},"s":"x","items":[{"title":"` + long81 + `"},{"title":"b","icon":{"app":"bad pkg"}}],"pts":[1,"x",3]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.String(Ref("data.a.b")); got != "7.5" {
		t.Errorf("got %q", got)
	}
	if got := d.String(Ref("data.a.missing")); got != "" {
		t.Errorf("got %q", got)
	}
	if f, ok := d.Float(Ref("data.a.b")); !ok || f != 7.5 {
		t.Errorf("got %v %v", f, ok)
	}
	items := d.Items(Items{Ref: "data.items"}, 0)
	if len(items) != 2 || len([]rune(items[0].Title)) != MaxLabel || items[1].Icon != nil {
		t.Errorf("items %+v", items)
	}
	if pts := d.Points(Points{Ref: "data.pts"}); !slices.Equal(pts, []float64{1, 3}) {
		t.Errorf("points %v", pts)
	}
	if _, err := ParseData(make([]byte, MaxDataBytes+1)); err == nil {
		t.Error("expected a size error")
	}
}
