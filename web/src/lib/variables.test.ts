import { describe, expect, test } from "bun:test"
import { sortVariables, variableKey, variableProblem } from "./variables"

describe("variableProblem", () => {
  test.each([
    [{ name: "CITY", kind: "var" as const, value: "" }, false],
    [{ name: "GM_PHONE", kind: "secret" as const, value: "1234" }, false],
    [{ name: "PIN", kind: "secret" as const, value: "123" }, true],
    [{ name: "city", kind: "var" as const, value: "x" }, true],
    [{ name: "_X", kind: "var" as const, value: "x" }, true],
    [{ name: "A".repeat(65), kind: "var" as const, value: "x" }, true],
    [{ name: "X", kind: "var" as const, value: "x", script: "gm-login" }, false],
    [{ name: "X", kind: "var" as const, value: "x", script: "GM Login" }, true],
  ])("%o", (input, bad) => {
    expect(variableProblem(input) !== null).toBe(bad)
  })
})

test("server scope first, then scripts by slug", () => {
  const at = "2026-12-04T10:00:00Z"
  const list = sortVariables([
    { name: "B", kind: "var", script: "gm-login", updatedAt: at },
    { name: "Z", kind: "secret", updatedAt: at },
    { name: "A", kind: "var", updatedAt: at },
  ])
  expect(list.map(variableKey)).toEqual(["/A", "/Z", "gm-login/B"])
})
