import type { ReminderAction } from "@/api/types"

export type Role = "admin" | "user"

export type VariantId = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12

export type MascotPose = "wave" | "tired" | "proud" | "cheer" | "heart" | "cake"

export type ReminderVariant = {
  id: VariantId
  theme: "push" | "devices" | "agent" | "general"
  trigger: string
  title: string
  text: string
  primary: string
  pose: MascotPose
}

export const reminderVariants: readonly ReminderVariant[] = [
  {
    id: 1,
    theme: "push",
    trigger: "1,000 Pings Delivered",
    title: "1,000 pings delivered!",
    text: "Molo carried 1,000 notifications to your pocket and earned an achievement. Tiny drop, big job.",
    primary: "Treat Molo",
    pose: "proud",
  },
  {
    id: 2,
    theme: "push",
    trigger: "Ten Thousand. Phew!",
    title: "Ten thousand. Phew!",
    text: "10,000 notifications forwarded, every one encrypted. Molo's little arms are tired (｡•́︿•̀｡) Push stays free, always.",
    primary: "Say thanks",
    pose: "tired",
  },
  {
    id: 3,
    theme: "push",
    trigger: "Always on Time",
    title: "Always on time",
    text: "A whole month of notifications, every single day. Everything stays free. Want to say thanks anyway?",
    primary: "Say thanks",
    pose: "wave",
  },
  {
    id: 4,
    theme: "devices",
    trigger: "A Little Herd",
    title: "A little herd!",
    text: "Three devices on your server now. Molo is so proud of you UwU Every device stays free, however many you add.",
    primary: "Support Molo",
    pose: "proud",
  },
  {
    id: 5,
    theme: "devices",
    trigger: "Big Dairy Energy",
    title: "Big dairy energy",
    text: "Ten devices! That's a real farm. Molo is built by one human, and support keeps it going.",
    primary: "Support Molo",
    pose: "cheer",
  },
  {
    id: 6,
    theme: "devices",
    trigger: "Awake for 30 Days",
    title: "Awake for 30 days",
    text: '"{device}" has been up for 30 days straight. Molo kept an eye on it the whole time (◕‿◕) Fancy buying it a snack?',
    primary: "Treat Molo",
    pose: "wave",
  },
  {
    id: 7,
    theme: "agent",
    trigger: "Skills on Autopilot",
    title: "Skills on autopilot",
    text: "Your skills ran 25 times without you lifting a finger. If that saved you time, a thank-you helps.",
    primary: "Say thanks",
    pose: "cheer",
  },
  {
    id: 8,
    theme: "agent",
    trigger: "Agent's Best Friend",
    title: "Agent's best friend",
    text: "Your AI agents spent 10 hours on Molo devices. Molo cheered quietly from the corner.",
    primary: "Support Molo",
    pose: "cheer",
  },
  {
    id: 9,
    theme: "general",
    trigger: "30 days with Molo",
    title: "One month together",
    text: "It's been a month! Molo hopes your devices feel at home. Everything stays free. Like it? Buy Molo a glass.",
    primary: "Buy a glass",
    pose: "heart",
  },
  {
    id: 10,
    theme: "general",
    trigger: "Happy Molo-versary",
    title: "Happy Molo-versary!",
    text: "One year of remote devices on your own server (ﾉ◕ヮ◕)ﾉ Molo baked a tiny cake. Want to share a slice with the author?",
    primary: "Share a slice",
    pose: "cake",
  },
  {
    id: 11,
    theme: "general",
    trigger: "100 screen visits",
    title: "100 visits",
    text: "You've opened your devices 100 times. Molo waves hello every single time. Help an indie project stay independent?",
    primary: "Support Molo",
    pose: "wave",
  },
  {
    id: 12,
    theme: "general",
    trigger: "First visit after a server update",
    title: "Fresh from the farm",
    text: "A new Molo version just landed, made by one person and a lot of milk. If it's useful to you, support helps the next one.",
    primary: "Support Molo",
    pose: "heart",
  },
]

export const ANNIVERSARY: VariantId = 10
export const UPDATE_NOTICE: VariantId = 12

const DAY = 24 * 60 * 60 * 1000

export const GRACE_DAYS = 14
export const SNOOZE_DAYS = 90
export const SUPPORT_QUIET_DAYS = 365
export const UPDATE_NOTICE_DAYS = 60
export const DECLINES_BEFORE_ANNIVERSARY_ONLY = 3

const BACKOFF_DAYS = [30, 60, 120, 180] as const

export function intervalDays(declines: number): number {
  const step = Math.min(Math.max(0, Math.floor(declines)), BACKOFF_DAYS.length - 1)
  return BACKOFF_DAYS[step] ?? 180
}

