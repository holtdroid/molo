import { describe, expect, test } from "bun:test"
import type { ActivityEvent } from "@/api/types"
import { appendEvent, controlState, currentTask, feedNotes, maxEvents } from "./activity"

const agent = { kind: "agent" as const, name: "Claude · laptop", token: "t1" }
const owner = { kind: "owner" as const, name: "owner" }
const at = "2026-12-03T10:15:02.120Z"

const ev = (id: number, e: Partial<ActivityEvent>): ActivityEvent => ({
  id,
  at,
  device: "d1",
  actor: agent,
  type: "step",
  status: "ok",
  ...e,
})

const run: ActivityEvent[] = [
  ev(1, { type: "call", tool: "molo_do", status: "running", task: "Sign in", note: "Signing in" }),
  ev(2, { status: "running", step: { index: 1, kind: "type", selector: "desc=Email", chars: 14 } }),
  ev(3, { step: { index: 1, kind: "type", selector: "desc=Email", chars: 14 }, note: "Email" }),
  ev(4, { status: "running", step: { index: 2, kind: "tap", selector: "text=Sign in" } }),
  ev(5, { status: "failed", step: { index: 2, kind: "tap", selector: "text=Sign in" }, error: "no element" }),
  ev(6, { type: "call", tool: "molo_do", status: "failed", task: "Sign in" }),
]

describe("feedNotes", () => {
  test("keeps the call note and finished steps", () => {
    expect(feedNotes(run)).toEqual([
      { at: "10:15:02", agent: agent.name, device: "d1", note: "Signing in", action: "molo_do" },
      { at: "10:15:02", agent: agent.name, device: "d1", note: "Email", action: "type desc=Email 14 chars" },
      { at: "10:15:02", agent: agent.name, device: "d1", note: "tap step", action: "tap text=Sign in · failed" },
    ])
  })

  test("skips the owner's controls", () => {
    expect(feedNotes([ev(1, { type: "control", actor: owner, status: "paused" })])).toEqual([])
  })
})

describe("controlState", () => {
  const cases: [string, ActivityEvent[], string | undefined][] = [
    ["no control yet", run, undefined],
    ["paused", [...run, ev(7, { type: "control", actor: owner, status: "paused" })], "paused"],
    ["stopped", [ev(7, { type: "control", actor: owner, status: "stopped" })], "stopped"],
    [
      "resumed",
      [
        ev(7, { type: "control", actor: owner, status: "paused" }),
        ev(8, { type: "control", actor: owner, status: "running" }),
      ],
      "running",
    ],
  ]
  test.each(cases)("%s", (_, events, want) => {
    expect(controlState(events)).toBe(want as never)
  })
})

test("currentTask is the latest task", () => {
  expect(currentTask(run)).toBe("Sign in")
  expect(currentTask([])).toBeUndefined()
})

test("appendEvent drops duplicates and keeps the newest", () => {
  let list: ActivityEvent[] = []
  for (let i = 1; i <= maxEvents + 5; i++) list = appendEvent(list, ev(i, {}))
  expect(appendEvent(list, ev(maxEvents + 5, {}))).toBe(list)
  expect(list).toHaveLength(maxEvents)
  expect(list[0]?.id).toBe(6)
})
