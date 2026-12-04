import { describe, expect, test } from "bun:test"
import type { AIConfig, AIProvider } from "@/api/types"
import {
  budgetLine,
  budgetShare,
  formatTokens,
  formatUSD,
  keySecretFor,
  limitText,
  parseLimit,
  providerProblem,
  setScriptLimit,
  withoutProvider,
  withProvider,
} from "./ai"

const claude: AIProvider = { name: "claude", kind: "anthropic", model: "claude-opus-5-5" }
const base: AIConfig = {
  providers: [],
  server: { tokens: 2_000_000, usd: 0 },
  script: { tokens: 200_000, usd: 0 },
  scripts: [],
}

test.each([
  [0, "0"],
  [999, "999"],
  [48_210, "48.2k"],
  [200_000, "200k"],
  [2_000_000, "2M"],
  [1_250_000, "1.3M"],
])("formatTokens(%d)", (n, want) => {
  expect(formatTokens(n)).toBe(want)
})

test.each([
  [0, "$0"],
  [0.004, "<$0.01"],
  [0.31, "$0.31"],
  [12, "$12.00"],
])("formatUSD(%d)", (v, want) => {
  expect(formatUSD(v)).toBe(want)
})

describe("budgets", () => {
  test("line and share take the larger of tokens and money", () => {
    const limit = { tokens: 200_000, usd: 1 }
    expect(budgetLine({ tokens: 50_000, usd: 0.8 }, limit)).toBe("50k of 200k tokens · $0.80 of $1.00")
    expect(budgetShare({ tokens: 50_000, usd: 0.8 }, limit)).toBe(80)
    expect(budgetShare({ tokens: 900_000, usd: 0 }, limit)).toBe(100)
  })
  test("no limit", () => {
    expect(budgetLine({ tokens: 10, usd: 0 }, { tokens: 0, usd: 0 })).toBe("10 tokens · $0 · no limit")
    expect(budgetShare({ tokens: 10, usd: 0 }, { tokens: 0, usd: 0 })).toBeUndefined()
    expect(limitText({ tokens: 0, usd: 0 })).toBe("No limit")
    expect(limitText({ tokens: 200_000, usd: 1.5 })).toBe("200k tokens and $1.50 a month")
  })
  test.each([
    ["", "", { tokens: 0, usd: 0 }],
    ["200 000", "1.5", { tokens: 200_000, usd: 1.5 }],
    ["-1", "", null],
    ["1.5", "", null],
    ["10", "x", null],
  ])("parseLimit(%p, %p)", (t, u, want) => {
    expect(parseLimit(t, u)).toEqual(want)
  })
})

describe("providerProblem", () => {
  test.each([
    [claude, false],
    [{ ...claude, name: "Claude" }, true],
    [{ ...claude, model: " " }, true],
    [{ ...claude, keySecret: "lower" }, true],
    [{ ...claude, baseUrl: "https://u:p@example.dev" }, true],
    [{ ...claude, baseUrl: "ftp://example.dev" }, true],
    [{ ...claude, baseUrl: "http://ollama.example.dev:11434/v1" }, false],
    [{ ...claude, inputPrice: -1 }, true],
  ])("%o", (p, bad) => {
    expect(providerProblem(p, []) !== null).toBe(bad)
  })
  test("names are unique", () => {
    expect(providerProblem(claude, [claude])).toContain("Another provider")
  })
})

test("providers and script budgets", () => {
  const one = withProvider(base, claude)
  expect(one.default).toBe("claude")
  const renamed = withProvider(one, { ...claude, name: "main" }, "claude")
  expect(renamed.providers.map((p) => p.name)).toEqual(["main"])
  expect(renamed.default).toBe("main")
  expect(withoutProvider(renamed, "main")).toMatchObject({ providers: [], default: undefined })
  const limited = setScriptLimit(setScriptLimit(base, "b", { tokens: 1, usd: 0 }), "a", { tokens: 2, usd: 0 })
  expect(limited.scripts.map((l) => l.script)).toEqual(["a", "b"])
  expect(setScriptLimit(limited, "a", null).scripts.map((l) => l.script)).toEqual(["b"])
  expect(keySecretFor("open-router")).toBe("AI_OPEN_ROUTER_KEY")
})
