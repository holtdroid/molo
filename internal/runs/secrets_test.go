package runs_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/molo/internal/runs"
	"github.com/holtdroid/molo/internal/vars"
)

type fakeVars struct{ masker *vars.Masker }

func newFakeVars(more ...string) *fakeVars {
	return &fakeVars{masker: vars.NewMasker(append([]string{"0000-secret", "hunter2-pass"}, more...))}
}

func (f *fakeVars) Get(_ context.Context, script, name string) (vars.Value, error) {
	switch name {
	case "CITY":
		return vars.Value{Kind: vars.KindVar, Value: "Riga " + script}, nil
	case "PIN":
		return vars.Value{Kind: vars.KindSecret, Value: "0000-secret"}, nil
	}
	return vars.Value{}, vars.ErrNotFound
}

func (f *fakeVars) Login(_ context.Context, _, name string) (vars.Login, error) {
	if name != "SHOP" {
		return vars.Login{}, vars.ErrNotFound
	}
	return vars.Login{Title: "Shop", Username: "me@example.dev", Password: "hunter2-pass", TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}, nil
}

func (f *fakeVars) Mask(s string) string { return f.masker.Mask(s) }

const vault = `export const meta = { name: "Vault", needs: ["screen", "input"], vars: ["CITY", "MISSING", "PIN"], secrets: ["PIN", "SHOP"] } satisfies Meta

// Fills the shop login and echoes what the screen shows
export async function run() {
  const city = await vars.get("CITY")
  const missing = await vars.get("MISSING")
  let pinAsVar = ""
  try { await vars.get("PIN") } catch (e) { pinAsVar = String(e) }
  await step({
    why: "Fill the shop login on the sign-in screen",
    done: async () => false,
    act: async () => {
      await login.fill("SHOP", { username: "id=user", password: "id=pass", submit: true })
      await device.do([{ type: secret("PIN"), into: "id=pin" }, { type: login.totp("SHOP") }])
    },
    verify: async () => true,
  })
  const screen = await device.look("ui")
  log(screen)
  return { city, missing: missing === undefined, pinAsVar, screen }
}
`

func TestRunVault(t *testing.T) {
	ctx := context.Background()
	e := setupWith(t, map[string]string{"vault": vault}, newFakeVars())
	e.device.echo = true
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "vault", Caps: []string{"screen", "input"}})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK {
		t.Fatalf("run %+v", run)
	}
	typed := strings.Join(e.device.does, "\n")
	if !strings.Contains(typed, `"type":"hunter2-pass"`) || !strings.Contains(typed, `"type":"me@example.dev"`) || !strings.Contains(typed, `"type":"0000-secret"`) || !strings.Contains(typed, `"submit":true`) {
		t.Fatalf("typed %s", typed)
	}
	var code string
	var p struct {
		Steps []map[string]any `json:"steps"`
	}
	_ = json.Unmarshal([]byte(e.device.does[1]), &p)
	code, _ = p.Steps[1]["type"].(string)
	if len(code) != 6 {
		t.Fatalf("totp typed as %q", code)
	}
	var res struct {
		City, PinAsVar, Screen string
		Missing                bool
	}
	_ = json.Unmarshal(run.Result, &res)
	if res.City != "Riga vault" || !res.Missing || !strings.Contains(res.PinAsVar, "use secret()") {
		t.Fatalf("result %s", run.Result)
	}
	all, _ := json.Marshal(run)
	for _, v := range []string{"hunter2-pass", "0000-secret", code} {
		if strings.Contains(string(all), v) {
			t.Fatalf("%q reached the run: %s", v, all)
		}
	}
	if !strings.Contains(res.Screen, "me@example.dev") || !strings.Contains(res.Screen, "***") {
		t.Fatalf("screen %q", res.Screen)
	}
}

func TestRunVaultNeedsDeclaration(t *testing.T) {
	ctx := context.Background()
	src := strings.Replace(vault, `secrets: ["PIN", "SHOP"]`, `secrets: ["PIN"]`, 1)
	src = strings.Replace(src, `login.fill("SHOP"`, `login.fill(["SHOP"][0]`, 1)
	src = strings.Replace(src, `login.totp("SHOP")`, `login.totp(["SHOP"][0])`, 1)
	e := setupWith(t, map[string]string{"vault": src}, newFakeVars())
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "vault", Caps: []string{"screen", "input"}})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusError || !strings.Contains(run.Error, `add "SHOP" to meta.secrets`) || len(e.device.does) != 0 {
		t.Fatalf("run %+v", run)
	}
}

func TestRunMaskKeepsNumbers(t *testing.T) {
	ctx := context.Background()
	src := `export const meta = { name: "Numbers" } satisfies Meta

// Returns numbers that contain a short secret's digits
export async function run() {
  log("pin 1234 at", 12345)
  return { n: 12345, at: [1234, 5], label: "pin 1234", "k1234": true }
}
`
	e := setupWith(t, map[string]string{"numbers": src}, newFakeVars("1234"))
	run, err := e.runner.Start(ctx, runs.StartInput{Slug: "numbers"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ = e.runner.Wait(ctx, run.ID, 30*time.Second)
	if run.Status != runs.StatusOK || string(run.Result) != `{"at":[1234,5],"k***":true,"label":"pin ***","n":12345}` {
		t.Fatalf("result %s (%+v)", run.Result, run)
	}
	if len(run.Log) == 0 || strings.Contains(run.Log[len(run.Log)-1].Text, "pin 1234") {
		t.Fatalf("log %+v", run.Log)
	}
}
