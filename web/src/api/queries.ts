import { useInfiniteQuery, useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useRef, useState } from "react"
import { appendEvent, leaseChanged } from "@/lib/activity"
import { statusPoll, withBackend, type BackendAction } from "@/lib/agent"
import { leasePoll } from "@/lib/lease"
import { api } from "./index"
import type {
  AgentAsk,
  AgentBackendName,
  AgentSettings,
  AgentStatus,
  AgentStreamOptions,
  AgentTaskQuery,
  AgentUpdate,
  AIConfig,
  AIKeyInput,
  CameraSource,
  DevicePatch,
  ActivityEvent,
  AgentControlAction,
  AppAction,
  Device,
  IntegrationsPatch,
  AppBlocks,
  CreateMcpTokenInput,
  McpTokenAccess,
  NewDevice,
  PowerAction,
  ReminderAction,
  TaskFilter,
  TaskNotePatch,
  TaskPatch,
  TrafficMode,
  TrafficQuery,
  TrafficState,
  VariableInput,
  LoginInput,
  LauncherLayout,
  PromptAnswer,
  RunCardInput,
  WidgetKind,
} from "./types"

export const keys = {
  auth: ["auth"] as const,
  me: ["me"] as const,
  server: ["server"] as const,
  host: ["host"] as const,
  devices: ["devices"] as const,
  device: (id: string) => ["devices", id] as const,
  activity: ["activity"] as const,
  skills: ["skills"] as const,
  inbox: ["inbox"] as const,
  storage: ["storage"] as const,
  settings: ["settings"] as const,
  integrations: ["integrations"] as const,
  identity: ["identity"] as const,
  achievements: ["achievements"] as const,
  support: ["support"] as const,
  reminder: ["reminder"] as const,
  mcpTokens: ["mcp-tokens"] as const,
  mcpTokenOptions: ["mcp-token-options"] as const,
  approvals: ["approvals"] as const,
  appBlocks: (id: string) => ["app-blocks", id] as const,
  variables: ["variables"] as const,
  variableRequests: ["variables", "requests"] as const,
  agentControl: (id: string) => ["agent-control", id] as const,
  apps: (id: string) => ["apps", id] as const,
  launcher: (id: string) => ["launcher", id] as const,
  launcherState: (id: string) => ["launcher", id, "state"] as const,
  snapshotCopy: (id: string) => ["snapshot-copy", id] as const,
  widgets: ["widgets"] as const,
  widgetList: (kind?: WidgetKind) => ["widgets", kind ?? "all"] as const,
  prompts: ["prompts"] as const,
  tasks: ["tasks"] as const,
  taskList: (filter: TaskFilter) => ["tasks", "list", filter] as const,
  task: (id: string) => ["tasks", "detail", id] as const,
  taskObservation: (id: string, observation: string) => ["tasks", "observation", id, observation] as const,
  taskCompare: (id: string, a: string, b: string) => ["tasks", "compare", id, a, b] as const,
  schedules: ["schedules"] as const,
  agentInbox: ["agent-inbox"] as const,
  traffic: (id: string) => ["traffic", id] as const,
  push: ["push"] as const,
  pushLocal: ["push", "local"] as const,
  camera: (id: string) => ["camera", id] as const,
  trafficFlows: (id: string, query: TrafficQuery) => ["traffic", id, "flows", query] as const,
  trafficFlow: (id: string, flow: string) => ["traffic", id, "flow", flow] as const,
  ai: ["ai"] as const,
  aiUsage: (month?: string) => ["ai", "usage", month ?? "current"] as const,
  agent: ["agent"] as const,
  agentStatus: ["agent", "status"] as const,
  agentTasks: ["agent", "tasks"] as const,
  agentTaskList: (query: AgentTaskQuery) => ["agent", "tasks", query] as const,
  agentTask: (id: string) => ["agent", "task", id] as const,
}

