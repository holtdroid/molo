import { describe, expect, test } from "bun:test"
import { supportLink, validTip, type SupportLinkInput } from "./support-link"

const siteUrl = "https://molo.example.dev/support"

describe("supportLink", () => {
  const cases: [string, SupportLinkInput, string][] = [
    ["abstract page", { siteUrl }, "https://molo.example.dev/support"],
    ["id only in the fragment", { siteUrl, id: "molo1abc" }, "https://molo.example.dev/support#id=molo1abc"],
    [
      "tip with amount",
      { siteUrl, id: "molo1abc", kind: "tip", amount: 5 },
      "https://molo.example.dev/support#id=molo1abc&plan=tip&amount=5",
    ],
    [
      "monthly from a card",
      { siteUrl, id: "molo1abc", kind: "monthly", amount: 3, from: 4 },
      "https://molo.example.dev/support?utm_content=card-4#id=molo1abc&plan=monthly&amount=3",
    ],
    ["amount without a plan is dropped", { siteUrl, amount: 5 }, "https://molo.example.dev/support"],
  ]

  test.each(cases)("%s", (_, input, want) => expect(supportLink(input)).toBe(want))
})

describe("validTip", () => {
  test.each([
    [2, true],
    [3, true],
    [1.99, false],
    [Number.NaN, false],
    [5000, false],
  ])("%d → %p", (amount, want) => expect(validTip(amount)).toBe(want))
})
