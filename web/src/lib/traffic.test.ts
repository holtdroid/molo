import { describe, expect, test } from "bun:test"
import type { TrafficState } from "@/api/types"
import {
  flowMeta,
  flowQuery,
  headerLines,
  prettyBody,
  splitUrl,
  statusLabel,
  statusTone,
  trafficStatus,
  windowLine,
} from "./traffic"

const base: TrafficState = {
  mode: "on-demand",
  running: true,
  available: true,
  inspecting: false,
  caInstalled: false,
  flows: 0,
  windows: [],
}

describe("trafficStatus", () => {
  test.each([
    ["off", { ...base, mode: "off" as const }, "Off"],
    ["agent error", { ...base, error: "asking the agent about traffic: timeout" }, "Unreachable"],
    ["asleep", { ...base, running: false }, "Asleep"],
    ["no sidecar", { ...base, available: false }, "Not available"],
    ["ca failed", { ...base, caError: "remount failed" }, "Not decoding"],
    ["decoding", { ...base, inspecting: true }, "Decoding secure traffic"],
    ["plain", base, "Plain traffic only"],
  ])("%s", (_, s, want) => expect(trafficStatus(s).label).toBe(want))
})

describe("windowLine", () => {
  test.each([
    ["owner", "owner", "2026-12-04T10:10:00Z", "You · until 10:10 UTC"],
    ["agent", "agent · Claude · laptop", "2026-12-04T10:05:00Z", "Claude · laptop · until 10:05 UTC"],
    ["script", "script · cart · r_123", "2026-12-04T09:00:20Z", "Script cart · until 09:00 UTC"],
  ])("%s", (_, by, until, want) => expect(windowLine(by, until)).toBe(want))
})

describe("flowQuery", () => {
  test.each([
    ["empty", "", "", { limit: 100 }],
    ["both", " api.example ", "4xx", { limit: 100, contains: "api.example", status: "4xx" }],
  ])("%s", (_, contains, status, want) => expect(flowQuery(contains, status)).toEqual(want))
})

describe("flows", () => {
  test("splitUrl", () => {
    expect(splitUrl("https://api.example.com/v1/cart?n=2")).toEqual({ host: "api.example.com", path: "/v1/cart?n=2" })
    expect(splitUrl("not a url")).toEqual({ host: "", path: "not a url" })
  })

  test.each([
    ["ok", { status: 200 }, "ok", "200"],
    ["client error", { status: 404 }, "warn", "404"],
    ["server error", { status: 503 }, "danger", "503"],
    ["failed", { status: 0, error: "tls: bad certificate" }, "danger", "Failed"],
    ["tunnel", { status: 200, tunnel: true, method: "CONNECT" }, "neutral", "Encrypted"],
  ])("status %s", (_, f, tone, label) => {
    expect(statusTone(f)).toBe(tone as never)
    expect(statusLabel({ method: "GET", ...f })).toBe(label)
  })

  test("flowMeta", () => {
    expect(flowMeta({ start: 10, end: 52, size: 1500, mimeType: "application/json; charset=utf-8" })).toBe(
      "42 ms · 1.5 KB · application/json",
    )
    expect(flowMeta({ start: 10 })).toBe("")
  })

  test("prettyBody", () => {
    expect(prettyBody('{"a":[1]}', "application/json")).toBe('{\n  "a": [\n    1\n  ]\n}')
    expect(prettyBody("plain text")).toBe("plain text")
    expect(prettyBody("{broken", "application/json")).toBe("{broken")
  })

  test("headerLines", () => {
    expect(headerLines({ b: "2", A: "1" })).toEqual([
      ["A", "1"],
      ["b", "2"],
    ])
    expect(headerLines(undefined)).toEqual([])
  })
})
