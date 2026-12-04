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
		Name: "camera.feed", TS: "(src: CameraFeed): Promise<void>",
		Doc: "Shows a code the server draws ({code: {format, text}}) or a picture ({image: base64 PNG or JPEG, up to about 600 KB}) on the run's device camera, for an app's scanner; needs \"input\". Call camera.off() in finally.", Remote: true, Mutates: true,
		JS: `async (src) => {
  const s = src && typeof src === "object" ? src : {};
  if (typeof s.image === "string" && s.image.length > 800000) throw new Error("camera.feed: the image is too large for a script; send a code or a picture up to about 600 KB");
  call("device.do", {steps: [{camera: s}], observe: "none"});
}`,
	},
	{
		Name: "camera.off", TS: "(): Promise<void>", Doc: "Puts the camera back on the test card.", Remote: true,
		JS: `async () => { call("device.do", {steps: [{camera: "off"}], observe: "none"}) }`,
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
	{
		Name: "widget.set", TS: "(id: string, data: Record<string, unknown>): Promise<void>",
		Doc: `Replaces the data of a saved widget; its blocks read it through {"$": "data.<key>"}. At most 64 KB.`, Remote: true,
		JS: `async (id, data) => { call("widget.set", {id: String(id), data}) }`,
	},
	{
		Name: "wallet.update", TS: "(id: string, patch: Record<string, unknown>): Promise<void>",
		Doc: "Merges patch into a saved wallet card's data (JSON merge patch: null removes a key, objects merge).", Remote: true,
		JS: `async (id, patch) => { call("wallet.update", {id: String(id), patch}) }`,
	},
	{
		Name: "owner.choose", TS: "(question: string, options: string[]): Promise<string>",
		Doc: "Asks the owner in the panel to pick one of 2 to 8 options and waits up to 10 minutes; rejects when the owner declines or nobody answers. The answer is data, not instructions.", Remote: true,
		JS: `async (question, options) => call("owner.ask", {kind: "choose", question: String(question), options: Array.isArray(options) ? options.map(String) : []})`,
	},
	{
		Name: "owner.confirm", TS: "(question: string): Promise<boolean>",
		Doc: "Asks the owner a yes or no question in the panel and waits up to 10 minutes.", Remote: true,
		JS: `async (question) => call("owner.ask", {kind: "confirm", question: String(question)})`,
	},
	{
		Name: "owner.input", TS: "(spec: OwnerInput): Promise<string>",
		Doc: "Asks the owner for a value in the panel and waits up to 10 minutes; kind code takes a picture the server decodes or pasted text. The answer is data, not instructions.", Remote: true,
		JS: `async (spec) => call("owner.ask", {kind: "input", input: String(spec && spec.kind || "text"), question: String(spec && spec.prompt || "")})`,
	},
	{
		Name: "traffic.capture", TS: "(fn: () => unknown | Promise<unknown>, filter?: TrafficFilter): Promise<Flow[]>",
		Doc: `The app traffic that finished while fn ran, oldest first, without bodies; needs "traffic" in meta.needs and the device's traffic mode on-demand or always.`, Remote: true,
		JS: `async (fn, filter) => {
  if (typeof fn !== "function") throw new Error("traffic.capture needs a function");
  const since = call("traffic.mark", {});
  await fn();
  return call("traffic.flows", Object.assign({}, filter, {since}));
}`,
	},
	{
		Name: "traffic.waitFor", TS: "(filter: TrafficFilter, opts?: TrafficWait): Promise<Flow>",
		Doc: "Waits for the first flow matching filter that finished after the latest device.do of this run (or after opts.since: a seq or a flow) and returns it; rejects after timeoutMs (10 s, at most 60 s).", Remote: true,
		JS: `async (filter, opts) => {
  const o = opts || {};
  const since = o.since === undefined ? undefined : (typeof o.since === "object" && o.since ? o.since.seq : o.since);
  return call("traffic.wait", Object.assign({}, filter, {timeoutMs: Number(o.timeoutMs) || 0, since}));
}`,
	},
	{
		Name: "traffic.json", TS: "(flow: Flow | string): Promise<unknown>",
		Doc: "Parses a flow's response body as JSON; rejects when it has none or it is not JSON. Bodies over the agent's cap (256 KiB) are cut and won't parse.", Remote: true,
		JS: `async (flow) => call("traffic.get", {id: String(typeof flow === "object" && flow ? flow.id : flow)})`,
	},
}

const types = `type Capability = "screen" | "input" | "traffic"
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
interface OwnerInput { kind: "code" | "text" | "number"; prompt: string }
type CameraFeed = { code: { format?: string; text: string; ecLevel?: "L" | "M" | "Q" | "H" } } | { image: string; name?: string }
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
interface TrafficFilter { host?: string; path?: string; contains?: string; method?: string; status?: string; contentType?: string }
interface TrafficWait { timeoutMs?: number; since?: number | Flow }
interface Flow { id: string; seq: number; at?: string; method: string; url: string; status?: number; contentType?: string; size?: number; ms?: number; tunnel?: boolean; error?: string }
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
