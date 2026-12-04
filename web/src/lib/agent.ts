import type {
  AgentBackend,
  AgentEvent,
  AgentHost,
  AgentLimits,
  AgentSettings,
  AgentStatus,
  AgentTask,
  AgentTaskDetail,
  AgentTaskStatus,
  AgentUpdate,
  AgentUsage,
} from "@/api/types"
import type { Tone } from "@/components/kit"
import { formatUSD } from "@/lib/ai"
import { formatDuration } from "@/lib/format"

export type BackendAction = "install" | "login" | "logout" | "code"

export const taskStatusView: Record<AgentTaskStatus, { label: string; tone: Tone }> = {
  queued: { label: "Queued", tone: "neutral" },
  running: { label: "Running", tone: "agent" },
  ok: { label: "Done", tone: "ok" },
  failed: { label: "Failed", tone: "danger" },
  canceled: { label: "Canceled", tone: "neutral" },
  timeout: { label: "Timed out", tone: "warn" },
}

export const taskStatuses = Object.keys(taskStatusView) as AgentTaskStatus[]

export const isActive = (status: AgentTaskStatus) => status === "queued" || status === "running"

export const backendInfo: Record<string, { label: string; runs: string }> = {
  claude: { label: "Claude Code", runs: "runs Claude Code" },
  codex: { label: "Codex CLI", runs: "runs Codex CLI" },
  agy: { label: "Antigravity", runs: "runs the Antigravity CLI (agy)" },
  fake: { label: "Fake", runs: "a scripted stand-in for tests" },
}

export const backendLabel = (name: string) => backendInfo[name]?.label ?? name

export function requesterLabel(task: Pick<AgentTask, "requestedBy" | "requester" | "script">): string {
  if (task.requestedBy === "owner") return "You"
  const who = task.requester || task.script || "unknown"
  return task.requestedBy === "schedule" ? `Schedule ${who}` : `Script ${who}`
}

export function formatMs(ms: number): string {
  if (ms > 0 && ms < 1000) return `${(ms / 1000).toFixed(1)} s`
  return formatDuration(ms / 1000)
}

export function formatCost(usd: number | undefined): string | undefined {
  return usd === undefined ? undefined : formatUSD(usd)
}

export function taskMeta(task: AgentTask): string {
  const parts = [backendLabel(task.backend)]
  if (task.turns > 0) parts.push(task.turns === 1 ? "1 turn" : `${task.turns} turns`)
  if (task.durationMs > 0) parts.push(formatMs(task.durationMs))
  const cost = formatCost(task.costUsd)
  if (cost) parts.push(cost)
  return parts.join(" · ")
}

export function usageLine(usage: AgentUsage): string {
  const parts = [usage.tasks === 1 ? "1 task" : `${usage.tasks} tasks`, `${Math.round(usage.minutes * 10) / 10} min`]
  const cost = formatCost(usage.costUsd)
  if (cost) parts.push(cost)
  return parts.join(" · ")
}

export function untilText(iso: string | undefined, now = Date.now()): string | undefined {
  if (!iso) return undefined
  const left = new Date(iso).getTime() - now
  if (Number.isNaN(left)) return undefined
  if (left <= 0) return "expired"
  const hours = left / 3_600_000
  if (hours < 1) return `expires in ${Math.max(1, Math.round(left / 60_000))} min`
  if (hours < 48) return `expires in ${Math.round(hours)} h`
  return `expires in ${Math.round(hours / 24)} days`
}

export type SignInState = { label: string; tone: Tone }

export function signInState(b: AgentBackend | undefined, now = Date.now()): SignInState {
  if (!b) return { label: "Unknown", tone: "neutral" }
  if (!b.installed) return { label: "Not installed", tone: "neutral" }
  if (b.login && !b.login.done && !b.login.error) return { label: "Signing in", tone: "accent" }
  if (b.loggedIn === undefined) return { label: "Sign-in unknown", tone: "neutral" }
  if (!b.loggedIn) return { label: "Not signed in", tone: "warn" }
  if (b.expiresAt && new Date(b.expiresAt).getTime() <= now) return { label: "Sign-in expired", tone: "danger" }
  return { label: "Signed in", tone: "ok" }
}

export const pendingSignIn = (b: AgentBackend | undefined) => Boolean(b?.login && !b.login.done && !b.login.error)

export function backendOf(status: AgentStatus, name: string): AgentBackend | undefined {
  return status.daemon?.backends.find((b) => b.name === name)
}

