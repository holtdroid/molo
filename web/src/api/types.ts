import type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
} from "@simplewebauthn/browser"
import type { components } from "./schema"

type Schemas = components["schemas"]

export type AuthStatus = Schemas["AuthStatus"]
export type Me = Schemas["Me"]
export type Passkey = Schemas["Passkey"]
export type ServerInfo = Schemas["ServerInfo"]
export type IdentityStatus = Schemas["Status"]
export type IdentityMode = IdentityStatus["mode"]
export type UseIdentityResult = Schemas["UseResult"]
export type GeneratedPhrase = Schemas["GeneratedPhrase"]
export type Integrations = Schemas["State"]
export type ServerDevice = Schemas["Device"]
export type DeviceMode = ServerDevice["mode"]
export type DeviceState = ServerDevice["state"]
export type ErrorModel = Schemas["ErrorModel"]

export type SetupInput = { token: string; password: string }

export type HostStats = {
  plan: string
  arch: string
  cpu: { used: number; total: number }
  ramGb: { used: number; total: number }
  diskGb: { free: number; total: number }
  uptimeSeconds: number
  healthy: boolean
  roomForDevices: number
}

export type DeviceForm = "phone" | "tablet"

export type AgentNote = {
  at: string
  agent: string
  device: string
  note: string
  action: string
}

export type AgentRun = {
  agent: string
  skill?: string
  startedAt: string
  step: number
  steps?: number
  status: "running" | "paused"
  notes: AgentNote[]
}

export type DeviceExtras = {
  server?: string
  image?: string
  form?: DeviceForm
  streaming?: boolean
  unread?: number
  ramGb?: number
  screen?: { width: number; height: number }
  lastUsedAt?: string
  agent?: AgentRun
}

export type Device = ServerDevice & DeviceExtras

export type PowerAction = "wake" | "sleep"

export type CapabilityUse = { name: string; required: boolean; risky: boolean }

export type SkillRunStatus = "ok" | "partial" | "failed" | "dry"

export type SkillRun = {
  at: string
  trigger: string
  status: SkillRunStatus
  tookSeconds: number
}

export type SkillParam = {
  name: string
  label: string
  type: "number" | "text" | "device"
  value: string
  hint: string
}

export type Skill = {
  id: string
  name: string
  version: number
  trigger: string
  author: string
  editedAt: string
  file: string
  source: string
  capabilities: CapabilityUse[]
  params: SkillParam[]
  lastRun?: SkillRun & { summary: string }
  output?: { title: string; at: string; items: string[]; barcode?: string }
  runs: SkillRun[]
  note?: string
}

export type InboxItem = {
  id: string
  device: string
  app: string
  title: string
  body: string
  at: string
  unread: boolean
}

export type Snapshot = {
  id: string
  device: string
  name: string
  at: string
  sizeGb: number
  pinned: boolean
  kind: "daily" | "weekly" | "manual"
}

export type StorageInfo = {
  diskGb: { free: number; total: number }
  reserveGb: number
  devices: { id: string; name: string; usedGb: number; totalGb: number }[]
  snapshots: Snapshot[]
}

export type McpToken = {
  id: string
  name: string
  hint: string
  devices: string
  lastUsed: string
  scopes: { name: string; risky: boolean }[]
}

export type NotificationTarget = { id: string; name: string; channel: string }

export type Settings = {
  server: string
  devices: number
  version: string
  mcpUrl: string
  agentActive: boolean
  tokens: McpToken[]
  approvals: { payments: boolean; messages: boolean; installs: boolean }
  notifications: NotificationTarget[]
  relay?: string
  retention: { daily: number; weekly: number; reserveGb: number; backup: string; lastUpload?: string }
}

export type IntegrationsPatch = Schemas["SetIntegrationsRequest"]

export type AchievementCategory =
  | "getting-started"
  | "devices"
  | "uptime"
  | "notifications"
  | "agents"
  | "snapshots"
  | "developer"
  | "community"
  | "hidden"

export type Achievement = {
  id: string
  category: AchievementCategory
  title: string
  description: string
  rarity: number
  hidden: boolean
  unlockedAt?: string
  progress?: { label: string; current: number; target: number }
}

export type AchievementsState = "on" | "paused" | "off" | "needs-persistence"

export type AchievementsView = {
  state: AchievementsState
  id?: string
  total: number
  unlocked: number
  lastSyncedAt?: string
  servers: number
  thisWeek: number
  rarest?: { title: string; rarity: number }
  closest?: { title: string; left: string }
  moloSays?: string
  categories: { id: AchievementCategory | "all"; label: string; count: number }[]
  recent: Achievement[]
  items: Achievement[]
}

export type SupportMode = "full" | "abstract"

export type SupportStatus = {
  oneTimeAt?: string
  subscription: "active" | "inactive" | null
  months: number
}

export type SupportView = {
  mode: SupportMode
  reason?: "integrations-off" | "achievements-paused" | "hub-unreachable"
  id?: string
  siteUrl: string
  sponsorsUrl: string
  tips: number[]
  monthly: number[]
  status?: SupportStatus
}

export type ReminderAction = "shown" | "primary" | "not-now" | "close" | "snooze" | "never"

export type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
}
