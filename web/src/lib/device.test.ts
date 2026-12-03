import { describe, expect, test } from "bun:test"
import type { Device } from "@/api/types"
import { deviceSubtitle, isAwake } from "./device"

describe("isAwake", () => {
  test.each([
    ["running", true],
    ["starting", true],
    ["stopping", false],
    ["stopped", false],
    ["failed", false],
  ] as const)("%s", (state, want) => expect(isAwake(state)).toBe(want))
})

describe("deviceSubtitle", () => {
  const base: Device = {
    id: "d",
    name: "D",
    agentPath: "/d/d/agent",
    mode: "always-on",
    state: "running",
    createdAt: "2026-12-01T00:00:00Z",
  }
  test.each([
    ["server data only", base, "Always on"],
    [
      "with extras",
      { ...base, image: "Device image 16", server: "lab.example.dev" },
      "Device image 16 · Always on · lab.example.dev",
    ],
    ["on demand", { ...base, mode: "on-demand" as const }, "On demand"],
  ])("%s", (_, d, want) => expect(deviceSubtitle(d)).toBe(want))
})
