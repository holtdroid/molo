// Package scripthost runs one bundled TypeScript script in goja inside the
// `molo script-host` subprocess and talks to the server over JSON lines on
// stdin and stdout. The API table below is the single source of the goja
// bindings and of molo.d.ts.
package scripthost

import (
	"slices"
	"strings"
)

// Binding is one function of the script API. Remote bindings are calls the
// server answers; the rest run inside the host.
type Binding struct {
	Name    string
	TS      string
	Doc     string
	JS      string
	Remote  bool
	Mutates bool
}

var API = []Binding{
	{
		Name: "log", TS: "(...args: unknown[]): void", Doc: "A line in the run log.", Remote: true,
		JS: `(...args) => { call("log", {text: args.map(a => typeof a === "string" ? a : (JSON.stringify(a) ?? String(a))).join(" ").slice(0, 4000)}) }`,
	},
	{
		Name: "sleep", TS: "(ms: number): Promise<void>", Doc: "Waits up to 60 s.",
		JS: `async (ms) => { call("sleep", {ms: Number(ms)}) }`,
	},
	{
		Name: "step", TS: "(spec: Step): Promise<StepResult>",
		Doc: "One idempotent unit of work: skipped when done() is true, otherwise act() and then verify() must be truthy. When another executor takes the device in between, it starts over from done(); atomic: true keeps the device for up to 30 s.",
		JS: `async (spec) => {
  if (!spec || typeof spec.why !== "string" || !spec.why.trim()) throw new Error("step needs why: what it does and why, in plain words");
  if (typeof spec.act !== "function") throw new Error("step needs act()");
  const id = call("step.begin", {why: spec.why.slice(0, 1000), atomic: spec.atomic === true});
  for (let attempt = 0; ; attempt++) {
    try {
      if (typeof spec.done === "function" && await spec.done()) {
        call("step.end", {id, status: "skipped"});
        return {status: "skipped"};
      }
      await spec.act();
      if (typeof spec.verify === "function" && !(await spec.verify())) throw new Error("verify failed: " + spec.why);
      call("step.end", {id, status: "ok"});
      return {status: "ok"};
    } catch (e) {
      const msg = String(e && e.message || e);
      if (msg.startsWith("preempted:") && attempt < 5) continue;
      call("step.end", {id, status: "failed", error: msg.slice(0, 4000)});
      throw e;
    }
  }
}`,
	},
	{
		Name: "stage", TS: "(slug: string, params?: Record<string, unknown>): Promise<unknown>",
		Doc: "Runs another saved script as a stage of this run, on the same device and lease, and returns its result. Its needs are cut to this run's; stages nest at most 3 deep. Pass the slug as a string literal.", Remote: true,
		JS: `async (slug, params) => call("stage", {slug: String(slug), params: params === undefined ? {} : params})`,
	},
	{
		Name: "notify", TS: "(n: Notify): Promise<void>",
		Doc: "A notification in the owner's Agents inbox, sent as this script: title up to 80 characters, body up to 1 KiB of markdown without links. 10 an hour; secrets are masked.", Remote: true,
		JS: `async (n) => { call("notify", n) }`,
	},
	{
		Name: "device.look", TS: "(action: LookAction, opts?: LookOptions): Promise<string>",
		Doc: "molo_look on the run's device: ui (element tree), state, apps or activity.", Remote: true,
		JS: `async (action, opts) => call("device.look", Object.assign({}, opts, {action}))`,
	},
	{
		Name: "device.do", TS: "(steps: DoStep[], opts?: DoOptions): Promise<DoResult>",
		Doc: "A molo_do batch on the run's device; rejects when a step fails.", Remote: true, Mutates: true,
		JS: `async (steps, opts) => call("device.do", Object.assign({}, opts, {steps}))`,
	},
	{
		Name: "vars.get", TS: "(name: string): Promise<string | undefined>",
		Doc: "A plain variable listed in meta.vars, the script's own value first; undefined when the owner has not set it.", Remote: true,
		JS: `async (name) => call("vars.get", {name: String(name)})`,
	},
	{
		Name: "secret", TS: "(name: string): Secret",
		Doc: "A handle to a secret listed in meta.secrets: pass it as the text of a type step. The value never reaches the script.",
		JS:  `(name) => Object.freeze({$secret: String(name)})`,
	},
	{
		Name: "login.info", TS: "(entry: string): Promise<LoginInfo>",
		Doc: "A login's title, username, apps and sites; the entry must be in meta.secrets. The password is never returned.", Remote: true,
		JS: `async (entry) => call("login.info", {entry: String(entry)})`,
	},
	{
		Name: "login.fill", TS: "(entry: string, fields: LoginFields): Promise<DoResult>",
		Doc: "Types a login's username and password into the given fields on the device; the values never reach the script.", Remote: true, Mutates: true,
		JS: `async (entry, fields) => call("login.fill", Object.assign({}, fields, {entry: String(entry)}))`,
	},
	{
		Name: "login.totp", TS: "(entry: string): Secret",
		Doc: "A handle to the login's current one-time code: pass it as the text of a type step. The code never reaches the script.",
		JS:  `(entry) => Object.freeze({$totp: String(entry)})`,
	},
}

