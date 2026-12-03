import type { Achievement, AchievementCategory } from "@/api/types"

export type AchievementSort = "closest" | "recent" | "rarest"

export const sortLabels: Record<AchievementSort, string> = {
  closest: "Closest to unlocking",
  recent: "Recently unlocked",
  rarest: "Rarest first",
}

function closeness(a: Achievement): number {
  if (a.unlockedAt) return -1
  if (!a.progress || a.progress.target <= 0) return -2
  return a.progress.current / a.progress.target
}

export function viewAchievements(
  items: readonly Achievement[],
  category: AchievementCategory | "all",
  sort: AchievementSort,
): Achievement[] {
  const filtered = items.filter((a) => category === "all" || a.category === category)
  switch (sort) {
    case "closest":
      return filtered.toSorted((a, b) => closeness(b) - closeness(a))
    case "recent":
      return filtered.toSorted((a, b) => Number(Boolean(b.unlockedAt)) - Number(Boolean(a.unlockedAt)))
    case "rarest":
      return filtered.toSorted((a, b) => a.rarity - b.rarity)
  }
}
