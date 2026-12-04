package runs_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/activity"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/widgets"
)

const greenleaf = `export const meta = { name: "Greenleaf sync" } satisfies Meta

// Asks which store, confirms and writes the card's data; nothing on the device changes
export async function run() {
  const store = await owner.choose("Which store?", ["Main street", "Station"])
  const sure = await owner.confirm("Spend 500 points?")
  const code = await owner.input({ kind: "number", prompt: "Receipt number" })
  await wallet.update("greenleaf", { points: 1200, store, tier: null })
  await widget.set("points", { balance: 1200, history: [1000, 1100, 1200] })
  return { store, sure, code }
}
`

func answer(t *testing.T, r *runs.Runner, kind string, a runs.Answer, bad *runs.Answer) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range r.Prompts() {
			if p.Kind != kind {
				continue
			}
			if bad != nil {
				if err := r.Answer(p.ID, *bad); err == nil {
					t.Fatalf("%s accepted a bad answer %+v", kind, *bad)
				}
			}
			if err := r.Answer(p.ID, a); err != nil {
				t.Fatalf("answer %s: %v", kind, err)
			}
			if err := r.Answer(p.ID, a); err == nil {
				t.Fatalf("%s answered twice", kind)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s question", kind)
}

func TestOwnerQuestionsAndWidgetData(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"greenleaf-sync": greenleaf})
	board := widgets.NewStore(e.studio, e.db, nil)
	if _, err := board.Save(widgets.DocWallet, "greenleaf", []byte(`{"kind":"wallet","program":"Greenleaf Market","fields":{"balance":{"$":"data.points"}}}`), "test", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := board.Save(widgets.DocWidget, "points", []byte(`{"title":"Points","size":"s","blocks":[{"stat":{"label":"Balance","value":{"$":"data.balance"}}}]}`), "test", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := board.PatchData(ctx, widgets.DocWallet, "greenleaf", json.RawMessage(`{"tier":"Gold","points":10}`), "test"); err != nil {
		t.Fatal(err)
	}
	runner, err := runs.New(ctx, runs.Options{
		DB: e.db, Studio: e.studio, Device: e.device, Activity: activity.New(0, nil), Leases: lease.New(lease.Options{Poll: 5 * time.Millisecond}),
		Widgets: board, Command: self, Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	run, err := runner.Start(ctx, runs.StartInput{Slug: "greenleaf-sync", By: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	one, yes := 1, true
	nine := 9
	answer(t, runner, runs.PromptChoose, runs.Answer{Choice: &one}, &runs.Answer{Choice: &nine})
	answer(t, runner, runs.PromptConfirm, runs.Answer{Confirmed: &yes}, &runs.Answer{})
	answer(t, runner, runs.PromptInput, runs.Answer{Value: " 42 "}, &runs.Answer{Value: "forty-two"})
	run, err = runner.Wait(ctx, run.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != runs.StatusOK || string(run.Result) != `{"code":"42","store":"Station","sure":true}` {
		t.Fatalf("run %+v", run)
	}
	card, err := board.Get(ctx, widgets.DocWallet, "greenleaf")
	if err != nil {
		t.Fatal(err)
	}
	if card.Data["store"] != "Station" || card.Data["tier"] != nil || card.UpdatedBy != "greenleaf-sync · owner" {
		t.Fatalf("card data %+v by %q", card.Data, card.UpdatedBy)
	}
	w, err := board.Get(ctx, widgets.DocWidget, "points")
	if err != nil || len(w.Data["history"].([]any)) != 3 {
		t.Fatalf("widget data %+v, %v", w.Data, err)
	}
	if len(runner.Prompts()) != 0 {
		t.Fatalf("prompts left: %+v", runner.Prompts())
	}
}

func TestOwnerDeclines(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{"greenleaf-sync": greenleaf})
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "greenleaf-sync"})
	if err != nil {
		t.Fatal(err)
	}
	answer(t, e.runner, runs.PromptChoose, runs.Answer{Cancel: true}, nil)
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusError || !strings.Contains(run.Error, "declined") {
		t.Fatalf("run %+v", run)
	}
}
