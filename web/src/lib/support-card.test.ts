import { describe, expect, test } from "bun:test"
import {
  decideReminder,
  emptyMemory,
  idle,
  intervalDays,
  remember,
  reminderVariants,
  type ReminderContext,
  type ReminderMemory,
  type VariantId,
} from "./support-card"
import sharedCasesJson from "./support-card.cases.json"

const DAY = 24 * 60 * 60 * 1000
const firstRunAt = Date.UTC(2026, 0, 1)
const now = firstRunAt + 100 * DAY

const base: ReminderContext = {
  now,
  firstRunAt,
  role: "admin",
  integrations: "on",
  achievements: true,
  support: { subscription: null },
  page: "devices",
  busy: idle,
  milestones: [{ variant: 4, at: now - DAY }],
  memory: emptyMemory,
}

function memory(patch: Partial<ReminderMemory>): ReminderMemory {
  return { ...emptyMemory, ...patch }
}

describe("decideReminder", () => {
  const blocked: [string, Partial<ReminderContext>, string][] = [
    ["integrations off", { integrations: "off" }, "integrations-off"],
    ["achievements paused", { achievements: false }, "achievements-off"],
    ["not an admin", { role: "user" }, "not-admin"],
    ["don't show again", { memory: memory({ disabled: true }) }, "disabled"],
    ["active subscription", { support: { subscription: "active" } }, "supporter"],
    ["tip 200 days ago", { support: { subscription: "inactive", oneTimeAt: now - 200 * DAY } }, "supporter"],
    ["first 14 days", { firstRunAt: now - 13 * DAY }, "grace-period"],
    ["snoozed for 3 months", { memory: memory({ snoozedUntil: now + DAY }) }, "snoozed"],
    ["shown 29 days ago", { memory: memory({ lastShownAt: now - 29 * DAY }) }, "cooldown"],
    ["one decline, shown 59 days ago", { memory: memory({ declines: 1, lastShownAt: now - 59 * DAY }) }, "cooldown"],
    ["two declines, shown 119 days ago", { memory: memory({ declines: 2, lastShownAt: now - 119 * DAY }) }, "cooldown"],
    ["skills page", { page: "other" }, "page"],
    ["screen streaming", { busy: { ...idle, streaming: true } }, "busy"],
    ["agent running", { busy: { ...idle, agentRunning: true } }, "busy"],
    ["skill running", { busy: { ...idle, skillRunning: true } }, "busy"],
    ["form with text", { busy: { ...idle, formDirty: true } }, "busy"],
    ["onboarding", { busy: { ...idle, onboarding: true } }, "busy"],
    ["error page", { busy: { ...idle, error: true } }, "busy"],
    ["no milestone", { milestones: [] }, "no-milestone"],
    ["milestone in the future", { milestones: [{ variant: 4, at: now + DAY }] }, "no-milestone"],
    ["same variant as last time", { memory: memory({ lastVariant: 4 }) }, "no-milestone"],
    [
      "three declines and no anniversary",
      { memory: memory({ declines: 3, lastShownAt: now - 400 * DAY }) },
      "no-milestone",
    ],
    [
      "update notice within 60 days",
      { milestones: [{ variant: 12, at: now }], memory: memory({ variantShownAt: { 12: now - 40 * DAY } }) },
      "no-milestone",
    ],
  ]

  test.each(blocked)("%s", (_, patch, reason) => {
    expect(decideReminder({ ...base, ...patch })).toEqual({ show: false, reason } as never)
  })

  const shown: [string, Partial<ReminderContext>, number][] = [
    ["quiet devices page", {}, 4],
    ["inbox page", { page: "inbox" }, 4],
    ["tip more than a year ago", { support: { subscription: "inactive", oneTimeAt: now - 400 * DAY } }, 4],
    ["exactly 14 days in", { firstRunAt: now - 14 * DAY }, 4],
    ["shown 30 days ago", { memory: memory({ lastShownAt: now - 30 * DAY, lastVariant: 1 }) }, 4],
    ["snooze over", { memory: memory({ snoozedUntil: now - 1 }) }, 4],
    [
      "oldest milestone first",
      {
        milestones: [
          { variant: 7, at: now - DAY },
          { variant: 1, at: now - 3 * DAY },
        ],
      },
      1,
    ],
    [
      "skips the variant shown last",
      {
        milestones: [
          { variant: 1, at: now - 3 * DAY },
          { variant: 7, at: now - DAY },
        ],
        memory: memory({ lastVariant: 1 }),
      },
      7,
    ],
    [
      "anniversary after three declines",
      {
        milestones: [
          { variant: 4, at: now - 2 * DAY },
          { variant: 10, at: now - DAY },
        ],
        memory: memory({ declines: 3, lastShownAt: now - 181 * DAY }),
      },
      10,
    ],
    [
      "update notice after 60 days",
      { milestones: [{ variant: 12, at: now }], memory: memory({ variantShownAt: { 12: now - 61 * DAY } }) },
      12,
    ],
  ]

  test.each(shown)("%s", (_, patch, variant) => {
    const d = decideReminder({ ...base, ...patch })
    expect(d.show).toBe(true)
    if (d.show) expect(d.variant.id).toBe(variant as never)
  })

  test("fills the device name", () => {
    const d = decideReminder({ ...base, milestones: [{ variant: 6, at: now, device: "Daily" }] })
    expect(d.show && d.text.startsWith('"Daily" has been up')).toBe(true)
  })
})

