import { describe, expect, test } from "bun:test"
import type { Device } from "@/api/types"
import { deviceSubtitle, isAwake, retryNote } from "./device"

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

describe("retryNote", () => {
  const base: Device = {
    id: "d",
    name: "D",
    agentPath: "/d/d/agent",
    mode: "always-on",
    state: "failed",
    createdAt: "2026-12-01T00:00:00Z",
  }
  test.each([
    ["no retry", base, undefined],
    [
      "one try",
      { ...base, retry: { attempts: 1, reason: "start failed: no free slot", nextAttemptAt: "2026-12-03T10:00:30Z" } },
      "Didn't come back after 1 try: start failed: no free slot. Next try at 10:00 UTC",
    ],
    [
      "several",
      { ...base, retry: { attempts: 4, reason: "the last run failed: oom", nextAttemptAt: "2026-12-03T22:15:00Z" } },
      "Didn't come back after 4 tries: the last run failed: oom. Next try at 22:15 UTC",
    ],
  ] as const)("%s", (_, d, want) => expect(retryNote(d)).toBe(want))
})
