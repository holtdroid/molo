import { describe, expect, test } from "bun:test"
import {
  loginProblem,
  nameFromTitle,
  secondsLeft,
  sortVariables,
  splitList,
  variableKey,
  variableProblem,
} from "./variables"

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

describe("loginProblem", () => {
  test.each([
    [{ name: "GM", title: "GastroMarket", password: "pa55", isNew: true }, false],
    [{ name: "GM", title: "GastroMarket", password: "pa5", isNew: true }, true],
    [{ name: "GM", title: "GastroMarket", password: "", isNew: false }, false],
    [{ name: "GM", title: "GastroMarket", password: "abc", isNew: false }, true],
    [{ name: "GM", title: " ", password: "pa55", isNew: true }, true],
    [{ name: "gm", title: "x", password: "pa55", isNew: true }, true],
  ])("%o", (input, bad) => {
    expect(loginProblem(input) !== null).toBe(bad)
  })
})

test("splitList takes lines and commas", () => {
  expect(splitList("com.example.a, com.example.b\n\n https://x.example.dev ")).toEqual([
    "com.example.a",
    "com.example.b",
    "https://x.example.dev",
  ])
})

test("secondsLeft rounds up and stops at zero", () => {
  const until = "2026-12-04T10:00:30Z"
  expect(secondsLeft(until, Date.parse("2026-12-04T10:00:00.500Z"))).toBe(30)
  expect(secondsLeft(until, Date.parse("2026-12-04T10:01:00Z"))).toBe(0)
})

test("nameFromTitle matches the server's names", () => {
  expect(nameFromTitle("GitHub (work)")).toBe("GITHUB_WORK")
  expect(nameFromTitle("1Password")).toBe("LOGIN_1PASSWORD")
  expect(nameFromTitle("Почта")).toBe("LOGIN")
})
