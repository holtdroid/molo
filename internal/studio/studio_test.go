package studio_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/studio"
)

const goodMain = `import { promoTab } from "./lib/selectors"

export const meta = {
  name: "Activate a promo code",
  description: "Types the code on the promo screen",
  icon: "svg:promo-tag",
  needs: ["screen", "input"],
  timeout: 120,
} as const satisfies Meta

// Activates params.code; a rerun skips the step once the code shows as active
export async function run(p: { code: string }) {
  await step({
    why: "Open the promo tab and type the code " + p.code,
    done: async () => (await device.look("ui", { find: p.code })).includes("Active"),
    act: async () => {
      await device.do([{ tap: promoTab }, { type: p.code, submit: true }])
    },
    verify: async () => (await device.look("ui", { find: "Active" })).length > 0,
  })
  return { code: p.code }
}
`

const selectors = `export const promoTab: string[] = ["id=nav_promo", "text~=Promo"]
`

func open(t *testing.T) *studio.Studio {
	t.Helper()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	s, err := studio.Open(t.TempDir(), func() time.Time { now = now.Add(time.Minute); return now })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveGetHistory(t *testing.T) {
	s := open(t)
	res, err := s.Save(studio.SaveInput{Slug: "promo", Files: map[string]string{"main.ts": goodMain, "lib/selectors.ts": selectors}, Note: "first version", Author: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Saved || res.Rev == "" || hasLevel(res.Diagnostics, studio.LevelError) {
		t.Fatalf("not saved: %+v", res)
	}
	if res.Meta.Name != "Activate a promo code" || res.Meta.Icon != "svg:promo-tag" || res.Meta.Timeout != 120 || len(res.Meta.Needs) != 2 {
		t.Fatalf("meta = %+v", res.Meta)
	}
	first := res.Rev

	again, err := s.Save(studio.SaveInput{Slug: "promo", Files: map[string]string{"main.ts": goodMain}, Note: "same again"})
	if err != nil || !again.Unchanged || again.Rev != first {
		t.Fatalf("unchanged save = %+v, %v", again, err)
	}
	second, err := s.Save(studio.SaveInput{Slug: "promo", Files: map[string]string{"lib/selectors.ts": `export const promoTab = "text=Promo"` + "\n"}, Note: "simpler selector", Author: "bot <x@y> 0 +0000\nparent 0000"})
	if err != nil || !second.Saved || second.Rev == first {
		t.Fatalf("second save = %+v, %v", second, err)
	}

	old, err := s.Get("promo", first[:10])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(old.Files["lib/selectors.ts"], "nav_promo") || old.Rev != first {
		t.Fatalf("old revision = %+v", old)
	}
	cur, err := s.Get("promo", "")
	if err != nil || strings.Contains(cur.Files["lib/selectors.ts"], "nav_promo") || len(cur.Files) != 2 {
		t.Fatalf("head = %+v, %v", cur, err)
	}
	if _, bundle, err := s.Bundle("promo", ""); err != nil || !strings.Contains(bundle, "__molo_script") {
		t.Fatalf("bundle %q, %v", bundle, err)
	}

	hist, err := s.History("scripts/promo")
	if err != nil || len(hist) != 2 || hist[0].Message != "simpler selector" || hist[0].Author != "bot x@y 0 +0000 parent 0000" || hist[1].Author != "claude" {
		t.Fatalf("history = %+v, %v", hist, err)
	}
	if _, err := s.Get("promo", "deadbeef"); err == nil {
		t.Fatal("unknown revision read")
	}
	if list, err := s.List("promo"); err != nil || len(list) != 1 || list[0].Meta.Name == "" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	reopened, err := studio.Open(s.Dir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, err := reopened.History(""); err != nil || len(h) != 2 {
		t.Fatalf("history after reopen = %+v, %v", h, err)
	}
}

func TestImportScripts(t *testing.T) {
	s, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	lib := `export const meta = { name: "Login" }

// Signs in unless the home screen is already there
export async function run() { await ensureLoggedIn() }

export async function ensureLoggedIn() {
  await step({
    why: "Sign in when the login form is on screen",
    done: async () => (await device.look("ui", { find: "Home" })).length > 0,
    act: async () => { await device.do([{ tap: "Sign in" }]) },
    verify: async () => true,
  })
}
`
	if res, err := s.Save(studio.SaveInput{Slug: "gm-login", Files: map[string]string{"main.ts": lib}, Note: "login"}); err != nil || !res.Saved {
		t.Fatalf("lib save = %+v, %v", res, err)
	}
	user := `import { ensureLoggedIn } from "@scripts/gm-login"
export const meta = { name: "Promos" }

// Signs in first, then reads the promos
export async function run() {
  await ensureLoggedIn()
  return await device.look("ui", { find: "Promo" })
}
`
	res, err := s.Save(studio.SaveInput{Slug: "gm-promos", Files: map[string]string{"main.ts": user}, Note: "promos"})
	if err != nil || !res.Saved {
		t.Fatalf("save = %+v, %v", res, err)
	}
	if res.Lock["gm-login"] == "" {
		t.Fatalf("lock = %v", res.Lock)
	}
	_, bundle, err := s.Bundle("gm-promos", "")
	if err != nil || !strings.Contains(bundle, "Sign in when the login form") {
		t.Fatalf("library not bundled: %v", err)
	}

	for name, src := range map[string]string{
		"missing script": strings.Replace(user, "gm-login", "nope", 1),
		"npm package":    `import x from "lodash"` + "\nlog(x)\n" + user,
		"self":           strings.Replace(user, "gm-login", "gm-promos", 1),
		"missing file":   `import { a } from "./nope"` + "\nlog(a)\n" + user,
	} {
		t.Run(name, func(t *testing.T) {
			res, err := s.Save(studio.SaveInput{Slug: "gm-promos", Files: map[string]string{"main.ts": src}, Note: "broken"})
			if err != nil || res.Saved || !hasRule(res.Diagnostics, "compile") {
				t.Fatalf("save = %+v, %v", res, err)
			}
		})
	}
	if s.Persistent() {
		t.Fatal("memory studio claims to persist")
	}
}

func TestLint(t *testing.T) {
	wrap := func(body string) string {
		return "export const meta = { name: \"Lint\" }\n\n// Runs the lint fixture\nexport async function run() {\n" + body + "\n}\n"
	}
	tests := []struct {
		name  string
		src   string
		rule  string
		level string
	}{
		{"ok", wrap(`await step({ why: "Tap the button to open the menu", done: () => false, act: () => device.do([{ tap: "Menu" }]), verify: () => true })`), "", ""},
		{"no why", wrap(`await step({ done: () => false, act: () => device.do([{ tap: "Menu" }]), verify: () => true })`), "step-why", studio.LevelError},
		{"short why", wrap(`await step({ why: "tap", done: () => false, act: () => device.do([{ tap: "Menu" }]), verify: () => true })`), "step-why", studio.LevelError},
		{"why not literal", wrap(`const w = "x"; await step({ why: w, done: () => false, act: () => device.do([{ tap: "Menu" }]), verify: () => true })`), "step-why", studio.LevelError},
		{"no verify", wrap(`await step({ why: "Tap the button to open the menu", done: () => false, act: () => device.do([{ tap: "Menu" }]) })`), "step-verify", studio.LevelError},
		{"no done", wrap(`await step({ why: "Tap the button to open the menu", act: () => device.do([{ tap: "Menu" }]), verify: () => true })`), "step-done", studio.LevelError},
		{"non-idempotent marker", wrap("// molo:non-idempotent each run sends a new message\nawait step({ why: \"Send one more hello message\", act: () => device.do([{ tap: \"Send\" }]), verify: () => true })"), "", ""},
		{"read-only step needs nothing", wrap(`await step({ why: "Read the balance from the screen", act: () => device.look("ui") })`), "", ""},
		{"outside step", wrap(`await device.do([{ tap: "Menu" }])`), "mutation-outside-step", studio.LevelError},
		{"bracket call outside step", wrap(`await device["do"]([{ back: true }])`), "mutation-outside-step", studio.LevelError},
		{"camera feed in a step with off in finally", wrap(`try { await step({ why: "Show the coupon QR to the scanner", done: () => false, act: () => camera.feed({ code: { format: "qr", text: "X1" } }), verify: () => true }) } finally { await camera.off() }`), "", ""},
		{"camera feed without off", wrap(`await step({ why: "Show the coupon QR to the scanner", done: () => false, act: () => camera.feed({ code: { format: "qr", text: "X1" } }), verify: () => true })`), "camera-off", studio.LevelWarning},
		{"camera feed outside step", wrap(`try { await camera.feed({ code: { text: "X1" } }) } finally { await camera.off() }`), "mutation-outside-step", studio.LevelError},
		{"eval", wrap(`eval("1")`), "no-eval", studio.LevelError},
		{"Function", wrap(`new Function("return 1")`), "no-eval", studio.LevelError},
		{"no run", "export const meta = { name: \"x\" }\n", "run", studio.LevelError},
		{"no meta", "// Does nothing\nexport async function run() {}\n", "meta", studio.LevelError},
		{"meta without name", "export const meta = { description: \"x\" }\n// Does nothing\nexport async function run() {}\n", "meta", studio.LevelError},
		{"bad needs", "export const meta = { name: \"x\", needs: [\"frida\"] }\n// Does nothing\nexport async function run() {}\n", "meta", studio.LevelError},
		{"no comment above run", "export const meta = { name: \"x\" }\nexport async function run() {}\n", "comments", studio.LevelWarning},
		{"few comments", wrap(strings.Repeat("log(\"line\")\n", 45)), "comments", studio.LevelWarning},
		{"type error is not checked", wrap(`const n: number = 1; log(n)`), "", ""},
		{"syntax", wrap(`const = 1`), "syntax", studio.LevelError},
		{"agent without the need", wrap(`await agent.ask("Is it raining?")`), "agent", studio.LevelError},
		{"agent ask", "export const meta = { name: \"x\", needs: [\"agent\"] }\n// Asks the agent\nexport async function run() { log(await agent.ask(\"Is it raining?\")) }\n", "", ""},
		{"agent task without screen", "export const meta = { name: \"x\", needs: [\"agent\"] }\n// Gives a task\nexport async function run() { await agent.task(\"Open the app\") }\n", "agent", studio.LevelError},
		{"agent task", "export const meta = { name: \"x\", needs: [\"agent\", \"screen\"] }\n// Gives a task\nexport async function run() { await agent.task(\"Open the app\") }\n", "", ""},
	}
	s, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := s.Save(studio.SaveInput{Slug: "lint", Files: map[string]string{"main.ts": tt.src}, Note: tt.name, Caps: []string{"screen", "input", "agent"}})
			if err != nil {
				t.Fatal(err)
			}
			if tt.rule == "" {
				if hasLevel(res.Diagnostics, studio.LevelError) || !res.Saved {
					t.Fatalf("unexpected errors: %+v", res.Diagnostics)
				}
				return
			}
			for _, d := range res.Diagnostics {
				if d.Rule == tt.rule && d.Level == tt.level {
					if tt.level == studio.LevelError && res.Saved {
						t.Fatal("saved despite an error")
					}
					return
				}
			}
			t.Fatalf("no %s %s in %+v", tt.level, tt.rule, res.Diagnostics)
		})
	}
}

func TestLintPositionsPointAtTypeScript(t *testing.T) {
	s, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	src := "export const meta = { name: \"x\" }\n\ntype A = { a: string }\ninterface B { b: number }\n\n// Runs\nexport async function run() {\n  await device.do([{ back: true }])\n}\n"
	res, err := s.Save(studio.SaveInput{Slug: "pos", Files: map[string]string{"main.ts": src}, Note: "positions"})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if d.Rule == "mutation-outside-step" {
			if d.Line != 8 || d.File != "main.ts" {
				t.Fatalf("diagnostic at %s:%d, want main.ts:8", d.File, d.Line)
			}
			return
		}
	}
	t.Fatalf("no diagnostic: %+v", res.Diagnostics)
}