export function withBackend(status: AgentStatus, backend: AgentBackend): AgentStatus {
  if (!status.daemon) return status
  const list = status.daemon.backends
  const backends = list.some((b) => b.name === backend.name)
    ? list.map((b) => (b.name === backend.name ? backend : b))
    : [...list, backend]
  return { ...status, daemon: { ...status.daemon, backends } }
}

export function statusPoll(status: AgentStatus | undefined): number | false {
  if (!status) return false
  const busy =
    status.installing.length > 0 || (status.daemon?.backends ?? []).some((b) => pendingSignIn(b) || b.installing)
  if (busy) return 2_000
  if (status.running || status.queue > 0) return 5_000
  return status.settings.enabled ? 15_000 : false
}

export type ContainerView = { label: string; tone: Tone; detail?: string }

export function containerView(status: AgentStatus): ContainerView {
  if (status.mode === "none") return { label: "Not available", tone: "neutral" }
  const c = status.container
  if (c?.error) return { label: "Container error", tone: "danger", detail: c.error }
  if (c?.oomKilled) return { label: "Out of memory", tone: "danger", detail: "The container was killed for memory." }
  if (status.daemonError && status.settings.enabled)
    return { label: "Agent unreachable", tone: "warn", detail: status.daemonError }
  if (c?.running) return { label: "Running", tone: "ok", detail: c.image }
  if (status.settings.enabled) return { label: "Starting", tone: "accent" }
  return { label: "Off", tone: "neutral" }
}

export const agentCapabilities = [
  "screen",
  "input",
  "studio.read",
  "notify",
  "web",
  "traffic",
  "wallet",
  "studio.write",
  "skills.run",
  "web.eval",
] as const

export type AgentCapability = (typeof agentCapabilities)[number]

export const riskyCapabilities: readonly string[] = ["studio.write", "skills.run", "web.eval"]

const hostPattern = /^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/

export function normalizeHost(host: string): string {
  return host.trim().toLowerCase()
}

export function hostProblem(host: string, egress: string[]): string | null {
  const h = normalizeHost(host)
  if (h === "") return null
  if (!hostPattern.test(h)) return "A domain name like api.example.dev or *.example.dev."
  if (egress.includes(h)) return "Already in the list."
  return null
}

export function withHost(settings: AgentSettings, host: string): AgentSettings {
  const h = normalizeHost(host)
  if (settings.egress.includes(h)) return settings
  return { ...settings, egress: [...settings.egress, h] }
}

export function sortHosts(hosts: AgentHost[]): AgentHost[] {
  return hosts.toSorted(
    (a, b) => Number(a.allowed) - Number(b.allowed) || b.count - a.count || a.host.localeCompare(b.host),
  )
}

export function parseCount(value: string, min = 0, max = Number.MAX_SAFE_INTEGER): number | null {
  const v = value.trim()
  if (v === "") return min === 0 ? 0 : null
  if (!/^\d+$/.test(v)) return null
  const n = Number(v)
  return n >= min && n <= max ? n : null
}

export function parseUsd(value: string): number | null {
  const v = value.trim()
  if (v === "") return 0
  const n = Number(v)
  return Number.isFinite(n) && n >= 0 ? n : null
}

export function limitsText(l: AgentLimits): string {
  const parts = [
    l.tasks ? `${l.tasks} tasks` : null,
    l.minutes ? `${l.minutes} min` : null,
    l.usd ? formatUSD(l.usd) : null,
  ].filter(Boolean)
  return parts.length ? `${parts.join(" · ")} a month` : "No limit"
}

export function prettyJson(value: unknown): string {
  if (value === undefined || value === null) return ""
  if (typeof value === "string") {
    try {
      return JSON.stringify(JSON.parse(value), null, 2)
    } catch {
      return value
    }
  }
  return JSON.stringify(value, null, 2)
}

export function argsSummary(value: unknown, max = 80): string {
  const text = typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value)
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

export function untrustedBody(text: string): string {
  return text
    .replace(/^<untrusted[^>]*>\n?/, "")
    .replace(/\n?<\/untrusted>$/, "")
    .trim()
}

export type TimelineItem =
  | { kind: "init"; key: string; at: string; text: string }
  | { kind: "text"; key: string; at: string; text: string }
  | { kind: "log"; key: string; at: string; text: string }
  | { kind: "error"; key: string; at: string; text: string }
  | { kind: "result"; key: string; at: string; text: string; isError: boolean }
  | { kind: "tool"; key: string; at: string; tool: string; args: unknown; call?: AgentEvent; result?: AgentEvent }

