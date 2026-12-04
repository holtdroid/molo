import type { WidgetView } from "@/api/types"

export type Ref = { $: string }
export type Value = string | number | boolean | Ref
export type Icon = { app?: string; icon?: string }
export type Tone = "" | "muted" | "accent" | "agent" | "ok" | "warn" | "danger"
export type ListItem = { title: string; subtitle?: string; trailing?: string; icon?: Icon }

export type Block =
  | { text: { md: Value; tone?: Tone } }
  | { stat: { label: string; value: Value; unit?: string; delta?: Value } }
  | { progress: { label: string; value: Value; max: Value } }
  | { tier: { name: Value; next?: Value; progress?: Value } }
  | { list: { items: ListItem[] | Ref; max?: number } }
  | { chart: { kind: "line" | "bar" | "spark"; series: { name: string; points: number[] | Ref }[] } }
  | { code: { format: string; text: Value; caption?: string; number?: Value; ecLevel?: string; version?: number } }
  | { image: Icon }
  | { button: { label: string; run: string; params?: unknown; confirm?: string } }
  | { row: { blocks: Block[] } }
  | { divider: Record<string, never> }
  | { updated: { at: Value; by?: Value } }

export type Refresh = { run: string; every: string }

export type WidgetSpec = {
  id: string
  title: string
  icon?: Icon
  description?: string
  size: "s" | "m" | "l"
  blocks: Block[]
  refresh?: Refresh
}

export type ActionInput = { kind: "code" | "text" | "number" | "photo"; prompt?: string }
export type WalletAction = { label: string; run: string; params?: unknown; confirm?: string; input?: ActionInput }

export type WalletSpec = {
  kind: "wallet"
  id?: string
  program: string
  icon?: Icon
  fields?: Record<string, Value>
  code?: { format: string; text: Value; ecLevel?: string; version?: number }
  actions?: WalletAction[]
  refresh?: Refresh
}

export type Data = Record<string, unknown>

export const MAX_RESOLVED = 2000
export const MAX_LIST = 20
export const MAX_LABEL = 80
export const MAX_SHORT = 24
export const MAX_STORED_POINTS = 90
export const MAX_POINT = 1e12
export const MAX_SERIES = 3

export const blockTypes = [
  "text",
  "stat",
  "progress",
  "tier",
  "list",
  "chart",
  "code",
  "image",
  "button",
  "row",
  "divider",
  "updated",
] as const
export type BlockType = (typeof blockTypes)[number]

export function blockType(b: Block): BlockType | undefined {
  const keys = Object.keys(b)
  if (keys.length !== 1) return undefined
  const k = keys[0] as BlockType
  return blockTypes.includes(k) ? k : undefined
}

export function isRef(v: unknown): v is Ref {
  return typeof v === "object" && v !== null && !Array.isArray(v) && typeof (v as Ref).$ === "string"
}

export function lookup(data: Data, path: string): unknown {
  if (!path.startsWith("data.")) return undefined
  let cur: unknown = data
  for (const k of path.slice(5).split(".")) {
    if (typeof cur !== "object" || cur === null || Array.isArray(cur) || !Object.hasOwn(cur, k)) return undefined
    cur = (cur as Record<string, unknown>)[k]
  }
  return cur
}

function resolve(data: Data, v: Value | undefined): unknown {
  if (v === undefined) return undefined
  return isRef(v) ? lookup(data, v.$) : v
}

export function clampRunes(s: string, n: number): string {
  const r = Array.from(s)
  return r.length <= n ? s : r.slice(0, n - 1).join("") + "…"
}

export function formatScalar(x: unknown): string {
  switch (typeof x) {
    case "string":
      return x
    case "boolean":
      return String(x)
    case "number":
      return Number.isFinite(x) ? formatNumber(x) : ""
  }
  return ""
}

function formatNumber(n: number): string {
  if (Number.isInteger(n) && Math.abs(n) < 1e21) return n.toFixed(0)
  const s = String(n)
  if (!s.includes("e")) return s
  return n.toFixed(20).replace(/\.?0+$/, "")
}

export function str(data: Data, v: Value | undefined): string {
  return clampRunes(formatScalar(resolve(data, v)), MAX_RESOLVED)
}

export function num(data: Data, v: Value | undefined): number | undefined {
  const x = resolve(data, v)
  let f: number
  if (typeof x === "number") f = x
  else if (typeof x === "string" && x.trim() !== "") f = Number(x.trim())
  else return undefined
  return Number.isFinite(f) ? f : undefined
}

const packageRe = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$/
const slugRe = /^[a-z0-9][a-z0-9-]{0,62}$/

export function validIcon(ic: unknown): ic is Icon {
  if (typeof ic !== "object" || ic === null) return false
  const { app, icon } = ic as Icon
  if (app && icon) return false
  if (app) return app.length <= 255 && packageRe.test(app)
  if (icon) return icon.startsWith("svg:") && slugRe.test(icon.slice(4))
  return false
}

