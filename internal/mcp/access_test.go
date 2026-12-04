package mcp_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/tokens"
)

func toolNames(t *testing.T, e *env, secret string) []string {
	t.Helper()
	list, err := e.connect(secret).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestTokenCapabilities(t *testing.T) {
	ctx := context.Background()
	e := newStudioEnv(t)
	tests := []struct {
		name  string
		in    tokens.CreateInput
		tools []string
	}{
		{"automation", tokens.CreateInput{Name: "cron", Preset: tokens.PresetAutomation}, []string{"molo_help", "molo_look", "molo_studio"}},
		{"screen only", tokens.CreateInput{Name: "eyes", Capabilities: []tokens.Capability{tokens.CapScreen}}, []string{"molo_help", "molo_look"}},
		{"input without screen", tokens.CreateInput{Name: "hands", Capabilities: []tokens.Capability{tokens.CapInput}}, []string{"molo_do", "molo_help"}},
		{"notify only", tokens.CreateInput{Name: "bell", Capabilities: []tokens.Capability{tokens.CapNotify}}, []string{"molo_help", "molo_studio"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tok, secret, err := e.tokens.CreateWith(ctx, tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := toolNames(t, e, secret); !slices.Equal(got, tt.tools) {
				t.Fatalf("tools = %v", got)
			}
			if _, err := e.tokens.SetAccess(ctx, tok.ID, tokens.Access{Capabilities: tokens.PresetAssistant.Capabilities()}); err != nil {
				t.Fatal(err)
			}
			if got := toolNames(t, e, secret); !slices.Equal(got, []string{"molo_do", "molo_help", "molo_look", "molo_studio"}) {
				t.Fatalf("tools after widening = %v", got)
			}
		})
	}
	_, secret, _ := e.tokens.CreateWith(ctx, tokens.CreateInput{Name: "cron2", Preset: tokens.PresetAutomation})
	cs := e.connect(secret)
	for _, action := range []string{"script.save", "task.create", "schedule.add", "wallet.save"} {
		if text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": action}); !isErr || !strings.Contains(text, "capability") {
			t.Fatalf("automation %s: %s", action, text)
		}
	}
}

func TestDeviceAllowlist(t *testing.T) {
	ctx := context.Background()
	e := newStudioEnv(t)
	d1 := e.device(devices.ModeAlwaysOn)
	d2 := e.device(devices.ModeOnDemand)
	owner := e.connect(e.token(tokens.PresetAssistant))
	if text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.save", "slug": "sign-in", "files": map[string]any{"main.ts": signIn}, "note": "first"}); isErr {
		t.Fatalf("save: %s", text)
	}
	text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "params": map[string]any{"email": "a@example.com"}, "device": d2.ID})
	if isErr {
		t.Fatalf("run on d2: %s", text)
	}
	var started struct {
		Run runs.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &started); err != nil {
		t.Fatal(err)
	}

	_, secret, err := e.tokens.CreateWith(ctx, tokens.CreateInput{Name: "narrow", Preset: tokens.PresetAssistant, Devices: []string{d1.ID}})
	if err != nil {
		t.Fatal(err)
	}
	cs := e.connect(secret)
	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "devices"})
	if isErr || !strings.Contains(text, d1.ID) || strings.Contains(text, d2.ID) {
		t.Fatalf("devices: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "activity"}); isErr {
		t.Fatalf("the only allowed device needs no name: %s", text)
	}
	denied := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"molo_look", map[string]any{"action": "state", "device": d2.ID}, "no such device"},
		{"molo_look", map[string]any{"action": "activity", "device": d2.Name}, "no such device"},
		{"molo_do", map[string]any{"device": d2.ID, "steps": []any{map[string]any{"home": true}}}, "no such device"},
		{"molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "device": d2.ID}, "no such device"},
		{"molo_studio", map[string]any{"action": "schedule.add", "slug": "sign-in", "every": "6h", "device": d2.ID, "note": "x"}, "no such device"},
		{"molo_studio", map[string]any{"action": "script.log", "run": started.Run.ID}, "no such run"},
	}
	for _, tt := range denied {
		text, isErr, _ := call(t, cs, tt.tool, tt.args)
		if !isErr || !strings.Contains(text, tt.want) || strings.Contains(text, "("+d2.ID) {
			t.Fatalf("%s %v: %s", tt.tool, tt.args, text)
		}
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.log", "slug": "sign-in"})
	if isErr || strings.Contains(text, started.Run.ID) {
		t.Fatalf("log lists another device's run: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "schedule.add", "slug": "sign-in", "every": "6h", "note": "x", "params": map[string]any{"email": "a@example.com"}})
	if isErr || !strings.Contains(text, `"device":"`+d1.ID+`"`) {
		t.Fatalf("schedule without device lands on the allowed one: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.run", "slug": "sign-in", "params": map[string]any{"email": "a@example.com"}})
	if isErr || !strings.Contains(text, d1.ID) {
		t.Fatalf("run on the allowed device: %s", text)
	}
}
