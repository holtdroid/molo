import type {
  AchievementsView,
  AgentAsk,
  AgentBackend,
  AgentBackendName,
  AgentSettings,
  AgentStatus,
  AgentStreamOptions,
  AgentTask,
  AgentTaskDetail,
  AgentTaskList,
  AgentTaskQuery,
  AgentUpdate,
  AIConfig,
  AIKeyInput,
  AIResult,
  AIState,
  AIUsage,
  ActivityEvent,
  AgentControlAction,
  AgentControl,
  AgentInbox,
  AgentNote,
  AppAction,
  LauncherLayout,
  LauncherState,
  LauncherView,
  AppBlocks,
  Approval,
  CameraSource,
  DeviceCamera,
  PushDelivery,
  PushBrowser,
  PushState,
  PushSubscribeInput,
  CreatedMcpToken,
  CreateMcpTokenInput,
  AuthenticationResponseJSON,
  AuthStatus,
  Device,
  DeviceApp,
  DevicePatch,
  DeviceSnapshot,
  GeneratedPhrase,
  HostStats,
  IdentityStatus,
  InboxItem,
  InstalledApp,
  Integrations,
  LastBatch,
  IntegrationsPatch,
  OAuthDecision,
  OAuthParams,
  OAuthRequest,
  McpToken,
  McpTokenAccess,
  McpTokenOptions,
  Me,
  NewDevice,
  PowerAction,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
  ReminderAction,
  Schedule,
  ScriptRun,
  ServerInfo,
  SetupInput,
  Settings,
  Skill,
  StorageInfo,
  SupportView,
  Task,
  TaskComparison,
  TaskDetail,
  TaskFilter,
  TaskNote,
  TaskNotePatch,
  TaskObservation,
  TaskPatch,
  UseIdentityResult,
  Variable,
  VariableInput,
  LoginEntry,
  LoginImport,
  LoginInput,
  TotpCode,
  VariableRequest,
  OwnerPrompt,
  PromptAnswer,
  RunCardInput,
  TaskRun,
  TrafficFlow,
  TrafficFlows,
  TrafficMode,
  TrafficQuery,
  TrafficState,
  WidgetKind,
  WidgetView,
} from "./types"
import type { Milestone, ReminderMemory } from "@/lib/support-card"

export type ReminderInputs = {
  now: number
  firstRunAt: number
  support: { oneTimeAt?: number; subscription: "active" | "inactive" | null }
  milestones: Milestone[]
  memory: ReminderMemory
}

export interface MoloApi {
  auth(): Promise<AuthStatus>
  me(): Promise<Me>
  signInPassword(password: string): Promise<void>
  passkeySignInOptions(): Promise<PublicKeyCredentialRequestOptionsJSON>
  signInPasskey(credential: AuthenticationResponseJSON): Promise<void>
  signOut(): Promise<void>
  setup(input: SetupInput): Promise<void>
  passkeyRegisterOptions(token?: string): Promise<PublicKeyCredentialCreationOptionsJSON>
  registerPasskey(name: string, credential: RegistrationResponseJSON, token?: string): Promise<void>
  deletePasskey(id: string): Promise<void>
  setPassword(password: string): Promise<void>

  server(): Promise<ServerInfo>
  devices(): Promise<Device[]>
  device(id: string): Promise<Device>
  power(id: string, action: PowerAction): Promise<Device>
  createDevice(spec: NewDevice): Promise<Device>
  updateDevice(id: string, patch: DevicePatch): Promise<Device>
  deleteDevice(id: string): Promise<void>
  createSnapshot(deviceId: string, label: string, sleep: boolean): Promise<DeviceSnapshot>
  restoreSnapshot(deviceId: string, snapshotId: string, sleep: boolean): Promise<Device>
  deleteSnapshot(deviceId: string, snapshotId: string): Promise<void>
  checkSnapshotExport(deviceId: string, snapshotId: string): Promise<void>
  snapshotExportUrl(deviceId: string, snapshotId: string): string
  importSnapshot(
    deviceId: string,
    file: Blob,
    label: string,
    onProgress?: (fraction: number) => void,
  ): Promise<DeviceSnapshot>

  apps(deviceId: string): Promise<DeviceApp[]>
  launcherState(deviceId: string): Promise<LauncherState>
  launcher(deviceId: string): Promise<LauncherView>
  putLauncherLayout(deviceId: string, layout: LauncherLayout): Promise<LauncherLayout>
  openLauncherApp(deviceId: string, pkg: string): Promise<void>
  closeLauncherTask(deviceId: string, task: number): Promise<void>
  appAction(deviceId: string, pkg: string, action: AppAction): Promise<void>
  installApp(deviceId: string, file: Blob, onProgress?: (fraction: number) => void): Promise<InstalledApp>
  camera(deviceId: string): Promise<DeviceCamera>
  setCamera(deviceId: string, source: CameraSource): Promise<DeviceCamera>
  uploadCamera(deviceId: string, file: File): Promise<DeviceCamera>

  push(): Promise<PushState>
  subscribePush(input: PushSubscribeInput): Promise<PushBrowser>
  unsubscribePush(id: string): Promise<void>
  testPush(): Promise<PushDelivery>

