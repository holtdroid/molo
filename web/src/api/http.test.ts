import { describe, expect, test } from "bun:test"
import { reminderInputs, webAuthnOptions } from "./http"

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
