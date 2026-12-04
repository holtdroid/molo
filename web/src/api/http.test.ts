import { describe, expect, test } from "bun:test"
import { ApiError } from "./api"
import {
  agentStreamUrl,
  exportUrl,
  importUrl,
  reachableFetch,
  reminderInputs,
  watchAgentStream,
  watchEvents,
  webAuthnOptions,
} from "./http"

describe("webAuthnOptions", () => {
  test.each([
    ["go-webauthn wrapper", { publicKey: { challenge: "abc" } }, { challenge: "abc" }],
    ["bare options", { challenge: "abc" }, { challenge: "abc" }],
    ["null", null, null],
  ])("%s", (_, input, want) => {
    expect(webAuthnOptions(input)).toEqual(want)
  })
})

describe("reminderInputs", () => {
  test("keeps the server's milestone and memory", () => {
    const got = reminderInputs({
      now: 10,
      firstRunAt: 1,
      support: { subscription: null },
      milestones: [{ variant: 4, at: 5, device: "Pixel" }],
      memory: { declines: 1, disabled: false, lastVariant: 9, lastShownAt: 3, variantShownAt: { "9": 3 } },
    })
    expect(got).toEqual({
      now: 10,
      firstRunAt: 1,
      support: { oneTimeAt: undefined, subscription: null },
      milestones: [{ variant: 4, at: 5, device: "Pixel" }],
      memory: {
        declines: 1,
        disabled: false,
        lastVariant: 9,
        lastShownAt: 3,
        snoozedUntil: undefined,
        variantShownAt: { 9: 3 },
      },
    })
  })
})

describe("watchEvents", () => {
  type Listener = (e: MessageEvent<string>) => void
  class FakeSource {
    readyState = 0
    closed = false
    listeners: Record<string, Listener[]> = {}
    constructor(readonly url: string) {}
    addEventListener(type: string, fn: Listener) {
      ;(this.listeners[type] ??= []).push(fn)
    }
    close() {
      this.closed = true
      this.readyState = 2
    }
    emit(type: string, data = "") {
      for (const fn of this.listeners[type] ?? []) fn(new MessageEvent(type, { data }))
    }
  }
  const event = (id: number) => JSON.stringify({ id, at: "2026-12-03T10:00:00Z", device: "d1", type: "step" })
  const tick = () => new Promise((r) => setTimeout(r, 5))

  test("reconnects after the stream fails for good, resuming after the last event", async () => {
    const sources: FakeSource[] = []
    const got: number[] = []
    let opened = 0
    const stop = watchEvents(
      "/api/v1/devices/d1/activity",
      (e) => got.push(e.id),
      () => opened++,
      (url) => {
        const s = new FakeSource(url)
        sources.push(s)
        return s
      },
      1,
    )
    sources[0]?.emit("open")
    sources[0]?.emit("activity", event(1764756000000005))
    sources[0]?.emit("error")
    await tick()
    expect(sources).toHaveLength(1)
    sources[0]!.readyState = 2
    sources[0]?.emit("error")
    await tick()
    expect(sources.map((s) => s.url)).toEqual([
      "/api/v1/devices/d1/activity",
      "/api/v1/devices/d1/activity?since=1764756000000005",
    ])
    sources[1]?.emit("open")
    expect(opened).toBe(2)
    expect(got).toEqual([1764756000000005])
    stop()
    expect(sources[1]?.closed).toBe(true)
    sources[1]?.emit("error")
    await tick()
    expect(sources).toHaveLength(2)
  })
})

describe("watchAgentStream", () => {
  type Listener = (e: MessageEvent<string>) => void
  class FakeSource {
    readyState = 0
    closed = false
    listeners: Record<string, Listener[]> = {}
    constructor(readonly url: string) {}
    addEventListener(type: string, fn: Listener) {
      ;(this.listeners[type] ??= []).push(fn)
    }
    close() {
      this.closed = true
      this.readyState = 2
    }
    emit(type: string, data = "") {
      for (const fn of this.listeners[type] ?? []) fn(new MessageEvent(type, { data }))
    }
  }
  const tick = () => new Promise((r) => setTimeout(r, 5))
  const update = (task: string, seq: number) =>
    JSON.stringify({ event: { task, seq, at: "2026-12-04T10:00:00Z", type: "text", text: "hi" } })

  test.each([
    [{}, "/api/v1/agent/stream"],
    [{ task: "at_1" }, "/api/v1/agent/stream?task=at_1"],
    [{ task: "at_1", after: 7 }, "/api/v1/agent/stream?task=at_1&after=7"],
    [{ after: 7 }, "/api/v1/agent/stream"],
  ])("url %o", (options, want) => {
    expect(agentStreamUrl("", options)).toBe(want)
  })

  test("resumes a task after its last event when the stream drops", async () => {
    const sources: FakeSource[] = []
    const got: number[] = []
    const stop = watchAgentStream(
      "",
      { task: "at_1", after: 2 },
      (u) => got.push(u.event?.seq ?? 0),
      undefined,
      (url) => {
        const s = new FakeSource(url)
        sources.push(s)
        return s
      },
      1,
    )
    sources[0]?.emit("update", update("at_1", 3))
    sources[0]?.emit("update", update("at_2", 9))
    sources[0]!.readyState = 2
    sources[0]?.emit("error")
    await tick()
    expect(sources.map((s) => s.url)).toEqual([
      "/api/v1/agent/stream?task=at_1&after=2",
      "/api/v1/agent/stream?task=at_1&after=3",
    ])
    expect(got).toEqual([3, 9])
    stop()
    expect(sources[1]?.closed).toBe(true)
  })
})

describe("reachableFetch", () => {
  test("a network failure becomes a readable ApiError", async () => {
    const f = reachableFetch(async () => {
      throw new TypeError("Failed to fetch")
    })
    const err = await f(new Request("http://molo.example.dev/api/v1/auth")).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 0 })
  })

  test("responses pass through", async () => {
    const f = reachableFetch(async () => new Response("ok", { status: 503 }))
    expect((await f(new Request("http://molo.example.dev/x"))).status).toBe(503)
  })
})

describe("snapshot urls", () => {
  test("export", () => expect(exportUrl("", "d1", "s/1")).toBe("/api/v1/devices/d1/snapshots/s%2F1/export"))
  test.each([
    ["no label", "", "/api/v1/devices/d1/snapshots/import"],
    ["blank label", "  ", "/api/v1/devices/d1/snapshots/import"],
    ["label", " Before update ", "/api/v1/devices/d1/snapshots/import?label=Before+update"],
  ])("import with %s", (_, label, want) => expect(importUrl("", "d1", label)).toBe(want))
})
