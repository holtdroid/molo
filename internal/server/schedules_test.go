package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/notify"
	"github.com/holtdroid/molo/internal/scheduler"
	"github.com/holtdroid/molo/internal/studio"
	"github.com/holtdroid/molo/internal/vars"
)

const scheduledScript = `export const meta = { name: "Weekly promo" } as const satisfies Meta

// Logs once; safe to rerun
export async function run() { log("promo") }
`

func TestSchedules(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/schedules", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)
	if res, err := h.app.Studio.Save(studio.SaveInput{Slug: "promo", Files: map[string]string{"main.ts": scheduledScript}, Note: "first"}); err != nil || !res.Saved {
		t.Fatalf("save: %+v, %v", res, err)
	}
	sc, err := h.app.opts.Scheduler.Create(ctx, scheduler.CreateInput{Slug: "promo", Kind: "every", Expr: "6h", By: "Claude"})
	if err != nil {
		t.Fatal(err)
	}
	rec := b.do(http.MethodGet, "/api/v1/schedules?slug=promo", nil)
	b.expect(rec, http.StatusOK)
	list := decode[[]scheduler.Schedule](t, rec)
	if len(list) != 1 || list[0].State != scheduler.StatePending || list[0].Script != "Weekly promo" || list[0].Rev == "" {
		t.Fatalf("list = %s", rec.Body)
	}
	seen := list[0].Rev
	b.expect(b.do(http.MethodPost, "/api/v1/schedules/"+sc.ID+"/approve", map[string]any{}), http.StatusUnprocessableEntity)
	if res, err := h.app.Studio.Save(studio.SaveInput{Slug: "promo", Files: map[string]string{"main.ts": strings.Replace(scheduledScript, `log("promo")`, `log("changed")`, 1)}, Note: "second"}); err != nil || !res.Saved {
		t.Fatalf("save: %+v, %v", res, err)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/schedules/"+sc.ID+"/approve", map[string]any{"rev": seen}), http.StatusConflict)
	rec = b.do(http.MethodGet, "/api/v1/schedules?slug=promo", nil)
	seen = decode[[]scheduler.Schedule](t, rec)[0].Rev
	rec = b.do(http.MethodPost, "/api/v1/schedules/"+sc.ID+"/approve", map[string]any{"rev": seen})
	b.expect(rec, http.StatusOK)
	if got := decode[scheduler.Schedule](t, rec); got.State != scheduler.StateActive || got.ApprovedRev == "" || got.NextAt == nil {
		t.Fatalf("approved = %s", rec.Body)
	}
	rec = b.do(http.MethodPatch, "/api/v1/schedules/"+sc.ID, map[string]any{"enabled": false})
	b.expect(rec, http.StatusOK)
	if got := decode[scheduler.Schedule](t, rec); got.State != scheduler.StateDisabled {
		t.Fatalf("disabled = %s", rec.Body)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/schedules/s_nope/approve", map[string]any{"rev": seen}), http.StatusNotFound)
	b.expect(b.do(http.MethodDelete, "/api/v1/schedules/"+sc.ID, nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/schedules/"+sc.ID, nil), http.StatusNotFound)

	b.expect(b.do(http.MethodPost, "/api/v1/scripts/nope/runs", map[string]any{}), http.StatusNotFound)
	rec = b.do(http.MethodPost, "/api/v1/scripts/promo/runs", map[string]any{})
	b.expect(rec, http.StatusUnprocessableEntity)
	if !strings.Contains(rec.Body.String(), "no such device") {
		t.Fatalf("run without devices = %s", rec.Body)
	}
}

func TestAgentNotifications(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	anon := h.browser()
	anon.expect(anon.do(http.MethodGet, "/api/v1/agent-notifications", nil), http.StatusUnauthorized)
	b := signedInBrowser(t, h)
	store := h.app.opts.Notifications
	first, err := store.Send(ctx, notify.Input{Sender: "Claude", SenderKind: notify.SenderToken, Title: "Promo activated", Level: notify.LevelSuccess})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Send(ctx, notify.Input{Sender: "promo", SenderKind: notify.SenderScript, Title: "Needs a code", Body: "code " + secretValue, Level: notify.LevelAction}); err != nil {
		t.Fatal(err)
	}
	b.expect(b.do(http.MethodPut, "/api/v1/variables/PROMO", map[string]any{"kind": "secret", "value": secretValue}), http.StatusOK)

	rec := b.do(http.MethodGet, "/api/v1/agent-notifications", nil)
	b.expect(rec, http.StatusOK)
	inbox := decode[notify.AgentInbox](t, rec)
	if inbox.Unread != 2 || len(inbox.Notifications) != 2 || inbox.Notifications[0].Title != "Needs a code" {
		t.Fatalf("inbox = %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), secretValue) || inbox.Notifications[0].Body != "code "+vars.Masked {
		t.Fatalf("a secret saved later leaks: %s", rec.Body)
	}
	rec = b.do(http.MethodPost, "/api/v1/agent-notifications/read", map[string]any{"ids": []string{first.ID}})
	b.expect(rec, http.StatusOK)
	if decode[NotificationsChanged](t, rec).Changed != 1 {
		t.Fatalf("read = %s", rec.Body)
	}
	b.expect(b.do(http.MethodPost, "/api/v1/agent-notifications/read", map[string]any{}), http.StatusOK)
	if inbox = decode[notify.AgentInbox](t, b.do(http.MethodGet, "/api/v1/agent-notifications", nil)); inbox.Unread != 0 {
		t.Fatalf("unread %d", inbox.Unread)
	}
	b.expect(b.do(http.MethodPut, "/api/v1/agent-notifications/mutes/promo", nil), http.StatusNoContent)
	if _, err := store.Send(ctx, notify.Input{Sender: "promo", SenderKind: notify.SenderScript, Title: "again"}); err == nil {
		t.Fatal("a muted sender got through")
	}
	b.expect(b.do(http.MethodDelete, "/api/v1/agent-notifications/mutes/promo", nil), http.StatusNoContent)
	b.expect(b.do(http.MethodDelete, "/api/v1/agent-notifications/mutes/promo", nil), http.StatusNotFound)
	rec = b.do(http.MethodPost, "/api/v1/agent-notifications/clear", map[string]any{})
	b.expect(rec, http.StatusOK)
	if decode[NotificationsChanged](t, rec).Changed != 2 {
		t.Fatalf("clear = %s", rec.Body)
	}
}
