import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { AgentNotification, Schedule } from "./types"

type AgentsApi = Pick<
  MoloApi,
  | "schedules"
  | "approveSchedule"
  | "setScheduleEnabled"
  | "deleteSchedule"
  | "runScript"
  | "agentInbox"
  | "readAgentNotifications"
  | "clearAgentNotifications"
  | "muteAgentSender"
>

const AGENT = "Claude via MCP"
const REV = "9f3c2a71d04b5e8812aa60c7e3f1d2b9a4c55e01"

function seedSchedules(): Schedule[] {
  return [
    {
      id: "s_4a1f9c02be77",
      slug: "greenleaf-promos",
      script: "Greenleaf: activate promos",
      needs: ["screen", "input"],
      secrets: ["GREENLEAF_LOGIN"],
      stages: ["greenleaf-login"],
      kind: "cron",
      expr: "0 9 * * 1",
      tz: "Europe/Berlin",
      params: {},
      device: "pixel-ish",
      note: "New promotions appear on Monday mornings",
      rev: REV,
      createdBy: AGENT,
      createdAt: "2026-12-01T09:30:00Z",
      state: "active",
      approvedRev: REV,
      approvedAt: "2026-12-01T10:02:00Z",
      nextAt: "2026-12-07T08:00:00Z",
      lastAt: "2026-11-30T08:00:00Z",
      lastRun: "r_7c0d11a2e9f4",
      lastStatus: "ok",
    },
    {
      id: "s_b7e2d4410c93",
      slug: "parcelo-track",
      script: "Parcelo: check deliveries",
      needs: ["screen"],
      secrets: [],
      stages: [],
      kind: "every",
      expr: "6h",
      params: { notifyOn: "out-for-delivery" },
      note: "Tell the owner when a parcel is out for delivery",
      rev: REV,
      createdBy: AGENT,
      createdAt: "2026-12-04T07:45:00Z",
      state: "pending",
    },
    {
      id: "s_e91a7f3d2c58",
      slug: "greenleaf-card",
      script: "Greenleaf: loyalty card barcode",
      needs: ["screen"],
      secrets: [],
      stages: ["greenleaf-login"],
      kind: "cron",
      expr: "30 7 * * *",
      params: {},
      rev: REV,
      createdBy: AGENT,
      createdAt: "2026-11-28T12:00:00Z",
      state: "needs_approval",
      approvedRev: "1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e",
      approvedAt: "2026-11-28T12:10:00Z",
      lastAt: "2026-12-04T07:30:00Z",
      lastSkip: "the script changed since the approval; approve it again",
    },
  ]
}

function seedNotifications(): AgentNotification[] {
  return [
    {
      id: "n_3e0b5a91c2d7",
      sender: "greenleaf-promos",
      senderKind: "script",
      title: "6 of 7 promotions activated",
      body: "**Weekend bakery deal** needs a coupon code. Add it to the task and run the script again.",
      level: "action",
      task: "t_5b1e0c9a7d21",
      actions: [
        { kind: "open-task", ref: "t_5b1e0c9a7d21" },
        { kind: "run-script", ref: "greenleaf-promos", label: "Run again" },
      ],
      createdAt: "2026-12-04T08:04:00Z",
    },
    {
      id: "n_91f04c7ab3e2",
      sender: AGENT,
      senderKind: "token",
      title: "Parcelo schedule waits for you",
      body: "I added a schedule that checks deliveries every 6 hours. Approve it in Schedules.",
      level: "info",
      actions: [],
      createdAt: "2026-12-04T07:46:00Z",
    },
    {
      id: "n_0a7d2e5b8c14",
      sender: "greenleaf-card",
      senderKind: "script",
      title: "Loyalty card barcode read",
      level: "success",
      actions: [{ kind: "open-device", ref: "pixel-ish" }],
      createdAt: "2026-12-03T07:31:00Z",
      readAt: "2026-12-03T09:00:00Z",
    },
  ]
}

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

export function createFixtureAgents(): AgentsApi {
  let schedules = seedSchedules()
  let notifications = seedNotifications()
  const muted = new Set<string>()
  const find = (id: string) => {
    const s = schedules.find((x) => x.id === id)
    if (!s) throw new ApiError(404, "scheduler: no such schedule")
    return s
  }
  const update = (id: string, patch: Partial<Schedule>) => {
    const next = { ...find(id), ...patch }
    schedules = schedules.map((s) => (s.id === id ? next : s))
    return next
  }
  return {
    async schedules() {
      await delay()
      return schedules
    },
    async approveSchedule(id, rev) {
      await delay()
      if (rev !== REV) throw new ApiError(409, "scheduler: the script changed since you looked at it; review it again")
      const now = new Date().toISOString()
      return update(id, {
        state: "active",
        approvedRev: rev,
        approvedAt: now,
        nextAt: new Date(Date.now() + 3600_000).toISOString(),
        lastSkip: undefined,
      })
    },
    async setScheduleEnabled(id, enabled) {
      await delay()
      const s = find(id)
      if (s.state === "pending" || s.state === "needs_approval") return s
      return update(id, {
        state: enabled ? "active" : "disabled",
        nextAt: enabled ? new Date(Date.now() + 3600_000).toISOString() : undefined,
      })
    },
    async deleteSchedule(id) {
      await delay()
      find(id)
      schedules = schedules.filter((s) => s.id !== id)
    },
    async runScript(slug, device) {
      await delay()
      return {
        id: "r_" + Math.random().toString(16).slice(2, 14),
        slug,
        rev: REV,
        device: device ?? "pixel-ish",
        startedBy: "owner",
        status: "queued",
        startedAt: new Date().toISOString(),
      }
    },
    async agentInbox() {
      await delay()
      return {
        unread: notifications.filter((n) => !n.readAt).length,
        notifications,
        muted: [...muted],
      }
    },
    async readAgentNotifications(ids) {
      await delay(40)
      const now = new Date().toISOString()
      let changed = 0
      notifications = notifications.map((n) => {
        if (n.readAt || (ids?.length && !ids.includes(n.id))) return n
        changed++
        return { ...n, readAt: now }
      })
      return changed
    },
    async clearAgentNotifications(ids) {
      await delay(40)
      const before = notifications.length
      notifications = ids?.length ? notifications.filter((n) => !ids.includes(n.id)) : []
      return before - notifications.length
    },
    async muteAgentSender(sender, on) {
      await delay(40)
      if (on) muted.add(sender)
      else if (!muted.delete(sender)) throw new ApiError(404, "notify: not found")
    },
  }
}
