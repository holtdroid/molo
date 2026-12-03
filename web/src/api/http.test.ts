import { describe, expect, test } from "bun:test"
import { webAuthnOptions } from "./http"

describe("webAuthnOptions", () => {
  test.each([
    ["go-webauthn wrapper", { publicKey: { challenge: "abc" } }, { challenge: "abc" }],
    ["bare options", { challenge: "abc" }, { challenge: "abc" }],
    ["null", null, null],
  ])("%s", (_, input, want) => {
    expect(webAuthnOptions(input)).toEqual(want)
  })
})
