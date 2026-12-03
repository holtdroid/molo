import { describe, expect, test } from "bun:test"
import type { Achievement } from "@/api/types"
import { viewAchievements, type AchievementSort } from "./achievements"

const a = (id: string, patch: Partial<Achievement>): Achievement => ({
  id,
  category: "uptime",
  title: id,
  description: "",
  rarity: 50,
  hidden: false,
  ...patch,
})

const items: Achievement[] = [
  a("done", { unlockedAt: "1 Dec", rarity: 40 }),
  a("half", { progress: { label: "", current: 5, target: 10 }, rarity: 10 }),
  a("almost", { progress: { label: "", current: 9, target: 10 }, rarity: 30, category: "devices" }),
  a("secret", { hidden: true, category: "hidden", rarity: 0.4 }),
]

describe("viewAchievements", () => {
  const cases: [string, Parameters<typeof viewAchievements>[1], AchievementSort, string[]][] = [
    ["closest first", "all", "closest", ["almost", "half", "done", "secret"]],
    ["unlocked first", "all", "recent", ["done", "half", "almost", "secret"]],
    ["rarest first", "all", "rarest", ["secret", "half", "almost", "done"]],
    ["one category", "uptime", "closest", ["half", "done"]],
    ["hidden only", "hidden", "rarest", ["secret"]],
  ]

  test.each(cases)("%s", (_, category, sort, want) => {
    expect(viewAchievements(items, category, sort).map((x) => x.id)).toEqual(want)
  })
})