export function timeline(events: AgentEvent[]): TimelineItem[] {
  const out: TimelineItem[] = []
  const open = new Map<string, number>()
  for (const e of events) {
    const key = `${e.task}-${e.seq}`
    switch (e.type) {
      case "tool_call": {
        out.push({ kind: "tool", key, at: e.at, tool: e.tool ?? "tool", args: e.args, call: e })
        if (e.toolId) open.set(e.toolId, out.length - 1)
        break
      }
      case "tool_result": {
        const i = e.toolId ? open.get(e.toolId) : undefined
        const item = i === undefined ? undefined : out[i]
        if (item?.kind === "tool" && !item.result) {
          out[i as number] = { ...item, result: e }
          if (e.toolId) open.delete(e.toolId)
        } else {
          out.push({ kind: "tool", key, at: e.at, tool: e.tool ?? "tool", args: undefined, result: e })
        }
        break
      }
      case "result":
        out.push({ kind: "result", key, at: e.at, text: e.text ?? "", isError: e.isError === true })
        break
      default:
        out.push({ kind: e.type, key, at: e.at, text: e.text ?? "" })
    }
  }
  return out
}

export const maxTaskEvents = 2_000

export function mergeEvents(list: AgentEvent[], add: AgentEvent[]): AgentEvent[] {
  if (add.length === 0) return list
  const seen = new Set(list.map((e) => e.seq))
  const fresh = add.filter((e) => !seen.has(e.seq))
  if (fresh.length === 0) return list
  const next = [...list, ...fresh].toSorted((a, b) => a.seq - b.seq)
  return next.length > maxTaskEvents ? next.slice(next.length - maxTaskEvents) : next
}

export const lastSeq = (events: AgentEvent[]) => events.reduce((m, e) => Math.max(m, e.seq), 0)

export type Live = { tasks: Record<string, AgentTask>; events: Record<string, AgentEvent[]> }

export const emptyLive: Live = { tasks: {}, events: {} }

export function applyUpdate(live: Live, u: AgentUpdate): Live {
  let next = live
  if (u.task) next = { ...next, tasks: { ...next.tasks, [u.task.id]: u.task } }
  if (u.event) {
    const id = u.event.task
    const list = next.events[id] ?? []
    const merged = mergeEvents(list, [u.event])
    if (merged !== list) next = { ...next, events: { ...next.events, [id]: merged } }
  }
  return next
}

export function withLive(detail: AgentTaskDetail | undefined, live: Live, id: string): AgentTaskDetail | undefined {
  const task = live.tasks[id] ?? detail?.task
  if (!task) return undefined
  return { task, events: mergeEvents(detail?.events ?? [], live.events[id] ?? []) }
}

export type Chat = Live & { order: string[] }

export type ChatAction =
  | { type: "sent"; task: AgentTask }
  | { type: "update"; update: AgentUpdate }
  | { type: "seed"; detail: AgentTaskDetail }
  | { type: "clear" }

export const emptyChat: Chat = { order: [], tasks: {}, events: {} }

const rank = (t: AgentTask) => (t.status === "queued" ? 0 : t.status === "running" ? 1 : 2)

function later(known: AgentTask | undefined, loaded: AgentTask): AgentTask {
  return known && rank(known) >= rank(loaded) ? known : loaded
}

export function chatReducer(chat: Chat, action: ChatAction): Chat {
  switch (action.type) {
    case "sent": {
      const order = chat.order.includes(action.task.id) ? chat.order : [...chat.order, action.task.id]
      const known = chat.tasks[action.task.id]
      return { ...chat, order, tasks: { ...chat.tasks, [action.task.id]: known ?? action.task } }
    }
    case "update": {
      const id = action.update.task?.id ?? action.update.event?.task
      if (!id || !chat.order.includes(id)) return chat
      return { ...chat, ...applyUpdate(chat, action.update) }
    }
    case "seed": {
      const id = action.detail.task.id
      if (!chat.order.includes(id)) return chat
      const list = chat.events[id] ?? []
      return {
        ...chat,
        tasks: { ...chat.tasks, [id]: later(chat.tasks[id], action.detail.task) },
        events: { ...chat.events, [id]: mergeEvents(list, action.detail.events) },
      }
    }
    case "clear":
      return emptyChat
  }
}

export function followUpId(chat: Chat): string | undefined {
  return chat.order[chat.order.length - 1]
}

export const chatBusy = (chat: Chat) =>
  chat.order.some((id) => {
    const t = chat.tasks[id]
    return t !== undefined && isActive(t.status)
  })

export function replyText(task: AgentTask, events: AgentEvent[]): string {
  if (task.answer) return task.answer
  return events
    .filter((e) => e.type === "text")
    .map((e) => e.text ?? "")
    .filter(Boolean)
    .join("\n\n")
}
