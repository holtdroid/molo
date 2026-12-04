package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/mcp"
	"github.com/holtdroid/molo/internal/provider"
	"github.com/holtdroid/molo/internal/tasks"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/vars"
)

func newTasksEnv(t *testing.T, secrets ...string) (*env, *tasks.Store) {
	t.Helper()
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	base, err := provider.StartFake(t.Context(), 4, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	mask := vars.NewMasker(secrets).Mask
	e := &env{t: t, tokens: tokens.New(d, nil, nil), hub: activity.New(0, nil), agent: &recorder{}}
	e.devices = devices.New(contract.NewProviderClient(base, nil), devices.Options{})
	srv := mcp.New(mcp.Options{
		Tokens: e.tokens, Devices: e.devices, Activity: e.hub, Poll: 10 * time.Millisecond, HTTP: &http.Client{Transport: e.agent}, Mask: mask,
	})
	store := tasks.New(d, nil, mask)
	srv.AttachTasks(store)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	e.url = ts.URL
	return e, store
}

func decode[T any](t *testing.T, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &v); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return v
}

func TestTasks(t *testing.T) {
	ctx := context.Background()
	e, store := newTasksEnv(t, "Welcome back")
	d := e.device(devices.ModeAlwaysOn)
	cs := e.connect(e.token(tokens.PresetAssistant))
	studio := func(args map[string]any) (string, bool) {
		t.Helper()
		text, isErr, _ := call(t, cs, "molo_studio", args)
		return text, isErr
	}

	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{"topic": "multi-day-task"}); isErr || !strings.Contains(text, "task.compare") {
		t.Fatalf("help: %s", text)
	}
	if text, isErr, _ := call(t, cs, "molo_help", map[string]any{}); isErr || !strings.Contains(text, "task.note") || strings.Contains(text, "script.save") {
		t.Fatalf("catalog: %s", text)
	}
	if text, isErr := studio(map[string]any{"action": "script.list"}); !isErr || !strings.Contains(text, "not available") {
		t.Fatalf("scripts without studio: %s", text)
	}

	text, isErr := studio(map[string]any{"action": "task.create", "title": "Sign in daily", "goal": "stay signed in to the test app"})
	if isErr {
		t.Fatalf("create: %s", text)
	}
	id := decode[struct{ Task tasks.Task }](t, text).Task.ID

	keepErrors := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no task", map[string]any{"action": "ui", "keep": "welcome"}, "keep needs task"},
		{"unknown task", map[string]any{"action": "ui", "keep": "welcome", "task": "t_000000000000"}, "no task"},
		{"image of a tree", map[string]any{"action": "ui", "keep": "welcome", "task": id, "keepImage": true}, "only with action screen"},
		{"bad label", map[string]any{"action": "ui", "keep": "<b>", "task": id}, "not kept"},
	}
	for _, tt := range keepErrors {
		t.Run(tt.name, func(t *testing.T) {
			if text, _, _ := call(t, cs, "molo_look", tt.args); !strings.Contains(text, tt.want) {
				t.Fatalf("%s", text)
			}
		})
	}

	text, isErr, _ = call(t, cs, "molo_look", map[string]any{"action": "ui", "task": id, "keep": "welcome"})
	if isErr || !strings.Contains(text, `"kept"`) || strings.Contains(text, "Welcome back") {
		t.Fatalf("keep: %s", text)
	}
	list, _ := store.Observations(ctx, tasks.ObservationsInput{Task: id})
	if len(list) != 1 || list[0].Device != d.ID || list[0].Action != "ui" || !strings.HasPrefix(list[0].Author, "Claude assistant") {
		t.Fatalf("observations = %+v", list)
	}
	first, _ := store.Observation(ctx, id, list[0].ID)
	if strings.Contains(first.Text, "Welcome back") || !strings.Contains(first.Text, vars.Masked) || !strings.Contains(first.Text, "Sign in") {
		t.Fatalf("stored observation is not masked: %s", first.Text)
	}

	text, isErr, _ = call(t, cs, "molo_do", map[string]any{
		"task": id, "steps": []any{
			map[string]any{"type": "me@example.com", "into": "desc=Email address"},
			map[string]any{"tap": "role=button[name~=sign]"},
			map[string]any{"wait_for": "text~=balance"},
		},
	})
	if isErr {
		t.Fatalf("do: %s", text)
	}
	for _, ev := range e.hub.Since(d.ID, 0) {
		if ev.Task != "Sign in daily" {
			t.Fatalf("banner %q", ev.Task)
		}
	}
	if _, isErr, _ := call(t, cs, "molo_look", map[string]any{"action": "ui", "task": id, "keep": "welcome"}); isErr {
		t.Fatal("second keep failed")
	}
	_, isErr, content := call(t, cs, "molo_look", map[string]any{"action": "screen", "task": id, "keep": "home shot", "keepImage": true, "maxSize": 256.0})
	if isErr || len(content) != 3 {
		t.Fatalf("screen keep: %+v", content)
	}
	if _, mime, err := store.Image(ctx, id, func() string {
		o, _ := store.Observation(ctx, id, "home shot")
		return o.ID
	}()); err != nil || !strings.HasPrefix(mime, "image/") {
		t.Fatalf("kept image: %q %v", mime, err)
	}

	text, isErr = studio(map[string]any{"action": "task.compare", "id": id, "a": first.ID, "b": "welcome"})
	if isErr || !strings.Contains(text, "Balance: 100.00") || !strings.Contains(text, "<untrusted") {
		t.Fatalf("compare: %s", text)
	}
	text, isErr = studio(map[string]any{"action": "task.observations", "id": id, "observation": "home shot"})
	if isErr || !strings.Contains(text, `"image":true`) || strings.Contains(text, "base64") {
		t.Fatalf("observation: %s", text)
	}
	text, isErr = studio(map[string]any{"action": "task.observations", "id": id, "label": "welcome", "since": "1h"})
	if isErr || strings.Count(text, `"id":"o_`) != 2 {
		t.Fatalf("observations: %s", text)
	}

	text, isErr = studio(map[string]any{"action": "task.note", "id": id, "text": "Sign in is on the first screen", "pin": true})
	if isErr {
		t.Fatalf("note: %s", text)
	}
	pinned := decode[struct{ Note tasks.Note }](t, text).Note
	text, _ = studio(map[string]any{"action": "task.note", "id": id, "text": "typed Welcome back once"})
	scratch := decode[struct{ Note tasks.Note }](t, text).Note
	if strings.Contains(scratch.Text, "Welcome back") {
		t.Fatalf("note not masked: %s", scratch.Text)
	}
	if text, isErr = studio(map[string]any{"action": "task.note", "id": id, "noteId": scratch.ID, "text": "edited"}); isErr || !strings.Contains(text, `"text":"edited"`) {
		t.Fatalf("edit: %s", text)
	}
	if text, isErr = studio(map[string]any{"action": "task.clear", "id": id, "what": "notes"}); isErr || !strings.Contains(text, `"notes":1`) {
		t.Fatalf("clear: %s", text)
	}
	if text, isErr = studio(map[string]any{"action": "task.notes", "id": id, "deleted": true}); isErr || strings.Count(text, `"id":"n_`) != 2 {
		t.Fatalf("notes: %s", text)
	}
	if text, isErr = studio(map[string]any{"action": "task.link", "id": id, "ref": "sign-in"}); isErr || !strings.Contains(text, `"ref":"sign-in"`) {
		t.Fatalf("link: %s", text)
	}
	text, isErr = studio(map[string]any{"action": "task.get", "id": id})
	got := decode[struct {
		Task         tasks.Task
		Notes        []tasks.Note
		Observations []tasks.Observation
	}](t, text)
	if isErr || got.Task.Pinned == nil || got.Task.Pinned.ID != pinned.ID || len(got.Notes) != 1 || len(got.Observations) != 3 {
		t.Fatalf("get: %s", text)
	}

	text, _, _ = call(t, cs, "molo_look", map[string]any{"action": "devices"})
	if !strings.Contains(text, `"openTasks"`) || !strings.Contains(text, "Sign in is on the first screen") {
		t.Fatalf("devices: %s", text)
	}

	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "task.list"}); isErr || !strings.Contains(text, id) {
		t.Fatalf("viewer list: %s", text)
	}
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "task.note", "id": id, "text": "x"}); !isErr || !strings.Contains(text, "studio.write") {
		t.Fatalf("viewer note: %s", text)
	}
	if text, isErr, _ := call(t, viewer, "molo_look", map[string]any{"action": "state", "task": id, "keep": "state"}); !isErr || !strings.Contains(text, "studio.write") {
		t.Fatalf("viewer keep: %s", text)
	}

	if text, isErr = studio(map[string]any{"action": "task.update", "id": id, "status": "done"}); isErr || !strings.Contains(text, `"status":"done"`) {
		t.Fatalf("update: %s", text)
	}
	if text, _ = studio(map[string]any{"action": "task.list"}); strings.Contains(text, id) {
		t.Fatalf("done task listed by default: %s", text)
	}
	if text, isErr = studio(map[string]any{"action": "task.clear", "id": id, "what": "observations", "before": "bad"}); !isErr || !strings.Contains(text, "before") {
		t.Fatalf("bad before: %s", text)
	}
	if text, isErr = studio(map[string]any{"action": "task.clear", "id": id, "what": "all"}); isErr || !strings.Contains(text, `"observations":3`) {
		t.Fatalf("clear all: %s", text)
	}
}

