import { describe, expect, test } from "bun:test"
import { passwordProblem } from "./password"

describe("passwordProblem", () => {
  test.each([
    ["short", "short", "Use at least 12 characters."],
    [" padded password ", " padded password ", "Remove spaces at the start or end."],
    ["correct horse battery", "correct horse", "The passwords don't match."],
    ["correct horse battery", "correct horse battery", null],
    ["молоко-молоко", "молоко-молоко", null],
  ])("%p", (password, confirm, want) => {
    expect(passwordProblem(password, confirm)).toBe(want)
  })
})