  mcpTokens(): Promise<McpToken[]>
  mcpTokenOptions(): Promise<McpTokenOptions>
  createMcpToken(input: CreateMcpTokenInput): Promise<CreatedMcpToken>
  setMcpTokenAccess(id: string, access: McpTokenAccess): Promise<McpToken>
  revokeMcpToken(id: string): Promise<void>
  revokeAllMcpTokens(): Promise<number>
  dismissMcpTokensReview(): Promise<void>
  oauthRequest(params: OAuthParams): Promise<OAuthRequest>
  decideOAuth(decision: OAuthDecision): Promise<string>
  variables(): Promise<Variable[]>
  putVariable(input: VariableInput): Promise<Variable>
  deleteVariable(name: string, script?: string): Promise<void>
  tasks(filter: TaskFilter): Promise<Task[]>
  task(id: string): Promise<TaskDetail>
  createTask(title: string, goal: string): Promise<Task>
  updateTask(id: string, patch: TaskPatch): Promise<Task>
  deleteTask(id: string): Promise<void>
  addTaskNote(id: string, text: string, pinned: boolean): Promise<TaskNote>
  updateTaskNote(id: string, noteId: string, patch: TaskNotePatch): Promise<TaskNote>
  deleteTaskNote(id: string, noteId: string): Promise<void>
  taskObservation(id: string, observationId: string): Promise<TaskObservation>
  deleteTaskObservation(id: string, observationId: string): Promise<void>
  compareTaskObservations(id: string, a: string, b: string): Promise<TaskComparison>
  taskObservationImageUrl(id: string, observationId: string): string
  agentControl(deviceId: string): Promise<AgentControl>
  setAgentControl(deviceId: string, action: AgentControlAction): Promise<AgentControl>
  putLogin(input: LoginInput): Promise<Variable>
  revealLogin(name: string, script?: string): Promise<LoginEntry>
  loginCode(name: string, script?: string): Promise<TotpCode>
  importLogins(csv: string): Promise<LoginImport>
  variableRequests(): Promise<VariableRequest[]>
  dismissVariableRequest(id: string): Promise<void>
  widgets(kind?: WidgetKind): Promise<WidgetView[]>
  deleteWidget(kind: WidgetKind, id: string): Promise<void>
  runWidget(kind: WidgetKind, id: string, input: RunCardInput): Promise<TaskRun>
  prompts(): Promise<OwnerPrompt[]>
  answerPrompt(id: string, answer: PromptAnswer): Promise<void>
  approvals(): Promise<Approval[]>
  decideApproval(id: string, approve: boolean): Promise<void>
  appBlocks(deviceId: string): Promise<AppBlocks>
  setAppBlocks(deviceId: string, blocks: AppBlocks): Promise<AppBlocks>
  appIconUrl(pkg: string): string
  schedules(): Promise<Schedule[]>
  approveSchedule(id: string, rev: string): Promise<Schedule>
  setScheduleEnabled(id: string, enabled: boolean): Promise<Schedule>
  deleteSchedule(id: string): Promise<void>
  runScript(slug: string, device?: string): Promise<ScriptRun>
  agentInbox(): Promise<AgentInbox>
  readAgentNotifications(ids?: string[]): Promise<number>
  clearAgentNotifications(ids?: string[]): Promise<number>
  muteAgentSender(sender: string, muted: boolean): Promise<void>
  traffic(deviceId: string): Promise<TrafficState>
  setTrafficMode(deviceId: string, mode: TrafficMode): Promise<TrafficState>
  openTrafficCapture(deviceId: string, minutes?: number): Promise<TrafficState>
  closeTrafficCapture(deviceId: string): Promise<TrafficState>
  trafficFlows(deviceId: string, query: TrafficQuery): Promise<TrafficFlows>
  trafficFlow(deviceId: string, flowId: string): Promise<TrafficFlow>
  ai(): Promise<AIState>
  putAI(settings: AIConfig, keys: AIKeyInput[]): Promise<AIState>
  testAIProvider(name: string): Promise<AIResult>
  aiUsage(month?: string): Promise<AIUsage>
  watchActivity(deviceId: string, onEvent: (event: ActivityEvent) => void, onOpen?: () => void): () => void
  builtinAgent(): Promise<AgentStatus>
  putBuiltinAgent(settings: AgentSettings): Promise<AgentStatus>
  stopBuiltinAgent(): Promise<number>
  agentBackend(name: AgentBackendName): Promise<AgentBackend>
  installAgentBackend(name: AgentBackendName): Promise<AgentBackend>
  loginAgentBackend(name: AgentBackendName): Promise<AgentBackend>
  agentBackendCode(name: AgentBackendName, code: string): Promise<AgentBackend>
  logoutAgentBackend(name: AgentBackendName): Promise<AgentBackend>
  agentTasks(query: AgentTaskQuery): Promise<AgentTaskList>
  agentTask(id: string): Promise<AgentTaskDetail>
  askAgent(input: AgentAsk): Promise<AgentTask>
  cancelAgentTask(id: string): Promise<void>
  watchAgent(options: AgentStreamOptions, onUpdate: (update: AgentUpdate) => void, onOpen?: () => void): () => void

  integrations(): Promise<Integrations>
  updateIntegrations(patch: IntegrationsPatch): Promise<Integrations>
  identity(): Promise<IdentityStatus>
  revealPhrase(): Promise<string[]>
  adoptIdentity(phrase: string, merge: boolean): Promise<UseIdentityResult>
  generateIdentity(): Promise<GeneratedPhrase>

  host(): Promise<HostStats>
  activity(): Promise<AgentNote[]>
  skills(): Promise<Skill[]>
  inbox(): Promise<InboxItem[]>
  storage(): Promise<StorageInfo>
  settings(): Promise<Settings>
  achievements(): Promise<AchievementsView>
  syncAchievements(): Promise<AchievementsView>
  lastBatch(): Promise<LastBatch>
  support(): Promise<SupportView>
  reminder(): Promise<ReminderInputs>
  reminderAction(action: ReminderAction, variant?: number): Promise<void>
}

export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = "ApiError"
    this.status = status
  }
}
