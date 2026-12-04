import { describe, expect, test } from "bun:test"
import type { Schedule } from "@/api/types"
import {
  actionLabel,
  actionTarget,
  describeEvery,
  describeSchedule,
  groupBySlug,
  paramsText,
  unreadIds,
  waitingForApproval,
} from "./agents"

const schedule = (over: Partial<Schedule>): Schedule => ({
  id: "s_1",
  slug: "promo",
  script: "Promo",
  rev: "abc",
  kind: "every",
  expr: "6h0m0s",
  needs: [],
  secrets: [],
  stages: [],
  params: {},
  createdAt: "2026-12-04T10:00:00Z",
  createdBy: "Claude via MCP",
  state: "active",
  ...over,
})

describe("schedules", () => {
  test.each([
    ["6h0m0s", "every 6 h"],
    ["30m", "every 30 min"],
    ["48h0m0s", "every 2 d"],
    ["1h30m0s", "every 90 min"],
    ["2d", "every 2 d"],
    ["soon", "every soon"],
  ])("describeEvery(%s)", (expr, want) => {
    expect(describeEvery(expr)).toBe(want)
  })

  test("describeSchedule", () => {
    expect(describeSchedule({ kind: "cron", expr: "0 9 * * 1-5", tz: "Europe/Berlin" })).toBe(
      "cron 0 9 * * 1-5 (Europe/Berlin)",
    )
    expect(describeSchedule({ kind: "cron", expr: "*/15 * * * *" })).toBe("cron */15 * * * * (UTC)")
  })

  test("waiting and grouping", () => {
    const list = [
      schedule({ id: "a", state: "pending", slug: "zeta", script: "Zeta" }),
      schedule({ id: "b", state: "needs_approval" }),
      schedule({ id: "c", state: "disabled" }),
      schedule({ id: "d" }),
    ]
    expect(waitingForApproval(list).map((s) => s.id)).toEqual(["a", "b"])
    expect(groupBySlug(list).map((g) => [g.name, g.schedules.length])).toEqual([
      ["Promo", 3],
      ["Zeta", 1],
    ])
  })

  test("paramsText", () => {
    expect(paramsText({})).toBe("")
    expect(paramsText(null)).toBe("")
    expect(paramsText({ code: "A" })).toBe('{"code":"A"}')
  })
})

describe("notifications", () => {
  test("action targets and labels", () => {
    expect(actionTarget({ kind: "open-task", ref: "t_1" })).toEqual({
      kind: "link",
      to: "/tasks/$taskId",
      params: { taskId: "t_1" },
    })
    expect(actionTarget({ kind: "run-script", ref: "promo" })).toEqual({ kind: "run", slug: "promo" })
    expect(actionTarget({ kind: "open-card", ref: "w" })).toEqual({ kind: "none" })
    expect(actionLabel({ kind: "run-script", ref: "promo" })).toBe("Run promo")
    expect(actionLabel({ kind: "run-script", ref: "wipe", label: "Mark read" })).toBe("Mark read · runs wipe")
    expect(actionLabel({ kind: "open-device", ref: "d1", label: "Look" })).toBe("Look")
  })

  test("unreadIds", () => {
    const base = { sender: "x", senderKind: "token" as const, title: "t", level: "info" as const, actions: [] }
    expect(
      unreadIds([
        { ...base, id: "1", createdAt: "2026-12-04T10:00:00Z" },
        { ...base, id: "2", createdAt: "2026-12-04T10:00:00Z", readAt: "2026-12-04T11:00:00Z" },
      ]),
    ).toEqual(["1"])
  })
})