export type ReminderMemory = {
  lastShownAt?: number
  lastVariant?: VariantId
  declines: number
  snoozedUntil?: number
  disabled: boolean
  variantShownAt: Partial<Record<VariantId, number>>
}

export const emptyMemory: ReminderMemory = { declines: 0, disabled: false, variantShownAt: {} }

export type Milestone = { variant: VariantId; at: number; device?: string }

export type ReminderPage = "devices" | "inbox" | "other"

export type ReminderBusy = {
  streaming: boolean
  agentRunning: boolean
  skillRunning: boolean
  formDirty: boolean
  onboarding: boolean
  error: boolean
}

export const idle: ReminderBusy = {
  streaming: false,
  agentRunning: false,
  skillRunning: false,
  formDirty: false,
  onboarding: false,
  error: false,
}

export type ReminderContext = {
  now: number
  firstRunAt: number
  role: Role
  integrations: "on" | "off"
  achievements: boolean
  support: { oneTimeAt?: number; subscription: "active" | "inactive" | null }
  page: ReminderPage
  busy: ReminderBusy
  milestones: readonly Milestone[]
  memory: ReminderMemory
}

export type ReminderBlock =
  | "integrations-off"
  | "achievements-off"
  | "not-admin"
  | "disabled"
  | "supporter"
  | "grace-period"
  | "snoozed"
  | "cooldown"
  | "page"
  | "busy"
  | "no-milestone"

export type ReminderCard = { variant: ReminderVariant; milestone: Milestone; text: string }

export type ReminderDecision = ({ show: true } & ReminderCard) | { show: false; reason: ReminderBlock }

function isSupporter(support: ReminderContext["support"], now: number): boolean {
  if (support.subscription === "active") return true
  return support.oneTimeAt !== undefined && now - support.oneTimeAt < SUPPORT_QUIET_DAYS * DAY
}

function eligible(m: Milestone, memory: ReminderMemory, now: number): boolean {
  if (m.variant === memory.lastVariant) return false
  if (memory.declines >= DECLINES_BEFORE_ANNIVERSARY_ONLY && m.variant !== ANNIVERSARY) return false
  if (m.variant === UPDATE_NOTICE) {
    const last = memory.variantShownAt[UPDATE_NOTICE]
    if (last !== undefined && now - last < UPDATE_NOTICE_DAYS * DAY) return false
  }
  return true
}

export function variantById(id: VariantId): ReminderVariant {
  const v = reminderVariants.find((x) => x.id === id)
  if (!v) throw new Error(`unknown reminder variant ${id}`)
  return v
}

export function cardText(variant: ReminderVariant, milestone: Milestone): string {
  return variant.text.replace("{device}", milestone.device ?? "Your device")
}

export function decideReminder(ctx: ReminderContext): ReminderDecision {
  const { now, memory } = ctx
  if (ctx.integrations === "off") return { show: false, reason: "integrations-off" }
  if (!ctx.achievements) return { show: false, reason: "achievements-off" }
  if (ctx.role !== "admin") return { show: false, reason: "not-admin" }
  if (memory.disabled) return { show: false, reason: "disabled" }
  if (isSupporter(ctx.support, now)) return { show: false, reason: "supporter" }
  if (now - ctx.firstRunAt < GRACE_DAYS * DAY) return { show: false, reason: "grace-period" }
  if (memory.snoozedUntil !== undefined && now < memory.snoozedUntil) return { show: false, reason: "snoozed" }
  if (memory.lastShownAt !== undefined && now - memory.lastShownAt < intervalDays(memory.declines) * DAY) {
    return { show: false, reason: "cooldown" }
  }
  if (ctx.page === "other") return { show: false, reason: "page" }
  if (Object.values(ctx.busy).some(Boolean)) return { show: false, reason: "busy" }
  const next = ctx.milestones
    .filter((m) => m.at <= now)
    .toSorted((a, b) => a.at - b.at)
    .find((m) => eligible(m, memory, now))
  if (!next) return { show: false, reason: "no-milestone" }
  const variant = variantById(next.variant)
  return { show: true, variant, milestone: next, text: cardText(variant, next) }
}

export function remember(
  memory: ReminderMemory,
  action: ReminderAction,
  now: number,
  variant?: VariantId,
): ReminderMemory {
  switch (action) {
    case "shown":
      return {
        ...memory,
        lastShownAt: now,
        lastVariant: variant ?? memory.lastVariant,
        variantShownAt: variant ? { ...memory.variantShownAt, [variant]: now } : memory.variantShownAt,
      }
    case "primary":
      return { ...memory, declines: 0 }
    case "not-now":
    case "close":
      return { ...memory, declines: memory.declines + 1 }
    case "snooze":
      return { ...memory, snoozedUntil: now + SNOOZE_DAYS * DAY }
    case "never":
      return { ...memory, disabled: true }
  }
}