export const useAuth = () => useQuery({ queryKey: keys.auth, queryFn: () => api.auth() })
export const useMe = () => useQuery({ queryKey: keys.me, queryFn: () => api.me() })
export const useServer = () => useQuery({ queryKey: keys.server, queryFn: () => api.server() })
export const useHost = () => useQuery({ queryKey: keys.host, queryFn: () => api.host(), retry: false })
export const useDevices = (refetchInterval?: (devices: Device[] | undefined) => number | false) =>
  useQuery({
    queryKey: keys.devices,
    queryFn: () => api.devices(),
    refetchInterval: (q) => refetchInterval?.(q.state.data) ?? false,
  })
export const useDevice = (id: string, refetchInterval?: (device: Device | undefined) => number | false) =>
  useQuery({
    queryKey: keys.device(id),
    queryFn: () => api.device(id),
    refetchInterval: (q) => refetchInterval?.(q.state.data) ?? false,
  })
export const useActivity = () => useQuery({ queryKey: keys.activity, queryFn: () => api.activity() })
export const useSkills = () => useQuery({ queryKey: keys.skills, queryFn: () => api.skills() })
export const useInbox = () => useQuery({ queryKey: keys.inbox, queryFn: () => api.inbox() })
export const useStorage = () => useQuery({ queryKey: keys.storage, queryFn: () => api.storage() })
export const useSettings = () => useQuery({ queryKey: keys.settings, queryFn: () => api.settings() })
export const useIntegrations = () => useQuery({ queryKey: keys.integrations, queryFn: () => api.integrations() })
export const useIdentity = () => useQuery({ queryKey: keys.identity, queryFn: () => api.identity() })
export const useAchievements = () => useQuery({ queryKey: keys.achievements, queryFn: () => api.achievements() })
export const useSupport = () => useQuery({ queryKey: keys.support, queryFn: () => api.support() })
export const useReminder = () => useQuery({ queryKey: keys.reminder, queryFn: () => api.reminder(), retry: false })

export const useMcpTokens = () => useQuery({ queryKey: keys.mcpTokens, queryFn: () => api.mcpTokens() })
export const useMcpTokenOptions = () =>
  useQuery({ queryKey: keys.mcpTokenOptions, queryFn: () => api.mcpTokenOptions(), staleTime: Infinity })
export const useApprovals = () =>
  useQuery({ queryKey: keys.approvals, queryFn: () => api.approvals(), refetchInterval: 2_000 })
export const useAppBlocks = (id: string) => useQuery({ queryKey: keys.appBlocks(id), queryFn: () => api.appBlocks(id) })

export function useDecideApproval() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, approve }: { id: string; approve: boolean }) => api.decideApproval(id, approve),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.approvals }),
  })
}

export function useSetAppBlocks(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (blocks: AppBlocks) => api.setAppBlocks(id, blocks),
    onSuccess: (saved) => qc.setQueryData(keys.appBlocks(id), saved),
  })
}

export function useSetMcpTokenAccess() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, access }: { id: string; access: McpTokenAccess }) => api.setMcpTokenAccess(id, access),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.mcpTokens }),
  })
}
export const useVariables = () => useQuery({ queryKey: keys.variables, queryFn: () => api.variables() })
export const useVariableRequests = () =>
  useQuery({ queryKey: keys.variableRequests, queryFn: () => api.variableRequests() })
export const useAgentControl = (id: string) =>
  useQuery({
    queryKey: keys.agentControl(id),
    queryFn: () => api.agentControl(id),
    refetchInterval: (q) => leasePoll(q.state.data),
  })

export const useApps = (id: string, enabled: boolean) =>
  useQuery({ queryKey: keys.apps(id), queryFn: () => api.apps(id), enabled })

export const useWidgets = (kind?: WidgetKind) =>
  useQuery({ queryKey: keys.widgetList(kind), queryFn: () => api.widgets(kind), refetchInterval: 15_000 })

export const usePrompts = () =>
  useQuery({ queryKey: keys.prompts, queryFn: () => api.prompts(), refetchInterval: 3_000 })

export function useRunWidget() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ kind, id, input }: { kind: WidgetKind; id: string; input: RunCardInput }) =>
      api.runWidget(kind, id, input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.prompts })
      setTimeout(() => void qc.invalidateQueries({ queryKey: keys.widgets }), 2_000)
    },
  })
}

export function useDeleteWidget() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ kind, id }: { kind: WidgetKind; id: string }) => api.deleteWidget(kind, id),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.widgets }),
  })
}

