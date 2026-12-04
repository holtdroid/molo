package runs_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/runs"
)

const webScript = `export const meta = { name: "Web", needs: ["screen", "input", "web", "web.eval", "traffic"] } as const satisfies Meta

// Reads the checkout page and places the order
export async function run(p: { call: string }) {
  if (p.call === "dom") return await web.dom({ find: "Buy" })
  if (p.call === "request") return await web.request("r1")
  if (p.call === "eval") {
    await step({ why: "Read the title of the checkout page", act: async () => { await web.eval("document.title") }, verify: async () => true, done: async () => false })
    return "ok"
  }
  if (p.call === "mixed") {
    await step({ why: "Tap the order button inside the WebView", act: async () => { await device.do([{ web: "click", sel: "w12" }]) }, verify: async () => true, done: async () => false })
    return "ok"
  }
  await step({ why: "Click the order button in the page", act: async () => { await web.click("css=#buy", { target: "shop-1" }) }, verify: async () => true, done: async () => false })
  return "ok"
}
`

func TestWebBindings(t *testing.T) {
	tests := []struct {
		name    string
		caps    []string
		call    string
		wantErr string
		webs    string
		does    string
	}{
		{"dom", []string{"screen", "web"}, "dom", "", `"op":"dom"`, ""},
		{"dom without screen", []string{"web"}, "dom", `"screen" and "web"`, "", ""},
		{"dom without web", []string{"screen"}, "dom", `"screen" and "web"`, "", ""},
		{"details off without traffic", []string{"screen", "web"}, "dom", "", `"details":false`, ""},
		{"request needs traffic", []string{"screen", "web"}, "request", `"traffic"`, "", ""},
		{"request with traffic", []string{"screen", "web", "traffic"}, "request", "", `"details":true`, ""},
		{"click", []string{"web", "input"}, "click", "", "", `"web":"click"`},
		{"click needs input", []string{"web"}, "click", `"web" and "input"`, "", ""},
		{"eval needs web.eval", []string{"web", "input"}, "eval", `"web.eval"`, "", ""},
		{"eval", []string{"web", "input", "web.eval"}, "eval", "", "", `"js":"document.title"`},
		{"device.do web step needs web", []string{"screen", "input"}, "mixed", `web steps need "web"`, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			e := setup(t, map[string]string{"web": webScript})
			run, err := e.runner.Start(ctx, runs.StartInput{Slug: "web", Params: []byte(`{"call":"` + tt.call + `"}`), Caps: tt.caps})
			if err != nil {
				t.Fatal(err)
			}
			run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
			if tt.wantErr != "" {
				if run.Status != runs.StatusError || !strings.Contains(run.Error, tt.wantErr) {
					t.Fatalf("run %s: %s, want %q", run.Status, run.Error, tt.wantErr)
				}
				return
			}
			if run.Status != runs.StatusOK {
				t.Fatalf("run %s: %s", run.Status, run.Error)
			}
			e.device.mu.Lock()
			defer e.device.mu.Unlock()
			if tt.webs != "" && (len(e.device.webs) != 1 || !strings.Contains(e.device.webs[0], tt.webs)) {
				t.Fatalf("web.look %v", e.device.webs)
			}
			if tt.does != "" && (len(e.device.does) != 1 || !strings.Contains(e.device.does[0], tt.does)) {
				t.Fatalf("web.do %v", e.device.does)
			}
		})
	}
}

const webVault = `export const meta = { name: "Web vault", needs: ["web", "input"], secrets: ["PIN"] } satisfies Meta

// Types the PIN into the page's form
export async function run() {
  let leaked = ""
  await step({
    why: "Type the PIN into the page's form",
    done: async () => false,
    act: async () => {
      await web.fill("css=#pin", secret("PIN"))
      await web.type(secret("PIN"), { submit: true })
      try { await web.navigate(secret("PIN") as unknown as string) } catch (e) { leaked = String(e) }
    },
    verify: async () => true,
  })
  return leaked
}
`

func TestWebFillSecret(t *testing.T) {
	ctx := context.Background()
	e := setupWith(t, map[string]string{"vault": webVault}, newFakeVars())
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "vault"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK {
		t.Fatalf("run %+v", run)
	}
	typed := strings.Join(e.device.does, "\n")
	if strings.Count(typed, `"value":"0000-secret"`) != 2 || !strings.Contains(typed, `"web":"fill"`) {
		t.Fatalf("typed %s", typed)
	}
	if strings.Contains(string(run.Result), "0000-secret") || strings.Contains(typed, `"url":"0000-secret"`) {
		t.Fatalf("the secret went elsewhere: %s / %s", run.Result, typed)
	}
}
