import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { contrast, themeBlocks } from "./contrast"
import { asThemeChoice, nextTheme } from "./theme"

const blocks = themeBlocks(readFileSync(new URL("../theme.css", import.meta.url), "utf8"))
const light = blocks[":root"] ?? {}
const roles = (o: Record<string, string>) =>
  Object.keys(o)
    .filter((k) => k !== "radius")
    .toSorted()
const dark = blocks[".dark"] ?? {}

const text: [string, string][] = [
  ["foreground", "background"],
  ["foreground", "surface"],
  ["foreground", "surface-2"],
  ["muted-foreground", "background"],
  ["muted-foreground", "surface"],
  ["muted-foreground", "surface-2"],
  ["primary", "background"],
  ["primary", "surface"],
  ["primary", "primary-soft"],
  ["primary-foreground", "primary"],
  ["agent", "background"],
  ["agent", "surface"],
  ["agent", "agent-soft"],
  ["agent-foreground", "agent"],
  ["ok", "ok-soft"],
  ["warn", "warn-soft"],
  ["danger", "danger-soft"],
  ["danger", "surface"],
  ["stage-foreground", "stage"],
  ["paper-foreground", "paper"],
]

describe("theme", () => {
  test("light and dark define the same colour roles", () => {
    expect(roles(dark)).toEqual(roles(light))
  })
  for (const [name, vars] of [
    ["light", light],
    ["dark", dark],
  ] as const) {
    test.each(text)(`${name}: %s on %s is AA`, (fg, bg) => {
      expect(vars[fg]).toBeDefined()
      expect(vars[bg]).toBeDefined()
      expect(contrast(vars[fg] ?? "", vars[bg] ?? "")).toBeGreaterThanOrEqual(4.5)
    })
  }
})

describe("contrast", () => {
  test("black on white is 21", () => {
    expect(contrast("#000", "#ffffff")).toBeCloseTo(21)
  })
  test("is symmetric", () => {
    expect(contrast("#3b4fd8", "#f6f4ef")).toBeCloseTo(contrast("#f6f4ef", "#3b4fd8"))
  })
})

describe("theme choice", () => {
  test("unknown values follow the system", () => {
    expect(asThemeChoice(undefined)).toBe("system")
    expect(asThemeChoice("sepia")).toBe("system")
    expect(asThemeChoice("dark")).toBe("dark")
  })
  test("cycles system → light → dark → system", () => {
    expect(nextTheme("system")).toBe("light")
    expect(nextTheme("light")).toBe("dark")
    expect(nextTheme("dark")).toBe("system")
  })
})