export function useAnswerPrompt() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, answer }: { id: string; answer: PromptAnswer }) => api.answerPrompt(id, answer),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.prompts }),
  })
}

export function useAppAction(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ pkg, action }: { pkg: string; action: AppAction }) => api.appAction(id, pkg, action),
    onSuccess: (_, { action }) => {
      if (action === "uninstall") void qc.invalidateQueries({ queryKey: keys.apps(id) })
    },
  })
}

export function useInstallApp(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ file, onProgress }: { file: Blob; onProgress: (fraction: number) => void }) =>
      api.installApp(id, file, onProgress),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.apps(id) })
      void qc.invalidateQueries({ queryKey: keys.launcher(id) })
    },
  })
}

export const useLauncherState = (id: string, enabled: boolean) =>
  useQuery({
    queryKey: keys.launcherState(id),
    queryFn: () => api.launcherState(id),
    enabled,
    refetchInterval: 2_000,
    retry: false,
  })

export const useLauncher = (id: string, enabled: boolean) =>
  useQuery({ queryKey: [...keys.launcher(id), "view"], queryFn: () => api.launcher(id), enabled, retry: false })

export function usePutLauncherLayout(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (layout: LauncherLayout) => api.putLauncherLayout(id, layout),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.launcher(id) }),
  })
}

export type LauncherAction =
  | { kind: "open"; pkg: string }
  | { kind: "close"; task: number }
  | { kind: "uninstall"; pkg: string }

export function useLauncherAction(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (a: LauncherAction) =>
      a.kind === "open"
        ? api.openLauncherApp(id, a.pkg)
        : a.kind === "close"
          ? api.closeLauncherTask(id, a.task)
          : api.appAction(id, a.pkg, "uninstall"),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: keys.launcher(id) })
      void qc.invalidateQueries({ queryKey: keys.apps(id) })
    },
  })
}

export const useTasks = (filter: TaskFilter) =>
  useQuery({ queryKey: keys.taskList(filter), queryFn: () => api.tasks(filter) })
export const useTask = (id: string | undefined) =>
  useQuery({ queryKey: keys.task(id ?? ""), queryFn: () => api.task(id ?? ""), enabled: Boolean(id) })
export const useTaskObservation = (id: string, observation: string | undefined) =>
  useQuery({
    queryKey: keys.taskObservation(id, observation ?? ""),
    queryFn: () => api.taskObservation(id, observation ?? ""),
    enabled: Boolean(observation),
  })
export const useTaskCompare = (id: string, a: string | undefined, b: string | undefined) =>
  useQuery({
    queryKey: keys.taskCompare(id, a ?? "", b ?? ""),
    queryFn: () => api.compareTaskObservations(id, a ?? "", b ?? ""),
    enabled: Boolean(a && b),
  })

function useTasksChanged() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: keys.tasks })
}

export function useCreateTask() {
  const changed = useTasksChanged()
  return useMutation({
    mutationFn: ({ title, goal }: { title: string; goal: string }) => api.createTask(title, goal),
    onSuccess: changed,
  })
}

export function useUpdateTask(id: string) {
  const changed = useTasksChanged()
  return useMutation({ mutationFn: (patch: TaskPatch) => api.updateTask(id, patch), onSuccess: changed })
}

export function useDeleteTask() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.deleteTask(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["tasks", "list"] }),
  })
}

export function useAddTaskNote(id: string) {
  const changed = useTasksChanged()
  return useMutation({
    mutationFn: ({ text, pinned }: { text: string; pinned: boolean }) => api.addTaskNote(id, text, pinned),
    onSuccess: changed,
  })
}

export function useUpdateTaskNote(id: string) {
  const changed = useTasksChanged()
  return useMutation({
    mutationFn: ({ note, ...patch }: TaskNotePatch & { note: string }) => api.updateTaskNote(id, note, patch),
    onSuccess: changed,
  })
}

export function useDeleteTaskNote(id: string) {
  const changed = useTasksChanged()
  return useMutation({ mutationFn: (note: string) => api.deleteTaskNote(id, note), onSuccess: changed })
}

