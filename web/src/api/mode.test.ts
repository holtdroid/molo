import { describe, expect, test } from "bun:test"
import { apiMode } from "./mode"

describe("apiMode", () => {
  test.each([
    [{ DEV: true }, "fixtures"],
    [{ DEV: false }, "http"],
    [{ DEV: true, VITE_MOLO_API: "http" }, "http"],
    [{ DEV: false, VITE_MOLO_API: "fixtures" }, "fixtures"],
    [{ DEV: false, VITE_MOLO_API: "bogus" }, "http"],
  ])("%o → %s", (env, want) => {
    expect(apiMode(env)).toBe(want as "fixtures" | "http")
  })
})
