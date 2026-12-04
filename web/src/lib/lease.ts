import type { AgentControl, AgentControlAction, LeaseHolder } from "@/api/types"

export type QueueTone = "neutral" | "warn" | "danger" | "agent" | "accent"

export type QueueItem = { key: string; who: string; kind: string }

export type QueueView = {
  status: string
  tone: QueueTone
  holder?: QueueItem
  waiting: QueueItem[]
  actions: AgentControlAction[]
}

export const kindLabel = (kind: LeaseHolder["kind"]) => ({ owner: "You", mcp: "Agent", run: "Script" })[kind]

const item = (h: LeaseHolder): QueueItem => ({
  key: `${h.kind}:${h.id}`,
  who: h.kind === "owner" ? "You" : h.name || kindLabel(h.kind),
  kind: kindLabel(h.kind),
})

export function queueView(c: AgentControl): QueueView {
  const { lease } = c
  const holder = lease.holder ? item(lease.holder) : undefined
  const owner = lease.holder?.kind === "owner"
  const actions: AgentControlAction[] = [c.state === "running" ? "pause" : "resume", owner ? "release" : "takeover"]
  if (c.state !== "stopped") actions.push("stop")
  let status = "Free"
  let tone: QueueTone = "neutral"
  if (c.state === "stopped") {
    status = "Stopped"
    tone = "danger"
  } else if (c.state === "paused") {
    status = "Queue paused"
    tone = "warn"
  } else if (owner) {
    status = "You have control"
    tone = "accent"
  } else if (lease.holder && lease.active) {
    status = `${kindLabel(lease.holder.kind)} working`
    tone = "agent"
  } else if (lease.holder) {
    status = "Held between calls"
    tone = "agent"
  }
  return { status, tone, holder, waiting: lease.queue.map(item), actions }
}

export const actionLabel: Record<AgentControlAction, string> = {
  pause: "Pause queue",
  resume: "Resume",
  takeover: "Take over",
  release: "Release",
  stop: "Stop",
}

export const leasePollMs = 5000

export function leasePoll(c: AgentControl | undefined): number | false {
  if (!c) return false
  const { holder, queue } = c.lease
  return (holder && holder.kind !== "owner") || queue.length > 0 ? leasePollMs : false
}
