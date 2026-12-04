package tasks_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tasks"
	"github.com/holtdroid/molo/internal/vars"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func open(t *testing.T, mask func(string) string) (*tasks.Store, *clock) {
	t.Helper()
	d, err := db.OpenMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c := &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	return tasks.New(d, c.now, mask), c
}

func TestTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	s, c := open(t, nil)
	if _, err := s.Create(ctx, tasks.CreateInput{Title: " "}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("empty title = %v", err)
	}
	if _, err := s.Create(ctx, tasks.CreateInput{Title: strings.Repeat("x", 81)}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("long title = %v", err)
	}
	task, err := s.Create(ctx, tasks.CreateInput{Title: "Greenleaf  promos", Goal: "activate weekly promos", By: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if !tasks.IsID(task.ID) || task.Title != "Greenleaf promos" || task.Status != tasks.StatusOpen || task.CreatedBy != "claude" {
		t.Fatalf("task = %+v", task)
	}
	c.t = c.t.Add(time.Hour)
	done := tasks.StatusDone
	if _, err := s.Update(ctx, task.ID, tasks.UpdateInput{Status: &done}); err != nil {
		t.Fatal(err)
	}
	bad := "later"
	if _, err := s.Update(ctx, task.ID, tasks.UpdateInput{Status: &bad}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("bad status = %v", err)
	}
	c.t = c.t.Add(time.Hour)
	other, _ := s.Create(ctx, tasks.CreateInput{Title: "Parcelo tracking"})
	for _, tt := range []struct {
		status string
		want   []string
	}{
		{"", []string{other.ID}},
		{"done", []string{task.ID}},
		{"all", []string{other.ID, task.ID}},
	} {
		list, err := s.List(ctx, tt.status)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, l := range list {
			ids = append(ids, l.ID)
		}
		if strings.Join(ids, ",") != strings.Join(tt.want, ",") {
			t.Errorf("List(%q) = %v, want %v", tt.status, ids, tt.want)
		}
	}
	if _, err := s.Link(ctx, task.ID, tasks.Link{Ref: "greenleaf-promos"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(ctx, task.ID, tasks.Link{Kind: "file", Ref: "x"}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("bad link = %v", err)
	}
	got, _ := s.Get(ctx, task.ID)
	if len(got.Links) != 1 || got.Links[0] != (tasks.Link{Kind: "script", Ref: "greenleaf-promos"}) {
		t.Fatalf("links = %+v", got.Links)
	}
	if _, err := s.Unlink(ctx, task.ID, tasks.Link{Ref: "greenleaf-promos"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, task.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("deleted task = %v", err)
	}
}

func TestNotes(t *testing.T) {
	ctx := context.Background()
	s, c := open(t, nil)
	task, _ := s.Create(ctx, tasks.CreateInput{Title: "Promos"})
	pin := true
	pinned, err := s.Note(ctx, tasks.NoteInput{Task: task.ID, Text: "Offers tab is the second tab", Pin: &pin, Author: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	scratch, _ := s.Note(ctx, tasks.NoteInput{Task: task.ID, Text: "6 of 7 activated"})
	if _, err := s.Note(ctx, tasks.NoteInput{Task: task.ID, Text: ""}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("empty note = %v", err)
	}
	edited, err := s.Note(ctx, tasks.NoteInput{Task: task.ID, ID: scratch.ID, Text: "7 of 7 activated"})
	if err != nil || edited.Text != "7 of 7 activated" || edited.Pinned {
		t.Fatalf("edit = %+v, %v", edited, err)
	}
	got, _ := s.Get(ctx, task.ID)
	if got.Notes != 2 || got.Pinned == nil || got.Pinned.ID != pinned.ID {
		t.Fatalf("task = %+v", got)
	}
	c.t = c.t.Add(time.Minute)
	cleared, err := s.Clear(ctx, tasks.ClearInput{Task: task.ID, What: tasks.ClearNotes})
	if err != nil || cleared.Notes != 1 {
		t.Fatalf("clear = %+v, %v", cleared, err)
	}
	live, _ := s.Notes(ctx, task.ID, false)
	if len(live) != 1 || live[0].ID != pinned.ID {
		t.Fatalf("after clear = %+v", live)
	}
	all, _ := s.Notes(ctx, task.ID, true)
	if len(all) != 2 || all[1].DeletedAt == nil {
		t.Fatalf("with deleted = %+v", all)
	}
	if _, err := s.Note(ctx, tasks.NoteInput{Task: task.ID, ID: scratch.ID}); err != nil {
		t.Fatal(err)
	}
	if live, _ = s.Notes(ctx, task.ID, false); len(live) != 2 {
		t.Fatalf("restored = %+v", live)
	}
	if _, err := s.Clear(ctx, tasks.ClearInput{Task: task.ID, Note: pinned.ID}); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(tasks.DeletedNoteTTL + time.Hour)
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if all, _ = s.Notes(ctx, task.ID, true); len(all) != 1 || all[0].ID != scratch.ID {
		t.Fatalf("after purge = %+v", all)
	}
}

func TestObservationRetention(t *testing.T) {
	ctx := context.Background()
	s, c := open(t, nil)
	task, _ := s.Create(ctx, tasks.CreateInput{Title: "Promos"})
	keep := func(label string, image []byte) tasks.Observation {
		t.Helper()
		o, err := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: label, Device: "d1", Action: "state", Text: "{}", Image: image})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if _, err := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "", Action: "ui"}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("empty label = %v", err)
	}
	old := keep("old", nil)
	c.t = c.t.Add(tasks.ObservationTTL - time.Hour)
	for range tasks.MaxObservations {
		c.t = c.t.Add(time.Millisecond)
		keep("many", nil)
	}
	list, _ := s.Observations(ctx, tasks.ObservationsInput{Task: task.ID})
	if len(list) != tasks.MaxObservations {
		t.Fatalf("count cap: %d observations", len(list))
	}
	for _, o := range list {
		if o.ID == old.ID {
			t.Fatal("the oldest observation survived the count cap")
		}
	}
	c.t = c.t.Add(time.Second)
	big := make([]byte, tasks.MaxImage)
	for range 6 {
		c.t = c.t.Add(time.Millisecond)
		keep("shot", big)
	}
	list, _ = s.Observations(ctx, tasks.ObservationsInput{Task: task.ID})
	var total int64
	shots := 0
	for _, o := range list {
		total += o.Bytes
		if o.Image {
			shots++
		}
	}
	if total > tasks.MaxTaskBytes || shots != 4 {
		t.Fatalf("byte cap: %d bytes, %d images", total, shots)
	}
	if _, err := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "huge", Action: "screen", Image: make([]byte, tasks.MaxImage+1)}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("huge image = %v", err)
	}
	c.t = c.t.Add(tasks.ObservationTTL + time.Hour)
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Observations(ctx, tasks.ObservationsInput{Task: task.ID}); len(list) != 0 {
		t.Fatalf("after ttl: %d observations", len(list))
	}
}

func TestObservationsAndCompare(t *testing.T) {
	ctx := context.Background()
	s, c := open(t, nil)
	task, _ := s.Create(ctx, tasks.CreateInput{Title: "Promos"})
	monday := "<untrusted source=\"screen\">\napp/.Main · rot=0 · gen=1 · nodes=2/9\n[e1] btn \"Activate\"\n[e2] txt \"7 offers\"\n</untrusted>"
	first, err := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "offers", Action: "ui", Device: "d1", Text: monday, Image: []byte{1, 2}, MIME: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(72 * time.Hour)
	now := strings.Replace(monday, `"7 offers"`, `"5 offers"`, 1)
	second, _ := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "offers", Action: "ui", Device: "d1", Text: now})
	cmp, err := s.Compare(ctx, task.ID, first.ID, "offers")
	if err != nil {
		t.Fatal(err)
	}
	if cmp.B.ID != second.ID || !strings.Contains(cmp.Diff, `- [e2] txt "7 offers"`) || !strings.Contains(cmp.Diff, `+ [e2] txt "5 offers"`) {
		t.Fatalf("compare = %+v", cmp)
	}
	since, _ := s.Observations(ctx, tasks.ObservationsInput{Task: task.ID, Since: c.t.Add(-time.Hour)})
	if len(since) != 1 || since[0].ID != second.ID || since[0].Text != "" {
		t.Fatalf("since = %+v", since)
	}
	img, mime, err := s.Image(ctx, task.ID, first.ID)
	if err != nil || mime != "image/png" || len(img) != 2 {
		t.Fatalf("image = %v %q %v", img, mime, err)
	}
	if _, _, err := s.Image(ctx, task.ID, second.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("no image = %v", err)
	}
	cleared, err := s.Clear(ctx, tasks.ClearInput{Task: task.ID, What: tasks.ClearObservation, Before: c.t.Add(-time.Hour)})
	if err != nil || cleared.Observations != 1 {
		t.Fatalf("clear before = %+v, %v", cleared, err)
	}
	west := time.FixedZone("west", -5*3600)
	cleared, err = s.Clear(ctx, tasks.ClearInput{Task: task.ID, What: tasks.ClearObservation, Before: c.t.Add(time.Hour).In(west)})
	if err != nil || cleared.Observations != 1 {
		t.Fatalf("clear before in another zone = %+v, %v", cleared, err)
	}
	third, _ := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "o_screen", Action: "ui", Text: now})
	if o, err := s.Observation(ctx, task.ID, "o_screen"); err != nil || o.ID != third.ID {
		t.Fatalf("label starting with o_ = %+v, %v", o, err)
	}
	if err := s.DeleteObservation(ctx, task.ID, third.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMasking(t *testing.T) {
	ctx := context.Background()
	m := vars.NewMasker([]string{"hunter2-secret"})
	s, _ := open(t, m.Mask)
	task, err := s.Create(ctx, tasks.CreateInput{Title: "login with hunter2-secret", Goal: "password hunter2-secret"})
	if err != nil {
		t.Fatal(err)
	}
	n, _ := s.Note(ctx, tasks.NoteInput{Task: task.ID, Text: "typed aHVudGVyMi1zZWNyZXQ= into the field"})
	o, _ := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "login", Action: "ui", Text: `[e3] edit "hunter2-secret"`})
	stored, _ := s.Observation(ctx, task.ID, o.ID)
	for _, text := range []string{task.Title, task.Goal, n.Text, stored.Text} {
		if strings.Contains(text, "hunter2") || strings.Contains(text, "aHVudGVy") || !strings.Contains(text, vars.Masked) {
			t.Errorf("not masked: %q", text)
		}
	}
}

func TestMaskingSecretsAddedLater(t *testing.T) {
	ctx := context.Background()
	m := vars.NewMasker(nil)
	s, _ := open(t, func(text string) string { return m.Mask(text) })
	task, _ := s.Create(ctx, tasks.CreateInput{Title: "Promo code SPRING-2026"})
	n, _ := s.Note(ctx, tasks.NoteInput{Task: task.ID, Text: "code SPRING-2026 works"})
	o, _ := s.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "promo", Action: "ui", Text: `[e1] txt "SPRING-2026"`})
	m = vars.NewMasker([]string{"SPRING-2026"})
	got, _ := s.Get(ctx, task.ID)
	notes, _ := s.Notes(ctx, task.ID, false)
	obs, _ := s.Observation(ctx, task.ID, o.ID)
	for _, text := range []string{got.Title, notes[0].Text, obs.Text} {
		if strings.Contains(text, "SPRING") {
			t.Errorf("not masked on read: %q", text)
		}
	}
	if notes[0].ID != n.ID {
		t.Fatal("wrong note")
	}
}