func TestSaveRejects(t *testing.T) {
	s, err := studio.Open("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]studio.SaveInput{
		"slug":     {Slug: "Bad Slug", Files: map[string]string{"main.ts": goodMain}, Note: "x"},
		"note":     {Slug: "ok", Files: map[string]string{"main.ts": goodMain}},
		"path":     {Slug: "ok", Files: map[string]string{"../x.ts": "x"}, Note: "x"},
		"js":       {Slug: "ok", Files: map[string]string{"main.js": "x"}, Note: "x"},
		"no main":  {Slug: "ok", Files: map[string]string{"lib.ts": "export const a = 1"}, Note: "x"},
		"too wide": {Slug: "ok", Files: map[string]string{"main.ts": goodMain}, Note: "x", Caps: []string{"screen"}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := s.Save(in)
			if err == nil && res.Saved {
				t.Fatalf("saved: %+v", res)
			}
		})
	}
}

func TestTypes(t *testing.T) {
	dts := studio.Types()
	for _, want := range []string{"declare function step(spec: Step): Promise<StepResult>", "declare const device: {", "do(steps: DoStep[]", "interface Meta"} {
		if !strings.Contains(dts, want) {
			t.Errorf("molo.d.ts lacks %q", want)
		}
	}
}

func hasLevel(ds []studio.Diagnostic, level string) bool {
	for _, d := range ds {
		if d.Level == level {
			return true
		}
	}
	return false
}

