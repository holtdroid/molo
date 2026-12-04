import type { AgentAction, AgentNotification, NotifyLevel, Schedule, ScheduleState } from "@/api/types"
import type { Tone } from "@/components/kit"

export const scheduleStateView: Record<ScheduleState, { label: string; tone: Tone }> = {
  pending: { label: "Waiting for approval", tone: "warn" },
  needs_approval: { label: "Changed, approve again", tone: "warn" },
  active: { label: "Active", tone: "ok" },
  disabled: { label: "Paused", tone: "neutral" },
}

export const levelTone: Record<NotifyLevel, Tone> = {
  info: "neutral",
  success: "ok",
  warning: "warn",
  action: "agent",
}

const units: [number, string][] = [
  [86400, "d"],
  [3600, "h"],
  [60, "min"],
]

function goDuration(expr: string): number | null {
  const re = /(\d+(?:\.\d+)?)(d|h|m|s)/g
  let total = 0
  let used = 0
  for (const m of expr.matchAll(re)) {
    total += Number(m[1]) * (m[2] === "d" ? 86400 : m[2] === "h" ? 3600 : m[2] === "m" ? 60 : 1)
    used += m[0].length
  }
  return used === expr.length && used > 0 ? total : null
}

export function describeEvery(expr: string): string {
  const seconds = goDuration(expr)
  if (seconds === null) return `every ${expr}`
  for (const [size, unit] of units) {
    if (seconds % size === 0) return `every ${seconds / size} ${unit}`
  }
  return `every ${expr}`
}

export function describeSchedule(s: Pick<Schedule, "kind" | "expr" | "tz">): string {
  if (s.kind === "every") return describeEvery(s.expr)
  return `cron ${s.expr}${s.tz ? ` (${s.tz})` : " (UTC)"}`
}

export function waitingForApproval(list: Schedule[]): Schedule[] {
  return list.filter((s) => s.state === "pending" || s.state === "needs_approval")
}

export function groupBySlug(list: Schedule[]): { slug: string; name: string; schedules: Schedule[] }[] {
  const groups = new Map<string, { slug: string; name: string; schedules: Schedule[] }>()
  for (const s of list) {
    const g = groups.get(s.slug) ?? { slug: s.slug, name: s.script || s.slug, schedules: [] }
    g.schedules.push(s)
    groups.set(s.slug, g)
  }
  return [...groups.values()].toSorted((a, b) => a.name.localeCompare(b.name))
}

export function paramsText(params: unknown): string {
  if (params === null || typeof params !== "object" || Object.keys(params).length === 0) return ""
  return JSON.stringify(params)
}

export type ActionTarget =
  | { kind: "link"; to: "/tasks/$taskId"; params: { taskId: string } }
  | { kind: "link"; to: "/devices/$deviceId"; params: { deviceId: string } }
  | { kind: "run"; slug: string }
  | { kind: "none" }

export function actionTarget(a: AgentAction): ActionTarget {
  switch (a.kind) {
    case "open-task":
      return { kind: "link", to: "/tasks/$taskId", params: { taskId: a.ref } }
    case "open-device":
      return { kind: "link", to: "/devices/$deviceId", params: { deviceId: a.ref } }
    case "run-script":
      return { kind: "run", slug: a.ref }
    default:
      return { kind: "none" }
  }
}

export function actionLabel(a: AgentAction): string {
  if (a.kind === "run-script") return a.label ? `${a.label} · runs ${a.ref}` : `Run ${a.ref}`
  if (a.label) return a.label
  switch (a.kind) {
    case "open-task":
      return "Open task"
    case "open-device":
      return "Open device"
    default:
      return "Open card"
  }
}

export function unreadIds(list: AgentNotification[]): string[] {
  return list.filter((n) => !n.readAt).map((n) => n.id)
}
