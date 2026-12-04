import { describe, expect, test } from "bun:test"
import {
  clampPercent,
  formatBytes,
  formatDate,
  formatDateTime,
  formatDuration,
  formatNumber,
  formatUptime,
  percent,
  shortId,
} from "./format"

describe("shortId", () => {
  test.each([
    ["molo1qx7w9k3t5m2r8vjd0n4e6lqh2yfz9pc3s8ua5", "molo1qx7w…s8ua5"],
    ["molo1short", "molo1short"],
  ])("%s", (id, want) => expect(shortId(id)).toBe(want))
})

describe("formatUptime", () => {
  test.each([
    [23 * 86400 + 4 * 3600, { main: "23 days", rest: "4 h" }],
    [86400 + 60, { main: "1 day", rest: "0 h" }],
    [3 * 3600 + 120, { main: "3 h", rest: "2 min" }],
    [59, { main: "0 min", rest: "" }],
  ])("%i", (seconds, want) => expect(formatUptime(seconds)).toEqual(want))
})

describe("formatDuration", () => {
  test.each([
    [42, "42 s"],
    [68, "1 m 08 s"],
    [-3, "0 s"],
    [600, "10 m 00 s"],
  ])("%i", (seconds, want) => expect(formatDuration(seconds)).toBe(want))
})

describe("percent", () => {
  test.each([
    [23, 30, 77],
    [812, 1000, 81],
    [5, 0, 0],
    [12, 10, 100],
  ])("%i of %i", (a, b, want) => expect(percent(a, b)).toBe(want))
})

describe("formatNumber", () => {
  test("thousands separator", () => expect(formatNumber(1000)).toBe("1,000"))
})

describe("formatDate", () => {
  test.each([
    ["2026-10-02T09:00:00Z", "2 Oct 2026"],
    ["not a date", "not a date"],
  ])("%s", (iso, want) => expect(formatDate(iso)).toBe(want))
})

describe("formatDateTime", () => {
  test.each([
    ["2026-11-09T19:30:00Z", "9 Nov 2026, 19:30 UTC"],
    ["not a date", "not a date"],
  ])("%s", (iso, want) => expect(formatDateTime(iso)).toBe(want))
})

describe("formatBytes", () => {
  test.each([
    [512, "512 B"],
    [1_500, "1.5 KB"],
    [42_000_000, "42 MB"],
    [3_100_000_000, "3.1 GB"],
  ])("%i", (n, want) => expect(formatBytes(n)).toBe(want))
})

describe("clampPercent", () => {
  test.each([
    [42, 42],
    [-5, 0],
    [180, 100],
    [Number.NaN, 0],
    [Number.POSITIVE_INFINITY, 0],
  ])("%p → %p", (v, want) => {
    expect(clampPercent(v)).toBe(want)
  })
})
