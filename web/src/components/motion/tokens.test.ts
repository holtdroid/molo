import { describe, expect, test } from "bun:test"
import { maxStagger, routeKey, stagger, tickDirection } from "./tokens"

describe("stagger", () => {
  test("first item and single lists start at once", () => {
    expect(stagger(0, 10)).toBe(0)
    expect(stagger(3, 1)).toBe(0)
  })
  test("uses the step for short lists", () => {
    expect(stagger(2, 3)).toBeCloseTo(0.06)
  })
  test("never exceeds the total budget", () => {
    for (const count of [2, 6, 40, 500]) {
      expect(stagger(count - 1, count)).toBeLessThanOrEqual(maxStagger + 1e-9)
      expect(stagger(count + 10, count)).toBeLessThanOrEqual(maxStagger + 1e-9)
    }
  })
})

describe("tickDirection", () => {
  test.each([
    [1, 2, 1],
    [5, 3, -1],
    [4, 4, 0],
    ["1.5 GB", "2 GB", 1],
    ["9", "10", 1],
    ["idle", "busy", 1],
  ] as const)("%p → %p", (from, to, want) => {
    expect(tickDirection(from, to)).toBe(want)
  })
})

describe("routeKey", () => {
  test.each([
    ["/devices", "devices"],
    ["/devices/abc", "devices/abc"],
    ["/skills", "skills"],
    ["/skills/s1", "skills"],
    ["/tasks/t1/", "tasks"],
    ["/agent/tasks/at_1", "agent"],
    ["/settings/identity", "settings/identity"],
    ["/", ""],
  ])("%s", (path, want) => {
    expect(routeKey(path)).toBe(want)
  })
})