export function useDeleteTaskObservation(id: string) {
  const changed = useTasksChanged()
  return useMutation({
    mutationFn: (observation: string) => api.deleteTaskObservation(id, observation),
    onSuccess: changed,
  })
}

export function usePutVariable() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: VariableInput) => api.putVariable(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.variables }),
  })
}

export function useDeleteVariable() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ name, script }: { name: string; script?: string }) => api.deleteVariable(name, script),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.variables }),
  })
}

export function usePutLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: LoginInput) => api.putLogin(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.variables }),
  })
}

export function useImportLogins() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (csv: string) => api.importLogins(csv),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.variables }),
  })
}

export function useDismissVariableRequest() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.dismissVariableRequest(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.variableRequests }),
  })
}

export function useCreateMcpToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: CreateMcpTokenInput) => api.createMcpToken(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.mcpTokens }),
  })
}

export function useRevokeMcpToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.revokeMcpToken(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.mcpTokens }),
  })
}

export function useRevokeAllMcpTokens() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.revokeAllMcpTokens(),
    onSuccess: () =>
      Promise.all([qc.invalidateQueries({ queryKey: keys.mcpTokens }), qc.invalidateQueries({ queryKey: keys.me })]),
  })
}

export function useDismissMcpTokensReview() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.dismissMcpTokensReview(),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.me }),
  })
}

export function useSetAgentControl(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (action: AgentControlAction) => api.setAgentControl(id, action),
    onSuccess: (state) => qc.setQueryData(keys.agentControl(id), state),
  })
}

export function useDeviceActivity(id: string): ActivityEvent[] {
  const qc = useQueryClient()
  const [events, setEvents] = useState<ActivityEvent[]>([])
  useEffect(
    () =>
      api.watchActivity(
        id,
        (e) => {
          setEvents((list) => appendEvent(list, e))
          if (leaseChanged(e)) void qc.invalidateQueries({ queryKey: keys.agentControl(id) })
        },
        () => void qc.invalidateQueries({ queryKey: keys.agentControl(id) }),
      ),
    [id, qc],
  )
  return events
}

function useDeviceChanged() {
  const qc = useQueryClient()
  return (device: Device) => {
    qc.setQueryData(keys.device(device.id), device)
    void qc.invalidateQueries({ queryKey: keys.devices, exact: true })
    void qc.invalidateQueries({ queryKey: keys.settings })
  }
}

export function usePower() {
  const changed = useDeviceChanged()
  return useMutation({
    mutationFn: ({ id, action }: { id: string; action: PowerAction }) => api.power(id, action),
    onSuccess: changed,
  })
}

export function useCreateDevice() {
  const changed = useDeviceChanged()
  return useMutation({ mutationFn: (spec: NewDevice) => api.createDevice(spec), onSuccess: changed })
}

export function useUpdateDevice() {
  const changed = useDeviceChanged()
  return useMutation({
    mutationFn: ({ id, ...patch }: DevicePatch & { id: string }) => api.updateDevice(id, patch),
    onSuccess: changed,
  })
}

export function useDeleteDevice() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.deleteDevice(id),
    onSuccess: (_, id) => {
      qc.removeQueries({ queryKey: keys.device(id), exact: true })
      void qc.invalidateQueries({ queryKey: keys.devices, exact: true })
      void qc.invalidateQueries({ queryKey: keys.settings })
    },
  })
}

function useDeviceRefetch() {
  const qc = useQueryClient()
  return (id: string) => {
    void qc.invalidateQueries({ queryKey: keys.device(id), exact: true })
    void qc.invalidateQueries({ queryKey: keys.devices, exact: true })
    void qc.invalidateQueries({ queryKey: keys.settings })
  }
}

export const useSnapshotCopying = (id: string) => useIsMutating({ mutationKey: keys.snapshotCopy(id) }) > 0

export function useCreateSnapshot(id: string) {
  const refetch = useDeviceRefetch()
  return useMutation({
    mutationKey: keys.snapshotCopy(id),
    mutationFn: ({ label, sleep }: { label: string; sleep: boolean }) => api.createSnapshot(id, label, sleep),
    onSettled: () => refetch(id),
  })
}

