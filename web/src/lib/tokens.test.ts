import { describe, expect, test } from "bun:test"
import type { McpToken, McpTokenOptions } from "@/api/types"
import {
  builtinToken,
  capabilityInfo,
  deviceScope,
  expiryNote,
  grantOptions,
  ordered,
  presetFor,
  toggle,
} from "./tokens"

const options: McpTokenOptions = {
  capabilities: [
    "screen",
    "input",
    "studio.read",
    "studio.write",
    "skills.run",
    "wallet",
    "notify",
    "traffic",
    "web",
    "web.eval",
    "ai",
  ],
  presets: [
    {
      name: "assistant",
      capabilities: [
        "screen",
        "input",
        "studio.read",
        "studio.write",
        "skills.run",
        "wallet",
        "notify",
        "traffic",
        "web",
        "ai",
      ],
      expiresInDays: 0,
    },
    { name: "automation", capabilities: ["screen", "studio.read", "skills.run", "notify"], expiresInDays: 90 },
    { name: "viewer", capabilities: ["screen", "studio.read"], expiresInDays: 0 },
  ],
}

const token = (t: Partial<McpToken>): McpToken => ({
  id: "t1",
  name: "Claude",
  preset: "assistant",
  capabilities: [],
  devices: [],
  hint: "mo_…",
  createdAt: "2026-12-01T00:00:00Z",
  kind: "static",
  ...t,
})

describe("tokens", () => {
  test("presetFor names the matching preset in any order", () => {
    expect(presetFor(["studio.read", "screen"], options)).toBe("viewer")
    expect(presetFor(["notify", "skills.run", "studio.read", "screen"], options)).toBe("automation")
    expect(presetFor(["screen"], options)).toBe("custom")
  })

  test("toggle and ordered", () => {
    expect(toggle(["screen"], "input", true)).toEqual(["screen", "input"])
    expect(toggle(["screen", "input"], "screen", false)).toEqual(["input"])
    expect(ordered(["notify", "screen"], options)).toEqual(["screen", "notify"])
  })

  test("deviceScope", () => {
    expect(deviceScope(token({}), {})).toBe("Every device")
    expect(deviceScope(token({ devices: ["d1", "d2"] }), { d1: "Pixel" })).toBe("Pixel, d2")
  })

  test("grantOptions keeps a connector within its preset", () => {
    expect(grantOptions(token({}), options)).toBe(options)
    const viewer = grantOptions(token({ kind: "oauth", preset: "viewer" }), options)
    expect(viewer.capabilities).toEqual(["screen", "studio.read"])
    expect(viewer.presets.map((p) => p.name)).toEqual(["viewer"])
  })

  test("expiryNote", () => {
    const now = Date.parse("2026-12-04T00:00:00Z")
    expect(expiryNote(token({}), now)).toBeUndefined()
    expect(expiryNote(token({ expiresAt: "2026-12-04T12:00:00Z" }), now)).toBe("Expires in 1 day")
    expect(expiryNote(token({ expiresAt: "2027-03-04T00:00:00Z" }), now)).toBe("Expires in 90 days")
    expect(expiryNote(token({ expiresAt: "2026-12-03T00:00:00Z" }), now)).toBe("Expired")
  })

  test("built-in agent tokens are read-only and agent has a label", () => {
    expect(builtinToken(token({ kind: "builtin", task: "at_1" }))).toBe(true)
    expect(builtinToken(token({ kind: "oauth" }))).toBe(false)
    expect(capabilityInfo.agent.label).toBe("Built-in agent")
  })
})
