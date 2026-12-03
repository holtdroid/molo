import { describe, expect, test } from "bun:test"
import webPackage from "../../package.json"
import screenPackage from "../../vendor/device-screen/package.json"
import type { DeviceMode, DeviceState } from "@/api/types"
import {
  agentBase,
  deviceAction,
  deviceClipboard,
  devicePollMs,
  overlayFor,
  type PhaseInput,
  screenPhase,
  screenshotName,
  wakesOnOpen,
} from "./screen"

const dev = (state: DeviceState, mode: DeviceMode = "on-demand", reason?: string) => ({ state, mode, reason })

describe("screenPhase", () => {
  const base: PhaseInput = { device: dev("running"), status: null, stream: true, wakePending: false }
  test.each([
    ["running, connecting", base, "connecting", undefined],
    ["running, live", { ...base, status: "live" as const }, "live", undefined],
    ["running, retrying", { ...base, status: "retrying" as const }, "reconnecting", undefined],
    ["running, no stream", { ...base, stream: false, status: "live" as const }, "preview", undefined],
    ["starting", { ...base, device: dev("starting") }, "waking", undefined],
    ["stopping", { ...base, device: dev("stopping") }, "sleeping", undefined],
    ["on-demand stopped after a sleep", { ...base, device: dev("stopped") }, "asleep", undefined],
    [
      "on-demand stopped, wake on open pending",
      { ...base, device: dev("stopped"), wakePending: true },
      "waking",
      undefined,
    ],
    ["always-on stopped", { ...base, device: dev("stopped", "always-on") }, "asleep", undefined],
    ["wake pending", { ...base, device: dev("failed", "always-on"), wakePending: true }, "waking", undefined],
    ["failed with reason", { ...base, device: dev("failed", "on-demand", "out of slots") }, "failed", "out of slots"],
    ["failed wake request", { ...base, device: dev("stopped"), wakeError: "no free slot" }, "failed", "no free slot"],
    [
      "wake error wins over the old reason",
      { ...base, device: dev("failed", "on-demand", "old"), wakeError: "new" },
      "failed",
      "new",
    ],
  ])("%s", (_, input, phase, reason) => expect(screenPhase(input)).toEqual({ phase, reason } as never))
})

describe("overlayFor", () => {
  test.each([
    ["live", undefined, null],
    ["waking", undefined, { title: "Waking up", busy: true }],
    ["asleep", undefined, { title: "Asleep", busy: false, action: "wake" }],
    ["failed", "disk full", { title: "Couldn't start the device", busy: false, action: "retry", detail: "disk full" }],
    [
      "failed",
      undefined,
      { title: "Couldn't start the device", busy: false, action: "retry", detail: "It stopped unexpectedly." },
    ],
    ["reconnecting", undefined, { title: "Reconnecting", busy: true, dim: true }],
  ] as const)("%s %s", (phase, reason, want) => {
    const got = overlayFor({ phase, reason })
    if (want === null) expect(got).toBeNull()
    else expect(got).toMatchObject(want)
  })

  test("no store-unsafe words", () => {
    const phases = ["asleep", "waking", "sleeping", "failed", "preview", "connecting", "live", "reconnecting"] as const
    for (const phase of phases) {
      const o = overlayFor({ phase })
      expect(`${o?.title ?? ""} ${o?.detail ?? ""}`).not.toMatch(/android|apk|emulator/i)
    }
  })
})

describe("wakesOnOpen", () => {
  test.each([
    [dev("stopped", "on-demand"), true],
    [dev("stopped", "always-on"), false],
    [dev("failed", "on-demand"), false],
    [dev("running", "on-demand"), false],
    [{ ...dev("stopped", "on-demand"), busy: "restore" as const }, false],
  ])("%o", (d, want) => expect(wakesOnOpen(d)).toBe(want))
})

describe("devicePollMs", () => {
  test.each([
    [undefined, false],
    [dev("starting"), 1000],
    [dev("stopping"), 1000],
    [dev("stopped"), false],
    [dev("stopped", "always-on"), false],
    [dev("running"), 10_000],
    [dev("failed"), false],
    [{ ...dev("stopped"), busy: "snapshot" }, 2000],
  ] as const)("%o", (d, want) => expect(devicePollMs(d)).toBe(want))
})

describe("agentBase", () => {
  test.each([
    [{ id: "abc", agentPath: "/d/abc/agent" }, "/d/abc/agent"],
    [{ id: "abc", agentPath: "/d/abc/agent/" }, "/d/abc/agent"],
    [{ id: "a b", agentPath: "" }, "/d/a%20b/agent"],
  ])("%o", (d, want) => expect(agentBase(d)).toBe(want))
})

describe("screenshotName", () => {
  test.each([
    ["Pixel-ish", "pixel-ish-2026-12-03-10-20-30.png"],
    ["  ", "device-2026-12-03-10-20-30.png"],
    ["Work phone #2", "work-phone-2-2026-12-03-10-20-30.png"],
  ])("%s", (name, want) => expect(screenshotName(name, new Date("2026-12-03T10:20:30.123Z"))).toBe(want))
})

describe("device-screen peers", () => {
  const deps: Record<string, string> = webPackage.dependencies
  test.each(Object.entries(screenPackage.peerDependencies).filter(([name]) => name.startsWith("@yume-chan/")))(
    "%s is pinned to %s",
    (name, version) => expect(deps[name]).toBe(version),
  )
})

describe("agent calls", () => {
  const calls: { url: string; method?: string }[] = []
  const reply = (status: number, body?: unknown) => async (url: string, init?: RequestInit) => {
    calls.push({ url, method: init?.method })
    return new Response(body === undefined ? null : JSON.stringify(body), { status })
  }

  test.each([
    ["volume-up", 204, true],
    ["rotate-left", 204, true],
    ["volume-down", 403, false],
  ] as const)("%s → %d", async (action, status, ok) => {
    calls.length = 0
    const got = deviceAction("/d/x/agent", action, reply(status)).then(
      () => true,
      () => false,
    )
    expect(await got).toBe(ok)
    expect(calls).toEqual([{ url: `/d/x/agent/v1/device/actions/${action}`, method: "POST" }])
  })

  test.each([
    [200, { text: "hello" }, "hello"],
    [200, { text: 3 }, ""],
    [200, {}, ""],
  ])("clipboard %d %o", async (status, body, want) => {
    expect(await deviceClipboard("/d/x/agent", reply(status, body))).toBe(want)
  })

  test("clipboard error", async () => {
    expect(await deviceClipboard("/d/x/agent", reply(409)).catch(() => "failed")).toBe("failed")
  })
})