export function useRestoreSnapshot(id: string) {
  const refetch = useDeviceRefetch()
  return useMutation({
    mutationKey: keys.snapshotCopy(id),
    mutationFn: ({ snapshot, sleep }: { snapshot: string; sleep: boolean }) => api.restoreSnapshot(id, snapshot, sleep),
    onSettled: () => refetch(id),
  })
}

export function useCheckSnapshotExport(id: string) {
  return useMutation({ mutationFn: (snapshot: string) => api.checkSnapshotExport(id, snapshot) })
}

export function useImportSnapshot(id: string) {
  const refetch = useDeviceRefetch()
  return useMutation({
    mutationFn: ({ file, label, onProgress }: { file: Blob; label: string; onProgress?: (fraction: number) => void }) =>
      api.importSnapshot(id, file, label, onProgress),
    onSettled: () => refetch(id),
  })
}

export function useDeleteSnapshot(id: string) {
  const refetch = useDeviceRefetch()
  return useMutation({
    mutationFn: (snapshot: string) => api.deleteSnapshot(id, snapshot),
    onSettled: () => refetch(id),
  })
}

export function useUpdateIntegrations() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (patch: IntegrationsPatch) => api.updateIntegrations(patch),
    onSuccess: (value) => {
      qc.setQueryData(keys.integrations, value)
      for (const key of [keys.identity, keys.achievements, keys.support, keys.settings, keys.reminder]) {
        void qc.invalidateQueries({ queryKey: key })
      }
    },
  })
}

export function useReminderAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ action, variant }: { action: ReminderAction; variant?: number }) =>
      api.reminderAction(action, variant),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.reminder }),
  })
}

export function useSignOut() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.signOut(),
    onSuccess: () => qc.clear(),
  })
}

export const useSchedules = () => useQuery({ queryKey: keys.schedules, queryFn: () => api.schedules() })

export function useScheduleAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({
      id,
      rev,
      action,
    }: {
      id: string
      rev: string
      action: "approve" | "pause" | "resume" | "delete"
    }) => {
      if (action === "approve") await api.approveSchedule(id, rev)
      else if (action === "delete") await api.deleteSchedule(id)
      else await api.setScheduleEnabled(id, action === "resume")
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.schedules }),
  })
}

export function useRunScript() {
  return useMutation({
    mutationFn: ({ slug, device }: { slug: string; device?: string }) => api.runScript(slug, device),
  })
}

export const useAgentInbox = () =>
  useQuery({ queryKey: keys.agentInbox, queryFn: () => api.agentInbox(), refetchInterval: 30_000 })

export function useAgentInboxAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (
      input: { action: "read" | "clear"; ids?: string[] } | { action: "mute" | "unmute"; sender: string },
    ) => {
      if ("sender" in input) await api.muteAgentSender(input.sender, input.action === "mute")
      else if (input.action === "read") await api.readAgentNotifications(input.ids)
      else await api.clearAgentNotifications(input.ids)
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.agentInbox }),
  })
}

export function useTraffic(id: string) {
  return useQuery({ queryKey: keys.traffic(id), queryFn: () => api.traffic(id), refetchInterval: 5000 })
}

export function useSetTrafficMode(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (mode: TrafficMode) => api.setTrafficMode(id, mode),
    onSuccess: (state: TrafficState) => qc.setQueryData(keys.traffic(id), state),
  })
}

export function useTrafficCapture(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (open: boolean) => (open ? api.openTrafficCapture(id, 10) : api.closeTrafficCapture(id)),
    onSuccess: (state: TrafficState) => qc.setQueryData(keys.traffic(id), state),
  })
}

export function useTrafficFlows(id: string, query: TrafficQuery, enabled: boolean) {
  return useQuery({
    queryKey: keys.trafficFlows(id, query),
    queryFn: () => api.trafficFlows(id, query),
    enabled,
    refetchInterval: enabled ? 3000 : false,
  })
}

export function useTrafficFlow(id: string, flow: string | undefined) {
  return useQuery({
    queryKey: keys.trafficFlow(id, flow ?? ""),
    queryFn: () => api.trafficFlow(id, flow ?? ""),
    enabled: flow !== undefined,
  })
}