func hasRule(ds []studio.Diagnostic, rule string) bool {
	for _, d := range ds {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

func TestFiles(t *testing.T) {
	st, err := studio.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReadFile("widgets/points.json"); !errors.Is(err, studio.ErrNotFound) {
		t.Fatalf("read before any commit: %v", err)
	}
	for _, p := range []string{"scripts/x/main.ts", "widgets/../x.json", "widgets/Points.json", "icons/a.json", "wallet/a/b.json"} {
		if _, _, err := st.WriteFile(p, []byte("{}"), "owner", ""); !errors.Is(err, studio.ErrInvalid) {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	if _, _, err := st.WriteFile("widgets/points.json", nil, "owner", ""); !errors.Is(err, studio.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	rev, changed, err := st.WriteFile("widgets/points.json", []byte(`{"a":1}`), "Claude <bot>", "")
	if err != nil || !changed || rev == "" {
		t.Fatalf("write = %s %v %v", rev, changed, err)
	}
	if _, changed, _ := st.WriteFile("widgets/points.json", []byte(`{"a":1}`), "Claude", ""); changed {
		t.Fatal("unchanged write made a commit")
	}
	if _, _, err := st.WriteFile("wallet/greenleaf.json", []byte(`{}`), "Claude", "card"); err != nil {
		t.Fatal(err)
	}
	if res, err := st.Save(studio.SaveInput{Slug: "noop", Files: map[string]string{"main.ts": "export const meta = { name: \"Noop\" }\n// Does nothing\nexport async function run() {}\n"}, Note: "noop"}); err != nil || !res.Saved {
		t.Fatalf("script save next to widgets: %+v, %v", res, err)
	}
	if b, err := st.ReadFile("widgets/points.json"); err != nil || string(b) != `{"a":1}` {
		t.Fatalf("read = %s, %v", b, err)
	}
	files, err := st.ReadDir("widgets")
	if err != nil || len(files) != 1 {
		t.Fatalf("dir = %v, %v", files, err)
	}
	h, err := st.History("widgets/points.json")
	if err != nil || len(h) != 1 || h[0].Author != "Claude bot" || h[0].Message != "save widgets/points.json" {
		t.Fatalf("history = %+v, %v", h, err)
	}
	if _, _, err := st.WriteFile("widgets/points.json", nil, "owner", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReadFile("widgets/points.json"); !errors.Is(err, studio.ErrNotFound) {
		t.Fatalf("read deleted: %v", err)
	}
	if list, err := st.List(""); err != nil || len(list) != 1 {
		t.Fatalf("scripts = %+v, %v", list, err)
	}
}
