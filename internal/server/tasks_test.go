package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/db"
	"github.com/holtdroid/molo/internal/tasks"
	"github.com/holtdroid/molo/internal/vars"
)

func TestTasks(t *testing.T) {
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/tasks", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)
	b.expect(b.do(http.MethodPut, "/api/v1/variables/PROMO", map[string]any{"kind": "secret", "value": secretValue}), http.StatusOK)

	b.expect(b.do(http.MethodPost, "/api/v1/tasks", map[string]any{"title": ""}), http.StatusUnprocessableEntity)
	rec := b.do(http.MethodPost, "/api/v1/tasks", map[string]any{"title": "Greenleaf promos", "goal": "activate the weekly promos"})
	b.expect(rec, http.StatusCreated)
	task := decode[tasks.Task](t, rec)

	ctx := context.Background()
	store := h.app.opts.Tasks
	obs, err := store.Keep(ctx, tasks.KeepInput{Task: task.ID, Label: "offers", Action: "screen", Text: "code " + secretValue, Image: []byte{0xff, 0xd8}, MIME: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Link(ctx, task.ID, tasks.Link{Ref: "greenleaf-promos"}); err != nil {
		t.Fatal(err)
	}

	finished := h.now
	if err := h.app.DB.CreateScriptRun(ctx, db.CreateScriptRunParams{ID: "r_leak", Slug: "greenleaf-promos", StartedBy: "owner", StartedAt: h.now}); err != nil {
		t.Fatal(err)
	}
	if err := h.app.DB.FinishScriptRun(ctx, db.FinishScriptRunParams{
		ID: "r_leak", Status: "failed", Error: "login " + secretValue, Result: `{"code":"` + secretValue + `"}`, Log: "[]", FinishedAt: &finished,
	}); err != nil {
		t.Fatal(err)
	}

	rec = b.do(http.MethodPost, "/api/v1/tasks/"+task.ID+"/notes", map[string]any{"text": "Offers is the second tab", "pinned": true})
	b.expect(rec, http.StatusCreated)
	note := decode[tasks.Note](t, rec)
	b.expect(b.do(http.MethodPatch, "/api/v1/tasks/"+task.ID+"/notes/"+note.ID, map[string]any{"pinned": false}), http.StatusOK)
	b.expect(b.do(http.MethodDelete, "/api/v1/tasks/"+task.ID+"/notes/"+note.ID, nil), http.StatusNoContent)

	rec = b.do(http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	b.expect(rec, http.StatusOK)
	detail := decode[TaskDetail](t, rec)
	if len(detail.Notes) != 0 || len(detail.Cleared) != 1 || len(detail.Observations) != 1 || !detail.Observations[0].Image ||
		len(detail.Task.Links) != 1 || len(detail.Runs) != 1 {
		t.Fatalf("detail = %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), secretValue) || detail.Runs[0].Error != "login "+vars.Masked {
		t.Fatalf("run leaks the secret: %s", rec.Body)
	}
	b.expect(b.do(http.MethodPatch, "/api/v1/tasks/"+task.ID+"/notes/"+note.ID, map[string]any{}), http.StatusOK)

	rec = b.do(http.MethodGet, "/api/v1/tasks/"+task.ID+"/observations/"+obs.ID, nil)
	b.expect(rec, http.StatusOK)
	if got := decode[tasks.Observation](t, rec); got.Text != "code "+vars.Masked {
		t.Fatalf("observation text = %q", got.Text)
	}
	rec = b.do(http.MethodGet, "/api/v1/tasks/"+task.ID+"/observations/"+obs.ID+"/image", nil)
	b.expect(rec, http.StatusOK)
	if rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() != 2 {
		t.Fatalf("image = %v %d", rec.Header(), rec.Body.Len())
	}
	anon.expect(anon.do(http.MethodGet, "/api/v1/tasks/"+task.ID+"/observations/"+obs.ID+"/image", nil), http.StatusUnauthorized)
	b.expect(b.do(http.MethodGet, "/api/v1/tasks/"+task.ID+"/compare?a="+obs.ID+"&b=offers", nil), http.StatusOK)

	b.expect(b.do(http.MethodPatch, "/api/v1/tasks/"+task.ID, map[string]any{"status": "later"}), http.StatusUnprocessableEntity)
	b.expect(b.do(http.MethodPatch, "/api/v1/tasks/"+task.ID, map[string]any{"status": "done"}), http.StatusOK)
	rec = b.do(http.MethodGet, "/api/v1/tasks", nil)
	b.expect(rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), task.ID) {
		t.Fatalf("done task in the default list: %s", rec.Body)
	}
	rec = b.do(http.MethodGet, "/api/v1/tasks?status=all", nil)
	if !strings.Contains(rec.Body.String(), task.ID) {
		t.Fatalf("all: %s", rec.Body)
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/tasks/"+task.ID+"/observations/"+obs.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/tasks/"+task.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodGet, "/api/v1/tasks/"+task.ID, nil), http.StatusNotFound)
}
