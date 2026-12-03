package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/holtdroid/molo/internal/devices"
	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/tokens"
	"github.com/holtdroid/molo/internal/vars"
)

const (
	vaultPassword = "pa55word-gm-1"
	vaultPIN      = "pin-4321"
)

const gmLogin = `export const meta = { name: "GM login", needs: ["screen", "input"], vars: ["CITY"], secrets: ["GM", "GM_PIN"] } satisfies Meta

// Signs in with the stored login; safe to rerun
export async function run() {
  const city = await vars.get("CITY")
  const info = await login.info("GM")
  log("city", city, "user", info.username, "totp", info.hasTotp, "handle", secret("GM_PIN"))
  await step({
    why: "Sign in with the stored GastroMarket login",
    done: async () => false,
    act: async () => {
      await login.fill("GM", { username: "desc=Email address", password: "desc=Email address" })
      await device.do([{ type: secret("GM_PIN"), into: "desc=Email address" }, { type: login.totp("GM"), into: "desc=Email address" }])
    },
    verify: async () => true,
  })
  log("screen", await device.look("ui"))
  return { city, tree: await device.look("ui") }
}
`

const leak = `export const meta = { name: "Leak", needs: ["input"], secrets: ["GM_PIN"] } satisfies Meta

// Tries to send a secret somewhere other than a type step
export async function run() {
  await step({
    why: "Open a page with the secret in the address",
    done: async () => false,
    act: async () => { await device.do([{ open_url: secret("GM_PIN") }]) },
    verify: async () => true,
  })
}
`

func runText(t *testing.T, text string) runs.Run {
	t.Helper()
	var out struct {
		Run runs.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(text, "\n", 2)[0]), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return out.Run
}

func TestScriptVault(t *testing.T) {
	e := newStudioEnv(t)
	d := e.device(devices.ModeAlwaysOn)
	ctx := t.Context()
	totp := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	if _, err := e.vars.Put(ctx, vars.Input{Name: "CITY", Kind: vars.KindVar, Value: "Riga"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.vars.Put(ctx, vars.Input{Name: "GM_PIN", Kind: vars.KindSecret, Value: vaultPIN}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.vars.PutLogin(ctx, vars.LoginInput{
		Name: "GM", Title: "GastroMarket", Username: "me@example.dev", Password: vaultPassword, TOTP: &totp, Apps: []string{"com.example.gm"},
	}); err != nil {
		t.Fatal(err)
	}
	cs := e.connect(e.token(tokens.PresetAssistant))

	undeclared := strings.Replace(gmLogin, `secrets: ["GM", "GM_PIN"]`, `secrets: ["GM"]`, 1)
	text, isErr, _ := call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": "gm-login", "files": map[string]any{"main.ts": undeclared}, "note": "x"})
	if !isErr || !strings.Contains(text, "meta-secrets") {
		t.Fatalf("undeclared secret saved: %s", text)
	}
	for slug, src := range map[string]string{"gm-login": gmLogin, "leak": leak} {
		text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.save", "slug": slug, "files": map[string]any{"main.ts": src}, "note": "vault"})
		if isErr {
			t.Fatalf("save %s: %s", slug, text)
		}
	}

	e.agent.take()
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.run", "slug": "gm-login", "device": d.ID})
	run := runText(t, text)
	if isErr || run.Status != runs.StatusOK {
		t.Fatalf("run: %s", text)
	}
	if !strings.Contains(text, "user me@example.dev totp true") || !strings.Contains(string(run.Result), `"city":"Riga"`) {
		t.Fatalf("run output: %s", text)
	}
	e.agent.mu.Lock()
	typed := strings.Join(e.agent.bodies, "\n")
	e.agent.mu.Unlock()
	if !strings.Contains(typed, vaultPassword) || !strings.Contains(typed, vaultPIN) || !strings.Contains(typed, "me@example.dev") {
		t.Fatalf("not typed on the device: %s", typed)
	}
	for _, secret := range []string{vaultPassword, vaultPIN, totp} {
		if strings.Contains(text, secret) {
			t.Fatalf("%s reached the MCP output: %s", secret, text)
		}
	}
	events, _ := json.Marshal(e.hub.Since(d.ID, 0))
	if strings.Contains(string(events), vaultPassword) || strings.Contains(string(events), vaultPIN) || !strings.Contains(string(events), `"chars"`) {
		t.Fatalf("activity: %s", events)
	}

	text, _, _ = call(t, cs, "molo_studio", map[string]any{"action": "script.run", "slug": "leak", "device": d.ID})
	if r := runText(t, text); r.Status != runs.StatusError || !strings.Contains(r.Error, "only be the text of a type step") {
		t.Fatalf("leak run: %s", text)
	}

	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "vars.list"})
	if isErr || strings.Contains(text, vaultPassword) || strings.Contains(text, vaultPIN) || !strings.Contains(text, `"hasTotp":true`) || !strings.Contains(text, `"value":"Riga"`) {
		t.Fatalf("vars.list: %s", text)
	}
	text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "vars.request", "name": "SHOP", "kind": "login", "why": "sign in to the shop", "sites": []string{"https://shop.example.dev"}})
	if isErr || !strings.Contains(text, `"requestedBy":"Claude assistant · laptop"`) {
		t.Fatalf("vars.request: %s", text)
	}
	if text, isErr, _ = call(t, cs, "molo_studio", map[string]any{"action": "vars.request", "name": "bad", "kind": "var", "why": "x"}); !isErr {
		t.Fatalf("bad request: %s", text)
	}
	viewer := e.connect(e.token(tokens.PresetViewer))
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "vars.list"}); isErr || !strings.Contains(text, `"name":"SHOP"`) {
		t.Fatalf("viewer vars.list: %s", text)
	}
	if text, isErr, _ := call(t, viewer, "molo_studio", map[string]any{"action": "vars.request", "name": "X", "kind": "var", "why": "x"}); !isErr || !strings.Contains(text, "capability") {
		t.Fatalf("viewer vars.request: %s", text)
	}
}
