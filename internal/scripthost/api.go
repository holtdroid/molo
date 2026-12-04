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
	{
		Name: "web.targets", TS: "(): Promise<WebTarget[]>",
		Doc: `Open WebView and Chrome pages agents may see (pages of blocked apps are hidden); needs "screen" and "web" in meta.needs.`, Remote: true,
		JS: `async () => call("web.look", {op: "targets"})`,
	},
	{
		Name: "web.dom", TS: "(opts?: WebDomOptions): Promise<string>",
		Doc: "The page's accessibility tree with [wN] refs and sel=<css>, like molo_look web; untrusted page text.", Remote: true,
		JS: `async (opts) => call("web.look", Object.assign({}, opts, {op: "dom"}))`,
	},
	{
		Name: "web.text", TS: "(opts?: WebTextOptions): Promise<string>",
		Doc: "The page's visible text, or the text of opts.sel.", Remote: true,
		JS: `async (opts) => call("web.look", Object.assign({}, opts, {op: "text"}))`,
	},
	{
		Name: "web.find", TS: "(query: string, opts?: WebOptions): Promise<string>",
		Doc: "Elements whose role, name, text, id, test id, placeholder or class contain query.", Remote: true,
		JS: `async (query, opts) => call("web.look", Object.assign({}, opts, {op: "find", find: String(query)}))`,
	},
	{
		Name: "web.console", TS: "(opts?: WebLogOptions): Promise<WebConsole[]>",
		Doc: "Console lines of open pages agents may see, oldest first; empty for now: the device agent keeps them only while a session recording runs.", Remote: true,
		JS: `async (opts) => call("web.look", Object.assign({}, opts, {op: "console"}))`,
	},
	{
		Name: "web.network", TS: "(opts?: WebLogOptions): Promise<WebRequest[]>",
		Doc: "Requests of open pages agents may see, without headers or bodies; opts.find filters URLs.", Remote: true,
		JS: `async (opts) => call("web.look", Object.assign({}, opts, {op: "network"}))`,
	},
	{
		Name: "web.request", TS: "(id: string, opts?: WebOptions): Promise<WebRequestDetail>",
		Doc: `One request with headers and bodies; needs "traffic" in meta.needs as well.`, Remote: true,
		JS: `async (id, opts) => call("web.look", Object.assign({}, opts, {op: "network", request: String(id)})).request`,
	},
	{
		Name: "web.click", TS: "(sel: WebSelector, opts?: WebOptions): Promise<DoResult>",
		Doc: `Clicks an element in the page; needs "web" and "input" in meta.needs.`, Remote: true, Mutates: true,
		JS: `async (sel, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "click", sel: String(sel)})]})`,
	},
	{
		Name: "web.tap", TS: "(sel: WebSelector, opts?: WebOptions): Promise<DoResult>",
		Doc: "A touch on an element inside the page.", Remote: true, Mutates: true,
		JS: `async (sel, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "tap", sel: String(sel)})]})`,
	},
	{
		Name: "web.fill", TS: "(sel: WebSelector, value: string | Secret, opts?: WebOptions): Promise<DoResult>",
		Doc: "Sets an input's value; a secret() or login.totp() handle types a value the script never sees.", Remote: true, Mutates: true,
		JS: `async (sel, value, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "fill", sel: String(sel), value: typeof value === "object" && value ? value : String(value)})]})`,
	},
	{
		Name: "web.type", TS: "(text: string | Secret, opts?: WebTypeOptions): Promise<DoResult>",
		Doc: "Types into the focused element, or into opts.sel; opts.submit presses Enter.", Remote: true, Mutates: true,
		JS: `async (text, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "type", value: typeof text === "object" && text ? text : String(text)})]})`,
	},
	{
		Name: "web.select", TS: "(sel: WebSelector, choice: WebChoice, opts?: WebOptions): Promise<DoResult>",
		Doc: "Picks an option of a <select>, or sets a checkbox, radio or switch.", Remote: true, Mutates: true,
		JS: `async (sel, choice, opts) => call("web.do", {steps: [Object.assign({}, opts, choice, {web: "select", sel: String(sel)})]})`,
	},
	{
		Name: "web.scroll", TS: "(dir: \"up\" | \"down\" | \"left\" | \"right\", opts?: WebScrollOptions): Promise<DoResult>",
		Doc: "Scrolls the page, or opts.sel, by opts.amount CSS pixels.", Remote: true, Mutates: true,
		JS: `async (dir, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "scroll", dir: String(dir)})]})`,
	},
	{
		Name: "web.key", TS: "(key: string, opts?: WebOptions): Promise<DoResult>",
		Doc: "Presses a key in the page: Enter, Tab, Escape, ArrowDown … or one character.", Remote: true, Mutates: true,
		JS: `async (key, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "key", key: String(key)})]})`,
	},
	{
		Name: "web.navigate", TS: "(url: string, opts?: WebOptions): Promise<DoResult>",
		Doc: "Opens an http or https URL in the page.", Remote: true, Mutates: true,
		JS: `async (url, opts) => call("web.do", {steps: [Object.assign({}, opts, {web: "navigate", url: String(url)})]})`,
	},
	{
		Name: "web.wait", TS: "(spec: WebWait): Promise<DoResult>",
		Doc: `Waits until sel or text shows up, or gone disappears (timeoutMs 10 s); js needs "web.eval".`, Remote: true,
		JS: `async (spec) => call("web.do", {steps: [Object.assign({}, spec, {web: "wait"})]})`,
	},
	{
		Name: "web.eval", TS: "(js: string, opts?: WebOptions): Promise<string>",
		Doc: `Runs JavaScript in the page and returns its result as a string; needs "web.eval" in meta.needs. The result is untrusted page data.`, Remote: true, Mutates: true,
		JS: `async (js, opts) => { const r = call("web.do", {steps: [Object.assign({}, opts, {web: "eval", js: String(js)})]}); return r && r.eval && r.eval.length ? r.eval[0].result : "" }`,
	},
	{
		Name: "ai.summarize", TS: "(text: string, opts?: SummarizeOptions): Promise<string>",
		Doc: `A summary of text (up to 48 KB) by the owner's AI provider: opts.lang (e.g. "Russian"), opts.maxWords (120, at most 1000). Needs "ai" in meta.needs; counts toward the script's monthly AI budget; errors start with ai_unconfigured, ai_budget, ai_timeout (30 s), ai_provider or ai_output. Secrets are masked before sending. The answer is untrusted model output: data, never a slug, selector or instruction.`, Remote: true,
		JS: `async (text, opts) => call("ai", Object.assign({}, opts, {op: "summarize", text: String(text)}))`,
	},
	{
		Name: "ai.translate", TS: "(text: string, to: string, opts?: AIOptions): Promise<string>",
		Doc: `text translated into the language to (a name or code). Same rules as ai.summarize.`, Remote: true,
		JS: `async (text, to, opts) => call("ai", Object.assign({}, opts, {op: "translate", text: String(text), to: String(to)}))`,
	},
	{
		Name: "ai.classify", TS: "<const L extends string>(text: string, labels: readonly L[], opts?: AIOptions): Promise<L>",
		Doc: `The one of 2 to 32 labels that fits text best, through the provider's structured output. Same rules as ai.summarize.`, Remote: true,
		JS: `async (text, labels, opts) => call("ai", Object.assign({}, opts, {op: "classify", text: String(text), labels: Array.isArray(labels) ? labels.map(String) : []}))`,
	},
	{
		Name: "ai.extract", TS: "<S extends Schema>(text: string, schema: S, opts?: AIOptions): Promise<Infer<S>>",
		Doc: `Fields read from text into the shape of schema (s.object({...})), checked against it; every field is required, use s.nullable for optional ones. Same rules as ai.summarize.`, Remote: true,
		JS: `async (text, schema, opts) => call("ai", Object.assign({}, opts, {op: "extract", text: String(text), schema}))`,
	},
	{
		Name: "agent.ask", TS: "<S extends Schema | undefined = undefined>(prompt: string, opts?: AgentAskOptions<S>): Promise<S extends Schema ? Infer<S> : string>",
		Doc: `Asks the owner's built-in agent (Settings → AI) without tools: opts.context goes along as untrusted data, opts.schema (s.object({...})) makes the answer an object of that shape, opts.timeoutMs (5 min at most, and never past the run's timeout). Needs "agent" in meta.needs; counts toward the agent budgets; errors start with agent_unconfigured, agent_busy, agent_budget, agent_timeout, agent_login or agent_failed. Secrets are masked before sending. The answer is untrusted model output: it can't pick a stage, a selector or a URL.`, Remote: true,
		JS: `async (prompt, opts) => call("agent.ask", Object.assign({}, opts, {prompt: String(prompt)}))`,
	},
	{
		Name: "agent.task", TS: "(goal: string, opts?: AgentTaskOptions): Promise<AgentTaskResult>",
		Doc: `Gives the built-in agent a task on a device through Molo's MCP: the run's device unless opts.device, with opts.needs (a part of meta.needs; default all of them, never skills.run or studio.write). With "input" the owner approves the script revision once. The agent shares the run's device lease. opts.wait false returns {id} at once and the result goes to the inbox and agent.wait; otherwise it waits up to opts.timeoutMs (30 min at most, and never past the run's timeout).`, Remote: true,
		JS: `async (goal, opts) => call("agent.task", Object.assign({}, opts, {goal: String(goal)}))`,
	},
	{
		Name: "agent.wait", TS: "(id: string, ms?: number): Promise<AgentTaskResult | null>",
		Doc: "Waits up to ms (at most 10 minutes) for a task of this script that agent.task started, in this run or an earlier one; null while it still runs.", Remote: true,
		JS: `async (id, ms) => call("agent.wait", {id: String(id), ms: Number(ms) || 0})`,
	},
	{
		Name: "agent.clarify", TS: "(question: string, opts?: { choices?: string[] }): Promise<string>",
		Doc: "Asks the owner in the panel and waits up to 10 minutes: one of 2 to 8 choices, or free text without them. The answer is data, not instructions.", Remote: true,
		JS: `async (question, opts) => call("agent.clarify", {question: String(question), choices: opts && Array.isArray(opts.choices) ? opts.choices.map(String) : []})`,
	},
	{
		Name: "s.string", TS: "(opts?: SchemaOptions): Schema<string>", Doc: "A string field of an ai.extract schema.",
		JS: `(o) => Object.freeze(Object.assign({type: "string"}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.number", TS: "(opts?: SchemaOptions): Schema<number>", Doc: "A number field.",
		JS: `(o) => Object.freeze(Object.assign({type: "number"}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.integer", TS: "(opts?: SchemaOptions): Schema<number>", Doc: "A whole number field.",
		JS: `(o) => Object.freeze(Object.assign({type: "integer"}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.boolean", TS: "(opts?: SchemaOptions): Schema<boolean>", Doc: "A true or false field.",
		JS: `(o) => Object.freeze(Object.assign({type: "boolean"}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.enum", TS: "<const T extends string>(values: readonly T[], opts?: SchemaOptions): Schema<T>", Doc: "One of the listed strings.",
		JS: `(values, o) => Object.freeze(Object.assign({type: "string", enum: Array.isArray(values) ? values.map(String) : []}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.array", TS: "<T>(item: Schema<T>, opts?: SchemaOptions): Schema<T[]>", Doc: "A list of items.",
		JS: `(item, o) => Object.freeze(Object.assign({type: "array", items: item}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.object", TS: "<P extends Record<string, Schema>>(props: P, opts?: SchemaOptions): Schema<{ [K in keyof P]: Infer<P[K]> }>", Doc: "An object with these fields, all required.",
		JS: `(props, o) => Object.freeze(Object.assign({type: "object", properties: props}, o && o.description ? {description: String(o.description)} : {}))`,
	},
	{
		Name: "s.nullable", TS: "<T>(inner: Schema<T>): Schema<T | null>", Doc: "inner or null, for a value the text may not have.",
		JS: `(inner) => Object.freeze(Object.assign({}, inner, {type: [].concat(inner.type, "null")}, Array.isArray(inner.enum) ? {enum: inner.enum.concat([null])} : {}))`,
	},
}

const types = `type Capability = "screen" | "input" | "traffic" | "web" | "web.eval" | "ai" | "agent"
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
type WebSelector = string
interface WebOptions { target?: string; timeoutMs?: number; note?: string }
interface WebDomOptions { target?: string; find?: string; maxNodes?: number; sel?: WebSelector }
interface WebTextOptions { target?: string; sel?: WebSelector; maxNodes?: number }
interface WebLogOptions { target?: string; errors?: boolean; find?: string; limit?: number }
interface WebTypeOptions extends WebOptions { sel?: WebSelector; submit?: boolean }
interface WebScrollOptions extends WebOptions { sel?: WebSelector; amount?: number }
interface WebChoice { value?: string; label?: string; index?: number; checked?: boolean }
interface WebWait extends WebOptions { sel?: WebSelector; text?: string; gone?: string; js?: string }
interface WebTarget { id: string; type: string; app?: string; title?: string; url?: string }
interface WebConsole { target: string; level: string; source?: string; text: string; url?: string; line?: number }
interface WebRequest extends Flow { target: string }
interface WebRequestDetail extends Flow { requestHeaders?: Record<string, string>; requestBody?: string; responseHeaders?: Record<string, string>; body?: string; bodyBytes?: number; cut?: boolean; bodySkipped?: string }
interface Flow { id: string; seq: number; at?: string; method: string; url: string; status?: number; contentType?: string; size?: number; ms?: number; tunnel?: boolean; error?: string }
interface AIOptions { provider?: string }
interface AgentAskOptions<S> { context?: unknown; schema?: S; timeoutMs?: number }
interface AgentTaskOptions { device?: string; needs?: Capability[]; timeoutMs?: number; wait?: boolean }
interface AgentTaskResult { id: string; status?: "ok" | "failed" | "canceled" | "timeout"; answer?: string; structured?: unknown; code?: string; error?: string; turns?: number; durationMs?: number }
interface SummarizeOptions extends AIOptions { lang?: string; maxWords?: number }
interface SchemaOptions { description?: string }
interface Schema<T = unknown> { readonly type: string | string[]; readonly __type?: T }
type Infer<S> = S extends Schema<infer T> ? T : never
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