export function items(data: Data, it: ListItem[] | Ref, limit?: number): ListItem[] {
  let list: unknown = isRef(it) ? lookup(data, it.$) : it
  if (!Array.isArray(list)) list = []
  const max = !limit || limit <= 0 || limit > MAX_LIST ? MAX_LIST : limit
  const out: ListItem[] = []
  for (const raw of (list as unknown[]).slice(0, max)) {
    if (typeof raw !== "object" || raw === null) continue
    const r = raw as Record<string, unknown>
    const text = (k: string, n: number) => {
      const v = r[k]
      return typeof v === "string" ? clampRunes(v, n) : ""
    }
    out.push({
      title: text("title", MAX_LABEL),
      subtitle: text("subtitle", MAX_LABEL),
      trailing: text("trailing", MAX_SHORT),
      icon: validIcon(r.icon) ? r.icon : undefined,
    })
  }
  return out
}

export function points(data: Data, p: number[] | Ref): number[] {
  let pts: number[] = []
  if (isRef(p)) {
    const raw = lookup(data, p.$)
    if (Array.isArray(raw)) pts = raw.filter((x): x is number => typeof x === "number")
  } else {
    pts = p
  }
  if (pts.length > MAX_STORED_POINTS) pts = pts.slice(pts.length - MAX_STORED_POINTS)
  return pts.filter((f) => !Number.isNaN(f)).map((f) => Math.max(-MAX_POINT, Math.min(MAX_POINT, f)))
}

export type Span = { text: string; bold?: boolean; italic?: boolean; code?: boolean }
export type MdBlock = { bullet?: boolean; heading?: boolean; gap?: boolean; spans: Span[] }

const inlineRe = /\*\*[^*\n]+\*\*|`[^`\n]+`|\*[^*\s][^*\n]*\*/g

export function parseInline(s: string): Span[] {
  const spans: Span[] = []
  let last = 0
  for (const m of s.matchAll(inlineRe)) {
    const i = m.index
    if (i > last) spans.push({ text: s.slice(last, i) })
    const tok = m[0]
    if (tok.startsWith("**")) spans.push({ text: tok.slice(2, -2), bold: true })
    else if (tok.startsWith("`")) spans.push({ text: tok.slice(1, -1), code: true })
    else spans.push({ text: tok.slice(1, -1), italic: true })
    last = i + tok.length
  }
  if (last < s.length) spans.push({ text: s.slice(last) })
  return spans
}

