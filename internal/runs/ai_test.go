package runs_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/ai"
	"github.com/holtdroid/molo/internal/lease"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/vars"
)

type aiKeys struct{}

func (aiKeys) Get(_ context.Context, script, name string) (vars.Value, error) {
	if script == "" && name == "AI_CLAUDE_KEY" {
		return vars.Value{Kind: vars.KindSecret, Value: "sk-ant-test-key-1234"}, nil
	}
	return vars.Value{}, vars.ErrNotFound
}

const digest = `export const meta = { name: "Digest", needs: ["screen", "ai"] } as const satisfies Meta

// Reads the screen, summarizes it in Russian and tells the owner
export async function run() {
  const screen = await device.look("ui")
  const summary = await ai.summarize("PIN 0000-secret. " + screen, { lang: "Russian", maxWords: 40 })
  const kind = await ai.classify(screen, ["promo", "bill"])
  const fields = await ai.extract(screen, s.object({ button: s.string(), price: s.nullable(s.number()) }))
  await notify({ title: "Сводка", body: summary })
  return { summary, kind, button: fields.button }
}
`

func TestScriptAI(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(raw))
		mu.Unlock()
		text := "На экране кнопка «Promo»."
		switch {
		case strings.Contains(string(raw), `"enum":["promo","bill"]`):
			text = `{"label":"promo"}`
		case strings.Contains(string(raw), "output_config"):
			text = `{"button":"Promo","price":null}`
		}
		out, _ := json.Marshal(map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}}, "stop_reason": "end_turn",
			"usage": map[string]any{"input_tokens": 300, "output_tokens": 60},
		})
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)

	e := setupWith(t, nil, newFakeVars())
	svc := ai.New(ai.Options{DB: e.db, Secrets: aiKeys{}, Mask: newFakeVars().Mask, Logger: slog.New(slog.DiscardHandler)})
	st := ai.Defaults()
	st.Providers = []ai.Provider{{Name: "claude", Kind: ai.KindAnthropic, BaseURL: srv.URL, Model: "claude-opus-5-5", KeySecret: "AI_CLAUDE_KEY", InputPrice: 4, OutputPrice: 20}}
	if _, err := svc.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	n := &notes{}
	r, err := runs.New(ctx, runs.Options{DB: e.db, Studio: e.studio, Device: e.device, Leases: e.leases, Vars: newFakeVars(), Notify: n, AI: svc, Command: self})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	save(t, e.studio, "digest", digest)

	run, err := r.Start(ctx, runs.StartInput{Slug: "digest", By: "schedule", Priority: lease.PrioritySchedule, Schedule: "s_1"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = r.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK || string(run.Result) != `{"button":"Promo","kind":"promo","summary":"На экране кнопка «Promo»."}` {
		t.Fatalf("run %+v", run)
	}
	if len(n.got) != 1 || n.got[0].Body != "На экране кнопка «Promo»." || n.got[0].Sender != "digest" {
		t.Fatalf("notified %+v", n.got)
	}
	if len(sent) != 3 || strings.Contains(sent[0], "0000-secret") || !strings.Contains(sent[0], "Russian") {
		t.Fatalf("requests %q", sent)
	}
	var b strings.Builder
	for _, l := range run.Log {
		b.WriteString(l.Text + "\n")
	}
	logged := b.String()
	if !strings.Contains(logged, "ai.summarize · claude/claude-opus-5-5 · 300+60 tokens") {
		t.Fatalf("log %s", logged)
	}
	u, err := svc.Usage(ctx, "")
	if err != nil || u.Server.Calls != 3 || u.Scripts[0].Script != "digest" || u.Calls[0].Run != run.ID || u.Server.USD != 3*(300*4+60*20)/1e6 {
		t.Fatalf("usage %+v, %v", u, err)
	}

	st.Script = ai.Limit{Tokens: 500}
	if _, err := svc.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	run, _ = r.Start(ctx, runs.StartInput{Slug: "digest"})
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusError || !strings.Contains(run.Error, "ai_budget: script digest used 1080 of 500 tokens") {
		t.Fatalf("over budget %+v", run)
	}

	save(t, e.studio, "sneaky", `export const meta = { name: "Sneaky", needs: ["input"], secrets: ["AI_CLAUDE_KEY"] } as const satisfies Meta

// Tries to type the provider key
export async function run() {
  await step({
    why: "Type the key into search",
    done: async () => false,
    act: async () => { await device.do([{ type: secret("AI_CLAUDE_KEY"), into: "id=search" }]) },
    verify: async () => true,
  })
}
`)
	run, _ = r.Start(ctx, runs.StartInput{Slug: "sneaky"})
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusError || !strings.Contains(run.Error, "holds an AI provider key") {
		t.Fatalf("provider key typed: %+v", run)
	}

	save(t, e.studio, "noneed", `export const meta = { name: "No need", needs: ["screen"] } as const satisfies Meta

// Summarizes without declaring ai
export async function run() {
  return await ai.summarize("text")
}
`)
	run, _ = r.Start(ctx, runs.StartInput{Slug: "noneed"})
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusError || !strings.Contains(run.Error, `needs "ai" in meta.needs`) {
		t.Fatalf("undeclared ai: %+v", run)
	}
	run, _ = r.Start(ctx, runs.StartInput{Slug: "digest", Caps: []string{"screen"}})
	if run, _ = r.Wait(ctx, run.ID, 30*time.Second); run.Status != runs.StatusError || !strings.Contains(run.Error, `needs "ai"`) {
		t.Fatalf("token without ai: %+v", run)
	}
}
