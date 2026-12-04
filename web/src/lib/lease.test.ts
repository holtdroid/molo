import { describe, expect, test } from "bun:test"
import type { AgentControl, LeaseHolder } from "@/api/types"
import { leasePoll, leasePollMs, queueView } from "./lease"

const agent: LeaseHolder = { kind: "mcp", id: "t1", name: "Claude via MCP", priority: 50 }
const run: LeaseHolder = { kind: "run", id: "r_1", name: "Greenleaf: activate promos · owner", priority: 40 }
const owner: LeaseHolder = { kind: "owner", id: "owner", name: "owner", priority: 100 }
const since = "2026-12-04T10:00:00Z"

const control = (state: AgentControl["state"], lease: Partial<AgentControl["lease"]>): AgentControl => ({
  state,
  lease: { active: false, paused: state === "paused", stopped: state === "stopped", queue: [], ...lease },
})

describe("queueView", () => {
  const cases: [string, AgentControl, string, string, string | undefined, string[]][] = [
    ["free", control("running", {}), "Free", "neutral", undefined, ["pause", "takeover", "stop"]],
    [
      "an agent works",
      control("running", { holder: agent, active: true }),
      "Agent working",
      "agent",
      "Claude via MCP",
      ["pause", "takeover", "stop"],
    ],
    [
      "an agent between calls",
      control("running", { holder: agent }),
      "Held between calls",
      "agent",
      "Claude via MCP",
      ["pause", "takeover", "stop"],
    ],
    [
      "the owner took over",
      control("running", { holder: owner, active: true }),
      "You have control",
      "accent",
      "You",
      ["pause", "release", "stop"],
    ],
    ["paused", control("paused", { holder: run }), "Queue paused", "warn", run.name, ["resume", "takeover", "stop"]],
    ["stopped", control("stopped", {}), "Stopped", "danger", undefined, ["resume", "takeover"]],
  ]
  test.each(cases)("%s", (_, c, status, tone, holder, actions) => {
    const v = queueView(c)
    expect(v.status).toBe(status)
    expect(v.tone).toBe(tone as never)
    expect(v.holder?.who).toBe(holder as never)
    expect(v.actions).toEqual(actions as never)
  })

  test("lists the waiting executors in order", () => {
    const v = queueView(control("running", { holder: agent, active: true, queue: [{ ...run, since }] }))
    expect(v.waiting).toEqual([{ key: "run:r_1", who: run.name, kind: "Script" }])
  })
})

describe("leasePoll", () => {
  const cases: [string, AgentControl | undefined, number | false][] = [
    ["not loaded", undefined, false],
    ["free", control("running", {}), false],
    ["an agent holds it", control("running", { holder: agent }), leasePollMs],
    ["the owner holds it", control("running", { holder: owner, active: true }), false],
    ["a run waits", control("paused", { queue: [{ ...run, since }] }), leasePollMs],
  ]
  test.each(cases)("%s", (_, c, want) => {
    expect(leasePoll(c)).toBe(want)
  })
})
