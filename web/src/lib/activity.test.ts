import { describe, expect, test } from "bun:test"
import type { ActivityEvent } from "@/api/types"
import { appendEvent, currentTask, feedNotes, leaseChanged, maxEvents } from "./activity"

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

  test("keeps a script's finished steps", () => {
    const script = { kind: "script" as const, name: "sign-in · Claude" }
    const events = [
      ev(1, { type: "call", tool: "script", action: "sign-in", status: "running", actor: script }),
      ev(2, {
        status: "running",
        actor: script,
        step: { index: 1, kind: "step" },
        note: "Sign in with the test account",
      }),
      ev(3, { actor: script, step: { index: 1, kind: "step" }, note: "Sign in with the test account" }),
    ]
    expect(feedNotes(events)).toEqual([
      { at: "10:15:02", agent: script.name, device: "d1", note: "Sign in with the test account", action: "step" },
    ])
  })

  test("shows confirmations and the owner's answer", () => {
    expect(
      feedNotes([
        ev(1, { type: "approval", action: "pending", note: "Pay 4.99 €", approval: "ap_1", status: "running" }),
        ev(2, {
          type: "approval",
          action: "denied",
          note: "Pay 4.99 €",
          approval: "ap_1",
          actor: owner,
          status: "failed",
        }),
      ]),
    ).toEqual([
      {
        at: "10:15:02",
        agent: agent.name,
        device: "d1",
        note: "Asks you to confirm: Pay 4.99 €",
        action: "confirm ap_1",
      },
      { at: "10:15:02", agent: "owner", device: "d1", note: "You denied: Pay 4.99 €", action: "confirm ap_1" },
    ])
  })

  test("skips the owner's controls and lease changes", () => {
    expect(
      feedNotes([
        ev(1, { type: "lease", action: "paused", actor: owner, status: "paused" }),
        ev(2, { type: "lease", action: "acquired", actor: agent, status: "ok" }),
      ]),
    ).toEqual([])
  })
})

describe("leaseChanged", () => {
  const cases: [string, ActivityEvent, boolean][] = [
    ["a step", run[1]!, false],
    ["a call", run[0]!, false],
    ["the owner paused", ev(7, { type: "lease", action: "paused", actor: owner, status: "paused" }), true],
    ["an agent took the device", ev(8, { type: "lease", action: "acquired", actor: agent, status: "ok" }), true],
  ]
  test.each(cases)("%s", (_, e, want) => {
    expect(leaseChanged(e)).toBe(want)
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
