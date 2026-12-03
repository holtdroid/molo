import { describe, expect, test } from "bun:test"
import { linkToken } from "./link-token"

describe("linkToken", () => {
  test.each([
    ["#token=abc123", "abc123"],
    ["token=abc123", "abc123"],
    ["#token=", undefined],
    ["", undefined],
    ["#other=1&token=x-y_z", "x-y_z"],
  ])("%p", (hash, want) => expect(linkToken(hash)).toBe(want))
})
