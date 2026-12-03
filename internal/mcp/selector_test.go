package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

const pkg = "com.example.shop"

var screen = contract.UIHierarchy{Package: pkg, Activity: ".Promo", Nodes: []contract.UINode{
	{Parent: -1, Class: "android.widget.FrameLayout", Enabled: true, W: 1080, H: 2400},
	{Parent: 0, Class: "android.widget.LinearLayout", ResourceID: pkg + ":id/card_milk", Clickable: true, Enabled: true, Y: 200, W: 1080, H: 400},
	{Parent: 1, Class: "android.widget.TextView", Text: "Молоко 3,2%", Enabled: true, X: 40, Y: 220, W: 600, H: 60},
	{Parent: 1, Class: "android.widget.Button", ResourceID: pkg + ":id/activate", Text: "Активировать", Clickable: true, Enabled: true, X: 40, Y: 480, W: 400, H: 100},
	{Parent: 0, Class: "android.widget.LinearLayout", ResourceID: pkg + ":id/card_bread", Clickable: true, Enabled: true, Y: 700, W: 1080, H: 400},
	{Parent: 4, Class: "android.widget.TextView", Text: "Хлеб", Enabled: true, X: 40, Y: 720, W: 600, H: 60},
	{Parent: 4, Class: "android.widget.Button", ResourceID: pkg + ":id/activate", Text: "Активировать", Clickable: true, Enabled: true, X: 40, Y: 980, W: 400, H: 100},
	{Parent: 0, Class: "android.widget.EditText", ResourceID: pkg + ":id/search", Description: "Search", Clickable: true, Enabled: true, X: 40, Y: 1200, W: 1000, H: 100},
	{Parent: 0, Class: "android.widget.ImageButton", Description: "Корзина", Clickable: true, Enabled: true, X: 900, Y: 40, W: 120, H: 120},
}}

func TestSelectors(t *testing.T) {
	tests := []struct {
		sel   string
		wantY int
		err   error
	}{
		{"Активировать", 530, nil},
		{"text=активировать", 530, nil},
		{"text=  Хлеб ", 750, nil},
		{"text~=молок", 250, nil},
		{"text=/хл[еe]б/i", 750, nil},
		{"id=activate >> nth=1", 1030, nil},
		{"id=activate >> nth=-1", 1030, nil},
		{"id=" + pkg + ":id/search", 1250, nil},
		{"desc=корзина", 100, nil},
		{"desc~=корз", 100, nil},
		{"Корзина", 100, nil},
		{"role=textbox", 1250, nil},
		{"role=button[name~=актив]", 530, nil},
		{"role=button[name=Корзина]", 100, nil},
		{"id=card_bread >> text=Активировать", 1030, nil},
		{"id=card_milk >> role=button[name=Активировать]", 530, nil},
		{"text~=Молоко >> role=button", 0, errNoMatch},
		{"text=Активировать >> near=desc=Search", 1030, nil},
		{"at=10,20", 20, nil},
		{"id=activate >> nth=5", 0, errNoMatch},
		{"text=Скидки", 0, errNoMatch},
		{"css=.promo button", 0, errSelector},
		{"role=slider", 0, errSelector},
		{"nth=1", 0, errSelector},
		{"at=x,1", 0, errSelector},
		{"", 0, errSelector},
	}
	for _, tt := range tests {
		t.Run(tt.sel, func(t *testing.T) {
			sel, err := ParseSelector(tt.sel)
			if err == nil {
				var got Target
				got, err = sel.Resolve(screen)
				if err == nil && got.Y != tt.wantY {
					t.Fatalf("y = %d, want %d (%s)", got.Y, tt.wantY, got.Describe())
				}
			}
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
		})
	}
}

func TestSelectorHint(t *testing.T) {
	sel, err := ParseSelector("text=Активировать скидку")
	if err != nil {
		t.Fatal(err)
	}
	_, err = sel.Resolve(screen)
	if err == nil || !strings.Contains(err.Error(), `similar: e`) || !strings.Contains(err.Error(), `text="Активировать"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseSteps(t *testing.T) {
	tests := []struct {
		name string
		step map[string]any
		verb string
		err  string
	}{
		{"tap", map[string]any{"tap": "Активировать", "note": "активирую"}, "tap", ""},
		{"tap point", map[string]any{"tap": []any{540.0, 1820.0}}, "tap", ""},
		{"tap at", map[string]any{"tap": "at=540,1820"}, "tap", ""},
		{"tap fallbacks", map[string]any{"tap": []any{"id=go", "text=Go"}}, "tap", ""},
		{"long press", map[string]any{"long_press": "e3"}, "long_press", ""},
		{"swipe dir", map[string]any{"swipe": "up", "distance": 0.8}, "swipe", ""},
		{"swipe from to", map[string]any{"swipe": map[string]any{"from": "e1", "to": []any{10.0, 10.0}}}, "swipe", ""},
		{"swipe bad dir", map[string]any{"swipe": "sideways"}, "", "direction"},
		{"type", map[string]any{"type": "hello", "into": "role=textbox", "submit": true}, "type", ""},
		{"type empty", map[string]any{"type": ""}, "", "1 to 4096"},
		{"key", map[string]any{"key": "Enter"}, "key", ""},
		{"key bad", map[string]any{"key": "rm -rf"}, "", "key"},
		{"back", map[string]any{"back": true}, "back", ""},
		{"launch", map[string]any{"launch": "com.android.settings"}, "launch", ""},
		{"launch injection", map[string]any{"launch": "com.x; reboot"}, "", "package name"},
		{"open package", map[string]any{"open": "com.android.chrome"}, "launch", ""},
		{"open url", map[string]any{"open": "https://example.com"}, "open_url", ""},
		{"open_url file", map[string]any{"open_url": "file:///sdcard/x"}, "", "not allowed"},
		{"wait_for gone", map[string]any{"wait_for": "text=Loading", "gone": true}, "wait_for", ""},
		{"wait alias ms", map[string]any{"wait": map[string]any{"ms": 300.0}}, "wait_for", ""},
		{"two verbs", map[string]any{"tap": "a", "back": true}, "", "one verb"},
		{"no verb", map[string]any{"note": "x"}, "", "no verb"},
		{"unknown option", map[string]any{"tap": "a", "into": "b"}, "", "does not take"},
		{"css", map[string]any{"tap": "css=button"}, "", "not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, err := parseStep(tt.step)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || st.verb != tt.verb {
				t.Fatalf("step = %+v, %v", st, err)
			}
		})
	}
	if _, err := parseSteps(make([]map[string]any, maxSteps+1)); err == nil {
		t.Fatal("too many steps")
	}
}