func TestTaskObservationsFollowDeviceAllowlist(t *testing.T) {
	ctx := context.Background()
	e, _ := newTasksEnv(t)
	d1 := e.device(devices.ModeAlwaysOn)
	d2 := e.device(devices.ModeAlwaysOn)
	owner := e.connect(e.token(tokens.PresetAssistant))
	text, isErr, _ := call(t, owner, "molo_studio", map[string]any{"action": "task.create", "title": "Watch", "goal": "two devices"})
	if isErr {
		t.Fatalf("create: %s", text)
	}
	id := decode[struct{ Task tasks.Task }](t, text).Task.ID
	for _, d := range []devices.Device{d1, d2} {
		if text, isErr, _ := call(t, owner, "molo_look", map[string]any{"action": "ui", "device": d.ID, "task": id, "keep": "seen-" + d.ID}); isErr {
			t.Fatalf("keep: %s", text)
		}
	}
	_, secret, err := e.tokens.CreateWith(ctx, tokens.CreateInput{Name: "narrow", Preset: tokens.PresetAssistant, Devices: []string{d1.ID}})
	if err != nil {
		t.Fatal(err)
	}
	cs := e.connect(secret)
	for _, args := range []map[string]any{
		{"action": "task.get", "id": id},
		{"action": "task.observations", "id": id},
	} {
		text, isErr, _ := call(t, cs, "molo_studio", args)
		if isErr || !strings.Contains(text, "seen-"+d1.ID) || strings.Contains(text, d2.ID) {
			t.Fatalf("%v: %s", args, text)
		}
	}
	for _, args := range []map[string]any{
		{"action": "task.observations", "id": id, "observation": "seen-" + d2.ID},
		{"action": "task.compare", "id": id, "a": "seen-" + d1.ID, "b": "seen-" + d2.ID},
	} {
		if text, isErr, _ := call(t, cs, "molo_studio", args); !isErr || !strings.Contains(text, "no observation") {
			t.Fatalf("%v: %s", args, text)
		}
	}
}
