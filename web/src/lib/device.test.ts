import { describe, expect, test } from "bun:test"
import type { Device } from "@/api/types"
import {
  defaultDeviceName,
  deviceSubtitle,
  idleLabel,
  idleNote,
  idleOptions,
  isAwake,
  listPollMs,
  retryNote,
  slotsLine,
  versionLabel,
} from "./device"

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
    screenOff: true,
    economy: false,
    snapshots: [],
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
    ["with a version", { ...base, android: "15" }, "Version 15 · Always on"],
  ])("%s", (_, d, want) => expect(deviceSubtitle(d)).toBe(want))
})

describe("retryNote", () => {
  const base: Device = {
    id: "d",
    name: "D",
    agentPath: "/d/d/agent",
    mode: "always-on",
    state: "failed",
    screenOff: true,
    economy: false,
    snapshots: [],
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

describe("listPollMs", () => {
  test.each([
    [undefined, false],
    [[], false],
    [[{ state: "running" }, { state: "stopped" }], false],
    [[{ state: "running" }, { state: "starting" }], 1500],
    [[{ state: "stopping" }], 1500],
    [[{ state: "failed" }], false],
  ] as const)("%o", (list, want) => expect(listPollMs(list as never)).toBe(want))
})

describe("slotsLine", () => {
  test.each([
    [undefined, undefined],
    [{ slots: { used: 1, total: 4 }, versions: [], constrained: false }, "1 of 4 slots in use"],
    [{ slots: { used: 0, total: 1 }, versions: [], constrained: false }, "0 of 1 slot in use"],
  ])("%o", (info, want) => expect(slotsLine(info)).toBe(want))
})

describe("versionLabel", () => {
  test.each([
    ["16", "Version 16 (newest)"],
    ["14", "Version 14"],
  ])("%s", (v, want) => expect(versionLabel(v, { versions: ["16", "15", "14"] })).toBe(want))
})

describe("defaultDeviceName", () => {
  test.each([
    [[], "My device"],
    [[{ name: "Work" }], "My device"],
    [[{ name: "My device" }], "My device 2"],
    [[{ name: "My device" }, { name: "My device 2" }], "My device 3"],
  ])("%o", (list, want) => expect(defaultDeviceName(list)).toBe(want))
})

describe("idle", () => {
  test.each([
    [0, "Never"],
    [300, "5 min"],
    [900, "15 min"],
    [3600, "1 hour"],
    [7200, "2 hours"],
    [5400, "90 min"],
  ])("idleLabel(%d)", (seconds, want) => expect(idleLabel(seconds)).toBe(want))

  test.each([
    ["on-demand", 900, "Sleeps after 15 min idle"],
    ["on-demand", 3600, "Sleeps after 1 hour idle"],
    ["on-demand", 0, "Stays on until you put it to sleep"],
    ["on-demand", undefined, undefined],
    ["always-on", undefined, undefined],
  ] as const)("idleNote(%s, %p)", (mode, idleTimeout, want) => expect(idleNote({ mode, idleTimeout })).toBe(want))

  test("idleOptions keeps a custom value", () => {
    expect(idleOptions(900)).toEqual([0, 300, 900, 1800, 3600, 7200])
    expect(idleOptions(600)).toEqual([0, 300, 600, 900, 1800, 3600, 7200])
  })
})