const types = `type Capability = "screen" | "input"
type LookAction = "ui" | "state" | "apps" | "activity"
interface LookOptions { find?: string; maxNodes?: number; limit?: number }
type Target = string | string[] | [number, number] | { x: number; y: number }
type DoStep = { type?: string | Secret; [verb: string]: unknown; note?: string; optional?: boolean; timeoutMs?: number }
interface DoOptions { observe?: "diff" | "tree" | "none"; timeoutMs?: number; note?: string }
interface DoResult { ok: true; completed: number; device: string; observed?: string }
interface Step {
  why: string
  done?: () => unknown | Promise<unknown>
  act: () => unknown | Promise<unknown>
  verify?: () => unknown | Promise<unknown>
  atomic?: boolean
}
interface StepResult { status: "ok" | "skipped" }
interface Secret { readonly $secret?: string; readonly $totp?: string }
interface LoginInfo { title: string; username?: string; apps: string[]; sites: string[]; hasTotp: boolean }
interface LoginFields { username?: Target; password?: Target; submit?: boolean; note?: string }
type NotifyLevel = "info" | "success" | "warning" | "action"
interface NotifyAction { kind: "open-card" | "run-script" | "open-device" | "open-task"; ref: string; label?: string }
interface Notify { title: string; body?: string; level?: NotifyLevel; task?: string; actions?: NotifyAction[] }
interface Meta {
  name: string
  description?: string
  icon?: string
  app?: string
  needs?: Capability[]
  timeout?: number
  maxWait?: number
  vars?: string[]
  secrets?: string[]
}
declare const params: Record<string, unknown>
`

// DTS is molo.d.ts generated from API.
func DTS() string {
	var b strings.Builder
	b.WriteString("// molo.d.ts: generated by Molo from its script API table\n\n")
	b.WriteString(types)
	b.WriteByte('\n')
	spaces := map[string][]Binding{}
	var order []string
	for _, f := range API {
		ns, name, ok := strings.Cut(f.Name, ".")
		if !ok {
			b.WriteString("/** " + f.Doc + " */\ndeclare function " + f.Name + f.TS + "\n")
			continue
		}
		if !slices.Contains(order, ns) {
			order = append(order, ns)
		}
		spaces[ns] = append(spaces[ns], Binding{Name: name, TS: f.TS, Doc: f.Doc})
	}
	for _, ns := range order {
		b.WriteString("declare const " + ns + ": {\n")
		for _, f := range spaces[ns] {
			b.WriteString("  /** " + f.Doc + " */\n  " + f.Name + f.TS + "\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// Mutating lists the API calls that change a device, for the save-time lint.
func Mutating() []string {
	var out []string
	for _, f := range API {
		if f.Mutates {
			out = append(out, f.Name)
		}
	}
	return out
}

func prelude() string {
	var b strings.Builder
	b.WriteString("(function (call) {\n")
	b.WriteString(`for (const f of [function () {}, async function () {}, function* () {}]) {
  Object.defineProperty(Object.getPrototypeOf(f), "constructor", {value: undefined});
}
delete globalThis.eval;
delete globalThis.Function;
`)
	spaces := map[string]bool{}
	for _, f := range API {
		ns, name, ok := strings.Cut(f.Name, ".")
		if !ok {
			b.WriteString("globalThis." + f.Name + " = " + f.JS + ";\n")
			continue
		}
		if !spaces[ns] {
			spaces[ns] = true
			b.WriteString("globalThis." + ns + " = {};\n")
		}
		b.WriteString("globalThis." + ns + "[" + quote(name) + "] = " + f.JS + ";\n")
	}
	for ns := range spaces {
		b.WriteString("Object.freeze(globalThis." + ns + ");\n")
	}
	b.WriteString("})(__molo_call);\ndelete globalThis.__molo_call;\n")
	return b.String()
}

func quote(s string) string { return `"` + s + `"` }
