import type { ActivityEvent, AgentControlState, AgentNote } from "@/api/types"

export const maxEvents = 200

export function appendEvent(list: ActivityEvent[], e: ActivityEvent): ActivityEvent[] {
  if (list.some((x) => x.id === e.id)) return list
  const next = [...list, e]
  return next.length > maxEvents ? next.slice(next.length - maxEvents) : next
}

const time = (at: string) => new Date(at).toISOString().slice(11, 19)

function action(e: ActivityEvent): string {
  if (!e.step) return e.tool ?? e.type
  const parts = [e.step.kind]
  if (e.step.selector) parts.push(e.step.selector)
  if (e.step.chars) parts.push(`${e.step.chars} chars`)
  if (e.status === "failed") parts.push("· failed")
  return parts.join(" ")
}

export function feedNotes(events: ActivityEvent[]): AgentNote[] {
  const out: AgentNote[] = []
  for (const e of events) {
    if (e.actor.kind !== "agent") continue
    if (e.type === "step" && e.status === "running") continue
    if (e.type === "call" && e.status === "running" && !e.note) continue
    if (e.type === "call" && e.status !== "running") continue
    out.push({
      at: time(e.at),
      agent: e.actor.name,
      device: e.device,
      note: e.note || (e.type === "call" ? (e.task ?? "") : `${e.step?.kind ?? "step"} step`),
      action: action(e),
    })
  }
  return out
}

export function controlState(events: ActivityEvent[]): AgentControlState | undefined {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i]
    if (e?.type !== "control") continue
    if (e.status === "paused") return "paused"
    if (e.status === "stopped") return "stopped"
    return "running"
  }
  return undefined
}

export function currentTask(events: ActivityEvent[]): string | undefined {
  for (let i = events.length - 1; i >= 0; i--) {
    const task = events[i]?.task
    if (task) return task
  }
  return undefined
}