describe("intervalDays", () => {
  test.each([
    [0, 30],
    [1, 60],
    [2, 120],
    [3, 180],
    [9, 180],
    [-1, 30],
  ])("%i declines → %i days", (declines, days) => {
    expect(intervalDays(declines)).toBe(days)
  })
})

describe("remember", () => {
  const cases: [string, ReminderMemory, Parameters<typeof remember>[1], Partial<ReminderMemory>][] = [
    ["shown", emptyMemory, "shown", { lastShownAt: now, lastVariant: 4, variantShownAt: { 4: now } }],
    ["not now", memory({ declines: 1 }), "not-now", { declines: 2 }],
    ["close", emptyMemory, "close", { declines: 1 }],
    ["primary resets declines", memory({ declines: 2 }), "primary", { declines: 0 }],
    ["snooze 90 days", emptyMemory, "snooze", { snoozedUntil: now + 90 * DAY }],
    ["never", emptyMemory, "never", { disabled: true }],
  ]

  test.each(cases)("%s", (_, before, action, want) => {
    expect(remember(before, action, now, 4)).toEqual({ ...before, ...want })
  })
})

describe("reminderVariants", () => {
  test("twelve variants with unique ids", () => {
    expect(new Set(reminderVariants.map((v) => v.id)).size).toBe(12)
  })

  test.each(reminderVariants.map((v) => [v.id, v] as const))("variant %i text fits 140 characters", (_, v) => {
    expect(v.text.replace("{device}", "Pixel-ish 6.1″").length).toBeLessThanOrEqual(140)
  })
})

type SharedCase = {
  name: string
  integrations?: "on" | "off"
  achievements?: boolean
  firstRunAt?: number
  support?: { oneTimeAt?: number; subscription: "active" | "inactive" | null }
  busy?: boolean
  milestones?: { variant: number; at: number }[]
  memory?: Partial<Omit<ReminderMemory, "variantShownAt">> & { variantShownAt?: Record<string, number> }
  want: { show: boolean; reason?: string; variant?: number }
}

describe("cases shared with internal/reminders", () => {
  const days = (n: number | undefined) => (n === undefined ? undefined : n * DAY)
  const sharedCases = sharedCasesJson as SharedCase[]
  test.each(sharedCases.map((c) => [c.name, c] as const))("%s", (_, c) => {
    const m = c.memory ?? {}
    const ctx: ReminderContext = {
      ...base,
      now: 100 * DAY,
      firstRunAt: days(c.firstRunAt ?? 0) ?? 0,
      integrations: c.integrations ?? "on",
      achievements: c.achievements ?? true,
      support: c.support
        ? { subscription: c.support.subscription, oneTimeAt: days(c.support.oneTimeAt) }
        : { subscription: null },
      busy: { ...idle, agentRunning: c.busy ?? false },
      milestones: (c.milestones ?? [{ variant: 4, at: 99 }]).map((x) => ({
        variant: x.variant as VariantId,
        at: x.at * DAY,
      })),
      memory: {
        ...emptyMemory,
        ...m,
        lastShownAt: days(m.lastShownAt),
        snoozedUntil: days(m.snoozedUntil),
        variantShownAt: Object.fromEntries(
          Object.entries(m.variantShownAt ?? {}).map(([k, v]) => [k, v * DAY]),
        ) as ReminderMemory["variantShownAt"],
      },
    }
    const d = decideReminder(ctx)
    if (c.want.show) {
      expect(d.show && d.variant.id).toBe(c.want.variant as never)
    } else {
      expect(d).toEqual({ show: false, reason: c.want.reason } as never)
    }
  })
})
