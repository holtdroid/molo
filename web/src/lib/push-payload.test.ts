import { describe, expect, test } from "bun:test"
import { parsePayload, safePath } from "./push-payload"

describe("safePath", () => {
  test.each([
    ["/devices/d1", "/devices/d1"],
    ["/inbox", "/inbox"],
    ["//evil.example.dev/x", "/"],
    ["https://evil.example.dev", "/"],
    ["/\\evil.example.dev", "/"],
    ["/\t/evil.example.dev", "/"],
    ["/\n/evil.example.dev", "/"],
    ["javascript:alert(1)", "/"],
    [42, "/"],
    [undefined, "/"],
  ])("%p", (url, want) => expect(safePath(url)).toBe(want))
})

describe("parsePayload", () => {
  test("a full message", () => {
    expect(
      parsePayload(
        JSON.stringify({
          kind: "approval",
          title: "Claude needs your OK",
          body: "Pay",
          url: "/devices/d1",
          tag: "ap_1",
        }),
      ),
    ).toEqual({ kind: "approval", title: "Claude needs your OK", body: "Pay", url: "/devices/d1", tag: "ap_1" })
  })
  test.each([null, "", "not json", "[1,2]", "null"])("falls back for %p", (text) => {
    expect(parsePayload(text)).toEqual({ kind: "notification", title: "Molo", body: "", url: "/", tag: undefined })
  })
  test("drops a foreign url", () => {
    expect(parsePayload(JSON.stringify({ title: "x", url: "https://evil.example.dev" })).url).toBe("/")
  })
})