export const useAI = () => useQuery({ queryKey: keys.ai, queryFn: () => api.ai() })
export const useAIUsage = (month?: string) =>
  useQuery({ queryKey: keys.aiUsage(month), queryFn: () => api.aiUsage(month) })

export function usePutAI() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ settings, keys: newKeys }: { settings: AIConfig; keys: AIKeyInput[] }) =>
      api.putAI(settings, newKeys),
    onSuccess: (state) => {
      qc.setQueryData(keys.ai, state)
      void qc.invalidateQueries({ queryKey: keys.variables })
      void qc.invalidateQueries({ queryKey: ["ai", "usage"] })
    },
  })
}

export function useTestAIProvider() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => api.testAIProvider(name),
    onSettled: () => qc.invalidateQueries({ queryKey: ["ai", "usage"] }),
  })
}

export const usePush = () => useQuery({ queryKey: keys.push, queryFn: () => api.push() })
export const useCamera = (id: string, enabled: boolean) =>
  useQuery({ queryKey: keys.camera(id), queryFn: () => api.camera(id), enabled, retry: false })

export function useSetCamera(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { source: CameraSource } | { file: File }) =>
      "file" in input ? api.uploadCamera(id, input.file) : api.setCamera(id, input.source),
    onSuccess: (camera) => qc.setQueryData(keys.camera(id), camera),
  })
}

export const useAgentStatus = () =>
  useQuery({
    queryKey: keys.agentStatus,
    queryFn: () => api.builtinAgent(),
    refetchInterval: (q) => statusPoll(q.state.data),
  })

export function usePutAgent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (settings: AgentSettings) => api.putBuiltinAgent(settings),
    onSuccess: (status) => qc.setQueryData(keys.agentStatus, status),
  })
}

export function useStopAgent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.stopBuiltinAgent(),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.agent }),
  })
}

export function useAgentBackendAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ backend, action, code }: { backend: AgentBackendName; action: BackendAction; code?: string }) => {
      if (action === "install") return api.installAgentBackend(backend)
      if (action === "login") return api.loginAgentBackend(backend)
      if (action === "code") return api.agentBackendCode(backend, code ?? "")
      return api.logoutAgentBackend(backend)
    },
    onSuccess: (backend) => {
      qc.setQueryData<AgentStatus>(keys.agentStatus, (s) => (s ? withBackend(s, backend) : s))
      void qc.invalidateQueries({ queryKey: keys.agentStatus })
    },
  })
}

export const agentPageSize = 20

export function useAgentTasks(query: Omit<AgentTaskQuery, "before" | "limit">) {
  return useInfiniteQuery({
    queryKey: keys.agentTaskList(query),
    queryFn: ({ pageParam }) => api.agentTasks({ ...query, before: pageParam, limit: agentPageSize }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next,
  })
}

export const useAgentTask = (id: string | undefined) =>
  useQuery({ queryKey: keys.agentTask(id ?? ""), queryFn: () => api.agentTask(id ?? ""), enabled: Boolean(id) })

export function useAskAgent() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: AgentAsk) => api.askAgent(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.agentStatus }),
  })
}

export function useCancelAgentTask() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.cancelAgentTask(id),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.agent }),
  })
}

export function useAgentStream(onUpdate: (u: AgentUpdate) => void, options: AgentStreamOptions = {}) {
  const qc = useQueryClient()
  const { task, after } = options
  const handler = useRef(onUpdate)
  const start = useRef(after)
  useEffect(() => {
    handler.current = onUpdate
    start.current = after
  })
  const ready = task === undefined || after !== undefined
  useEffect(() => {
    if (!ready) return
    let timer: ReturnType<typeof setTimeout> | undefined
    const refresh = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        void qc.invalidateQueries({ queryKey: keys.agentStatus })
        void qc.invalidateQueries({ queryKey: keys.agentTasks })
      }, 300)
    }
    const stop = api.watchAgent(
      { task, after: start.current },
      (u) => {
        handler.current(u)
        if (u.task) refresh()
      },
      refresh,
    )
    return () => {
      clearTimeout(timer)
      stop()
    }
  }, [qc, task, ready])
}