export function parseMarkdown(s: string): MdBlock[] {
  const out: MdBlock[] = []
  let para: string[] = []
  const flush = () => {
    if (para.length > 0) {
      out.push({ spans: parseInline(para.join(" ")) })
      para = []
    }
  }
  for (const line of s.replaceAll("\r\n", "\n").split("\n")) {
    const t = line.trim()
    if (t === "") {
      flush()
      if (out.length > 0 && !out.at(-1)?.gap) out.push({ gap: true, spans: [] })
    } else if (t.startsWith("- ") || t.startsWith("* ")) {
      flush()
      out.push({ bullet: true, spans: parseInline(t.slice(2).trim()) })
    } else if (t.startsWith("#")) {
      flush()
      out.push({ heading: true, spans: parseInline(t.replace(/^#+/, "").trim()) })
    } else {
      para.push(t)
    }
  }
  flush()
  while (out.at(-1)?.gap) out.pop()
  return out
}

export function deltaTone(delta: string): Tone {
  if (delta.startsWith("+")) return "ok"
  if (delta.startsWith("-") || delta.startsWith("−")) return "danger"
  return "muted"
}

export const clamp01 = (f: number) => Math.max(0, Math.min(1, f))

export function pct(f: number): string {
  return (clamp01(f) * 100).toFixed(1) + "%"
}

export function progressView(data: Data, p: { value: Value; max: Value }): { text: string; frac: number } {
  const v = num(data, p.value) ?? 0
  const m = num(data, p.max) ?? 0
  return { text: formatScalar(v) + " / " + formatScalar(m), frac: m > 0 ? clamp01(v / m) : 0 }
}

const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
const rfc3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/

export function updatedText(data: Data, u: { at: Value; by?: Value }): string {
  let at = str(data, u.at)
  if (rfc3339.test(at)) {
    const d = new Date(at)
    if (!Number.isNaN(d.getTime())) {
      const hh = String(d.getUTCHours()).padStart(2, "0")
      const mm = String(d.getUTCMinutes()).padStart(2, "0")
      at = `${months[d.getUTCMonth()]} ${d.getUTCDate()}, ${hh}:${mm} UTC`
    }
  }
  let text = "Updated " + at
  const by = u.by === undefined ? "" : str(data, u.by)
  if (by) text += " · " + by
  return text
}

export const chartColors = ["var(--primary)", "var(--agent)", "var(--ok)"]
export const CHART_W = 320
export const CHART_H = 96
export const CHART_SPARK = 32

export type ChartView = {
  kind: "line" | "bar" | "spark"
  series: { name: string; points: number[]; color: string }[]
  min: number
  max: number
  count: number
}

export function chartView(data: Data, c: Extract<Block, { chart: unknown }>["chart"]): ChartView {
  const v: ChartView = { kind: c.kind, series: [], min: 0, max: 0, count: 0 }
  let first = true
  c.series.slice(0, MAX_SERIES).forEach((s, i) => {
    const pts = points(data, s.points)
    for (const p of pts) {
      if (first) {
        v.min = p
        v.max = p
        first = false
      }
      v.min = Math.min(v.min, p)
      v.max = Math.max(v.max, p)
    }
    v.count = Math.max(v.count, pts.length)
    v.series.push({ name: s.name, points: pts, color: chartColors[i] ?? "var(--primary)" })
  })
  if (v.kind === "bar" && v.min > 0) v.min = 0
  if (v.max === v.min) v.max = v.min + 1
  return v
}

export const chartHeight = (k: ChartView["kind"]) => (k === "spark" ? CHART_SPARK : CHART_H)

const y = (c: ChartView, v: number, h: number) => h - 2 - ((v - c.min) / (c.max - c.min)) * (h - 4)
const f2 = (n: number) => n.toFixed(2)

export function linePoints(c: ChartView, pts: number[]): string {
  const h = chartHeight(c.kind)
  const n = pts.length
  return pts
    .map((v, i) => {
      const x = n > 1 ? 2 + (i / (n - 1)) * (CHART_W - 4) : CHART_W / 2
      return f2(x) + "," + f2(y(c, v, h))
    })
    .join(" ")
}

export type Bar = { x: number; y: number; w: number; h: number; color: string }

export function bars(c: ChartView): Bar[] {
  if (c.count === 0 || c.series.length === 0) return []
  const h = chartHeight(c.kind)
  const slot = CHART_W / c.count
  const bw = (slot * 0.7) / c.series.length
  const base = y(c, Math.max(c.min, Math.min(0, c.max)), h)
  const out: Bar[] = []
  c.series.forEach((s, si) => {
    s.points.forEach((v, i) => {
      const x = i * slot + slot * 0.15 + si * bw
      const yy = y(c, v, h)
      const top = Math.min(yy, base)
      const bottom = Math.max(yy, base)
      out.push({ x, y: top, w: bw, h: Math.max(bottom - top, 1), color: s.color })
    })
  })
  return out
}

export function hasLegend(c: ChartView): boolean {
  return c.kind !== "spark" && c.series.some((s) => s.name !== "")
}

export function fieldLabel(k: string): string {
  const s = k
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replaceAll("_", " ")
    .toLowerCase()
  return s.charAt(0).toUpperCase() + s.slice(1)
}

export type WalletView = {
  program: string
  balance: string
  tier: string
  number: string
  fields: { label: string; value: string }[]
  actions: WalletAction[]
}

export function walletView(spec: WalletSpec, data: Data): WalletView {
  const v: WalletView = {
    program: spec.program,
    balance: "",
    tier: "",
    number: "",
    fields: [],
    actions: spec.actions ?? [],
  }
  const fields = spec.fields ?? {}
  for (const k of Object.keys(fields).toSorted()) {
    const val = str(data, fields[k])
    if (k === "balance") v.balance = val
    else if (k === "tier") v.tier = val
    else if (k === "number") v.number = val
    else if (val !== "") v.fields.push({ label: fieldLabel(k), value: val })
  }
  return v
}

export type Button = { label: string; run: string; confirm?: string; path: string }

export function widgetButtons(spec: WidgetSpec): Button[] {
  const out: Button[] = []
  const walk = (blocks: Block[], prefix: string) => {
    blocks.forEach((b, i) => {
      if ("button" in b) out.push({ ...b.button, path: prefix + i })
      if ("row" in b) walk(b.row.blocks, prefix + i + ".")
    })
  }
  walk(spec.blocks, "blocks.")
  return out
}

export function isWallet(v: WidgetView): v is WidgetView & { kind: "wallet" } {
  return v.kind === "wallet"
}

export const widgetSpec = (v: WidgetView) => v.spec as WidgetSpec
export const walletSpec = (v: WidgetView) => v.spec as WalletSpec

export function inputProblem(kind: ActionInput["kind"] | "choose" | "confirm", value: string): string | undefined {
  const v = value.trim()
  if (kind === "photo") return "Photo input is not available yet"
  if (v === "") return "Enter a value"
  if (kind === "number" && !Number.isFinite(Number(v))) return "Enter a number"
  return undefined
}

export function toBase64(bytes: Uint8Array): string {
  let s = ""
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(s)
}
