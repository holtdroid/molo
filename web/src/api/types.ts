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
export type McpToken = Schemas["Token"]
export type McpPreset = McpToken["preset"]
export type CreatedMcpToken = Schemas["CreatedToken"]
export type McpCapability = McpToken["capabilities"][number]
export type CreateMcpTokenInput = Omit<Schemas["CreateTokenInput"], "$schema">
export type McpTokenAccess = Omit<Schemas["TokenAccessInput"], "$schema">
export type McpTokenOptions = Schemas["TokenOptions"]
export type Approval = Schemas["Approval"]
export type AppBlocks = Omit<Schemas["Blocklist"], "$schema">
export type AppBlockCategory = AppBlocks["categories"][number]
export type OAuthParams = Schemas["AuthorizeParams"]
export type OAuthRequest = Schemas["OAuthRequest"]
export type OAuthDecision = Omit<Schemas["OAuthDecision"], "$schema">
export type Variable = Schemas["Variable"]
export type VariableKind = Variable["kind"]
export type VariableInput = { name: string; kind: Exclude<VariableKind, "login">; value: string; script?: string }
export type AgentControl = Schemas["AgentControl"]
export type AgentControlState = AgentControl["state"]
export type DeviceLease = Schemas["DeviceLease"]
export type LeaseHolder = Schemas["Holder"]
export type LoginEntry = Schemas["Login"]
export type LoginMeta = Schemas["LoginMeta"]
export type LoginInput = Schemas["PutLoginInput"] & { name: string }
export type LoginImport = Schemas["ImportResult"]
export type TotpCode = Schemas["TOTPCode"]
export type VariableRequest = Schemas["ValueRequest"]
export type AgentControlAction = Schemas["AgentControlInput"]["action"]
export type ActivityEvent = Schemas["Event"]
export type DeviceApp = Schemas["App"]
export type InstalledApp = Schemas["InstalledApp"]
export type AppAction = "launch" | "stop" | "uninstall"
export type LauncherState = Schemas["LauncherState"]
export type LauncherTask = Schemas["LauncherTask"]
export type LauncherView = Schemas["LauncherView"]
export type LauncherGroup = Schemas["LauncherGroup"]
export type LauncherApp = Schemas["LauncherApp"]
export type LauncherLayout = Omit<Schemas["LauncherLayout"], "$schema">
export type LauncherSection = Schemas["LauncherSection"]
export type Task = Schemas["Task"]
export type TaskStatus = Task["status"]
export type TaskFilter = TaskStatus | "active" | "all"
export type TaskDetail = Schemas["TaskDetail"]
export type TaskNote = Schemas["Note"]
export type TaskObservation = Schemas["Observation"]
export type TaskComparison = Schemas["Comparison"]
export type TaskRun = Schemas["Run"]
export type TaskPatch = { title?: string; goal?: string; status?: TaskStatus }
export type TaskNotePatch = { text?: string; pinned?: boolean }
export type Schedule = Schemas["Schedule"]
export type ScheduleState = Schedule["state"]
export type AgentInbox = Schemas["AgentInbox"]
export type AgentNotification = Schemas["AgentNotification"]
export type AgentAction = Schemas["AgentAction"]
export type NotifyLevel = AgentNotification["level"]
export type ScriptRun = Schemas["Run"]
export type TrafficState = Schemas["TrafficState"]
export type TrafficMode = TrafficState["mode"]
export type TrafficWindow = Schemas["Window"]
export type TrafficFlows = Schemas["TrafficFlows"]
export type TrafficFlow = Schemas["DevToolsRequest"]
export type TrafficQuery = { since?: number; contains?: string; status?: string; limit?: number }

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

export type DeviceSnapshot = Schemas["Snapshot"]

export type Settings = Schemas["Settings"]
export type DeviceInfo = Schemas["Info"]
export type NewDevice = Schemas["Spec"]
export type DevicePatch = Omit<Schemas["UpdateDeviceRequest"], "$schema">

export type IntegrationsPatch = Schemas["SetIntegrationsRequest"]

export type Achievement = Schemas["Achievement"]
export type AchievementCategory = Achievement["category"]
export type AchievementsView = Schemas["AchievementsView"]
export type AchievementsState = AchievementsView["state"]
export type LastBatch = Schemas["LastBatch"]

export type SupportView = Schemas["SupportView"]
export type SupportMode = SupportView["mode"]
export type SupportStatus = Schemas["SupportStatus"]

export type Reminders = Schemas["Reminders"]
export type ReminderAction = Schemas["ReminderActionInputBody"]["action"]

export type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
}
export type WidgetView = Schemas["WidgetView"]
export type WidgetKind = WidgetView["kind"]
export type CodeAsset = Schemas["CodeAsset"]
export type OwnerPrompt = Schemas["Prompt"]
export type PromptAnswer = Omit<Schemas["PromptAnswer"], "$schema">
export type RunCardInput = Omit<Schemas["RunCardInput"], "$schema">
export type AIConfig = Schemas["Config"]
export type AIProvider = Schemas["Provider"]
export type AIProviderKind = AIProvider["kind"]
export type AILimit = Schemas["Limit"]
export type AIScriptLimit = Schemas["ScriptLimit"]
export type AIState = Schemas["AIState"]
export type AIKeyInput = Schemas["AIKeyInput"]
export type AIResult = Schemas["Result"]
export type AIUsage = Schemas["Usage"]
export type PushState = Schemas["PushState"]
export type PushBrowser = Schemas["Browser"]
export type PushDelivery = Schemas["Delivery"]
export type PushSubscribeInput = Omit<Schemas["PushSubscribeInput"], "$schema">
export type DeviceCamera = Schemas["Camera"]
export type CameraSource = Schemas["CameraSourceInput"]["source"]
export type AgentStatus = Schemas["AgentStatus"]
export type AgentSettings = Schemas["AgentSettings"]
export type AgentBackendName = AgentSettings["backend"]
export type AgentBackend = Schemas["Backend"]
export type AgentSignIn = Schemas["SignIn"]
export type AgentContainer = Schemas["ContainerState"]
export type AgentLimits = Schemas["AgentLimits"]
export type AgentHost = Schemas["AgentHost"]
export type AgentUsage = Schemas["AgentUsage"]
export type AgentTask = Schemas["AgentTask"]
export type AgentTaskStatus = AgentTask["status"]
export type AgentTaskDetail = Schemas["AgentTaskDetail"]
export type AgentTaskList = Schemas["AgentTaskList"]
export type AgentEvent = Schemas["AgentEvent"]
export type AgentUpdate = Schemas["AgentUpdate"]
export type AgentTaskQuery = { q?: string; status?: AgentTaskStatus; before?: string; limit?: number }
export type AgentAsk = { prompt: string; device?: string; followUp?: string }
export type AgentStreamOptions = { task?: string; after?: number }
