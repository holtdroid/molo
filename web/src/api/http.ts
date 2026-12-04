import createClient from "openapi-fetch"
import { apiMessage, type ErrorBody } from "@/lib/errors"
import type { VariantId } from "@/lib/support-card"
import { ApiError, type MoloApi, type ReminderInputs } from "./api"
import type { pendingPaths } from "./pending"
import { upload } from "./upload"
import type { paths } from "./schema"
import type {
  ActivityEvent,
  AgentStreamOptions,
  AgentUpdate,
  DeviceCamera,
  DeviceSnapshot,
  ErrorModel,
  InstalledApp,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  Reminders,
} from "./types"

type Result<T> = { data?: T; error?: ErrorModel | string; response: Response }

function done({ error, response }: Result<unknown>): void {
  if (error !== undefined || !response.ok) {
    throw new ApiError(response.status, apiMessage(response.status, error))
  }
}

type RequestFetch = (input: Request) => Promise<Response>

export const reachableFetch =
  (inner: RequestFetch = (r) => globalThis.fetch(r)): RequestFetch =>
  async (input) => {
    try {
      return await inner(input)
    } catch (e) {
      if (e instanceof DOMException && e.name === "AbortError") throw e
      throw new ApiError(0, apiMessage(0))
    }
  }

export const exportUrl = (baseUrl: string, deviceId: string, snapshotId: string) =>
  `${baseUrl}/api/v1/devices/${encodeURIComponent(deviceId)}/snapshots/${encodeURIComponent(snapshotId)}/export`

export function importUrl(baseUrl: string, deviceId: string, label: string): string {
  const url = `${baseUrl}/api/v1/devices/${encodeURIComponent(deviceId)}/snapshots/import`
  const l = label.trim()
  return l ? `${url}?${new URLSearchParams({ label: l })}` : url
}

export function cameraUploadUrl(baseUrl: string, deviceId: string, name: string): string {
  const url = `${baseUrl}/api/v1/devices/${encodeURIComponent(deviceId)}/camera/file`
  const n = name.trim().slice(0, 200)
  return n ? `${url}?${new URLSearchParams({ file: n })}` : url
}

function data<T>(result: Result<T>): T {
  done(result)
  return result.data as T
}

export function webAuthnOptions<T>(options: unknown): T {
  if (typeof options === "object" && options !== null && "publicKey" in options) return options.publicKey as T
  return options as T
}

export function reminderInputs(r: Reminders): ReminderInputs {
  return {
    now: r.now,
    firstRunAt: r.firstRunAt,
    support: { oneTimeAt: r.support.oneTimeAt, subscription: r.support.subscription },
    milestones: r.milestones.map((m) => ({ variant: m.variant as VariantId, at: m.at, device: m.device })),
    memory: {
      lastShownAt: r.memory.lastShownAt,
      lastVariant: r.memory.lastVariant as VariantId | undefined,
      declines: r.memory.declines,
      snoozedUntil: r.memory.snoozedUntil,
      disabled: r.memory.disabled,
      variantShownAt: r.memory.variantShownAt,
    },
  }
}

const id = (value: string) => ({ params: { path: { id: value } } })
const snapshot = (deviceId: string, snapshotId: string) => ({
  params: { path: { id: deviceId, snapshot: snapshotId } },
})
const app = (deviceId: string, pkg: string) => ({ params: { path: { id: deviceId, package: pkg } } })
const note = (taskId: string, noteId: string) => ({ params: { path: { id: taskId, note: noteId } } })
const observation = (taskId: string, observationId: string) => ({
  params: { path: { id: taskId, observation: observationId } },
})

type EventSourceLike = {
  readyState: number
  close(): void
  addEventListener(type: string, listener: (e: MessageEvent<string>) => void): void
}

export function watchEvents(
  url: string,
  onEvent: (e: ActivityEvent) => void,
  onOpen?: () => void,
  open: (url: string) => EventSourceLike = (u) => new EventSource(u),
  retryMs = 1000,
): () => void {
  let last = 0
  let delay = retryMs
  let stopped = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let source: EventSourceLike
  const connect = () => {
    const s = open(last ? `${url}?since=${last}` : url)
    source = s
    s.addEventListener("open", () => {
      delay = retryMs
      onOpen?.()
    })
    s.addEventListener("activity", (m) => {
      const e = JSON.parse(m.data) as ActivityEvent
      last = Math.max(last, e.id)
      onEvent(e)
    })
    s.addEventListener("error", () => {
      if (stopped || s.readyState !== 2) return
      timer = setTimeout(connect, delay)
      delay = Math.min(delay * 2, 30_000)
    })
  }
  connect()
  return () => {
    stopped = true
    clearTimeout(timer)
    source.close()
  }
}

export function agentStreamUrl(baseUrl: string, options: AgentStreamOptions): string {
  const url = `${baseUrl}/api/v1/agent/stream`
  if (!options.task) return url
  const q = new URLSearchParams({ task: options.task })
  if (options.after) q.set("after", String(options.after))
  return `${url}?${q}`
}

export function watchAgentStream(
  baseUrl: string,
  options: AgentStreamOptions,
  onUpdate: (u: AgentUpdate) => void,
  onOpen?: () => void,
  open: (url: string) => EventSourceLike = (u) => new EventSource(u),
  retryMs = 1000,
): () => void {
  let after = options.after ?? 0
  let delay = retryMs
  let stopped = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let source: EventSourceLike
  const connect = () => {
    const s = open(agentStreamUrl(baseUrl, { task: options.task, after }))
    source = s
    s.addEventListener("open", () => {
      delay = retryMs
      onOpen?.()
    })
    s.addEventListener("update", (m) => {
      const u = JSON.parse(m.data) as AgentUpdate
      if (options.task && u.event?.task === options.task) after = Math.max(after, u.event.seq)
      onUpdate(u)
    })
    s.addEventListener("error", () => {
      if (stopped || s.readyState !== 2) return
      timer = setTimeout(connect, delay)
      delay = Math.min(delay * 2, 30_000)
    })
  }
  connect()
  return () => {
    stopped = true
    clearTimeout(timer)
    source.close()
  }
}

export function createHttpApi(baseUrl = ""): MoloApi {
  const fetch = reachableFetch()
  const c = createClient<paths>({ baseUrl, credentials: "same-origin", fetch })
  const p = createClient<pendingPaths>({ baseUrl, credentials: "same-origin", fetch })

  return {
    auth: async () => data(await c.GET("/api/v1/auth")),
    me: async () => data(await c.GET("/api/v1/me")),
    signInPassword: async (password) => done(await c.POST("/api/v1/auth/login", { body: { password } })),
    passkeySignInOptions: async () =>
      webAuthnOptions<PublicKeyCredentialRequestOptionsJSON>(
        data(await c.POST("/api/v1/auth/passkey/login/begin")).options,
      ),
    signInPasskey: async (credential) =>
      done(await c.POST("/api/v1/auth/passkey/login/finish", { body: { credential } })),
    signOut: async () => done(await c.POST("/api/v1/auth/logout")),
    setup: async (input) => done(await c.POST("/api/v1/auth/setup", { body: input })),
    passkeyRegisterOptions: async (token) =>
      webAuthnOptions<PublicKeyCredentialCreationOptionsJSON>(
        data(await c.POST("/api/v1/auth/passkey/register/begin", { body: { token } })).options,
      ),
    registerPasskey: async (name, credential, token) =>
      done(await c.POST("/api/v1/auth/passkey/register/finish", { body: { name, credential, token } })),
    deletePasskey: async (passkeyId) => done(await c.DELETE("/api/v1/auth/passkeys/{id}", id(passkeyId))),
    setPassword: async (password) => done(await c.PUT("/api/v1/auth/password", { body: { password } })),

    server: async () => data(await c.GET("/api/v1/server")),
    devices: async () => data(await c.GET("/api/v1/devices")) ?? [],
    device: async (deviceId) => data(await c.GET("/api/v1/devices/{id}", id(deviceId))),
    settings: async () => data(await c.GET("/api/v1/settings")),
    createDevice: async (spec) => data(await c.POST("/api/v1/devices", { body: spec })),
    updateDevice: async (deviceId, patch) =>
      data(await c.PATCH("/api/v1/devices/{id}", { ...id(deviceId), body: patch })),
    deleteDevice: async (deviceId) => done(await c.DELETE("/api/v1/devices/{id}", id(deviceId))),
    createSnapshot: async (deviceId, label, sleep) =>
      data(await c.POST("/api/v1/devices/{id}/snapshots", { ...id(deviceId), body: { label, sleep } })),
    restoreSnapshot: async (deviceId, snapshotId, sleep) =>
      data(
        await c.POST("/api/v1/devices/{id}/snapshots/{snapshot}/restore", {
          ...snapshot(deviceId, snapshotId),
          body: { sleep },
        }),
      ),
    deleteSnapshot: async (deviceId, snapshotId) =>
      done(await c.DELETE("/api/v1/devices/{id}/snapshots/{snapshot}", snapshot(deviceId, snapshotId))),
    checkSnapshotExport: async (deviceId, snapshotId) => {
      const response = await reachableFetch()(
        new Request(exportUrl(baseUrl, deviceId, snapshotId), { method: "HEAD", credentials: "include" }),
      )
      if (!response.ok) throw new ApiError(response.status, apiMessage(response.status))
    },
    snapshotExportUrl: (deviceId, snapshotId) => exportUrl(baseUrl, deviceId, snapshotId),
    importSnapshot: (deviceId, file, label, onProgress) =>
      upload<DeviceSnapshot>(importUrl(baseUrl, deviceId, label), file, onProgress),
    power: async (deviceId, action) =>
      data(
        action === "wake"
          ? await c.POST("/api/v1/devices/{id}/wake", id(deviceId))
          : await c.POST("/api/v1/devices/{id}/sleep", id(deviceId)),
      ),

    apps: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/apps", id(deviceId))) ?? [],
    launcherState: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/home/state", id(deviceId))),
    launcher: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/home", id(deviceId))),
    putLauncherLayout: async (deviceId, layout) =>
      data(await c.PUT("/api/v1/devices/{id}/home/layout", { ...id(deviceId), body: layout })),
    openLauncherApp: async (deviceId, pkg) =>
      done(await c.POST("/api/v1/devices/{id}/home/apps/{package}/open", app(deviceId, pkg))),
    closeLauncherTask: async (deviceId, task) =>
      done(await c.POST("/api/v1/devices/{id}/home/tasks/{task}/close", { params: { path: { id: deviceId, task } } })),
    appAction: async (deviceId, pkg, action) =>
      done(
        action === "launch"
          ? await c.POST("/api/v1/devices/{id}/apps/{package}/launch", app(deviceId, pkg))
          : action === "stop"
            ? await c.POST("/api/v1/devices/{id}/apps/{package}/stop", app(deviceId, pkg))
            : await c.DELETE("/api/v1/devices/{id}/apps/{package}", app(deviceId, pkg)),
      ),
    installApp: (deviceId, file, onProgress) =>
      upload<InstalledApp>(`${baseUrl}/api/v1/devices/${encodeURIComponent(deviceId)}/apps`, file, onProgress),
    camera: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/camera", id(deviceId))),
    setCamera: async (deviceId, source) =>
      data(await c.PUT("/api/v1/devices/{id}/camera", { ...id(deviceId), body: { source } })),
    uploadCamera: async (deviceId, file) => {
      const response = await reachableFetch()(
        new Request(cameraUploadUrl(baseUrl, deviceId, file.name), {
          method: "PUT",
          credentials: "include",
          headers: { "Content-Type": file.type || "application/octet-stream" },
          body: file,
        }),
      )
      const body: unknown = await response.json().catch(() => undefined)
      if (!response.ok) throw new ApiError(response.status, apiMessage(response.status, body as ErrorBody | undefined))
      return body as DeviceCamera
    },

    push: async () => data(await c.GET("/api/v1/push")),
    subscribePush: async (input) => data(await c.POST("/api/v1/push/subscriptions", { body: input })),
    unsubscribePush: async (subscriptionId) =>
      done(await c.DELETE("/api/v1/push/subscriptions/{id}", id(subscriptionId))),
    testPush: async () => data(await c.POST("/api/v1/push/test")),

    mcpTokens: async () => data(await c.GET("/api/v1/mcp/tokens")) ?? [],
    mcpTokenOptions: async () => data(await c.GET("/api/v1/mcp/token-options")),
    createMcpToken: async (input) => data(await c.POST("/api/v1/mcp/tokens", { body: input })),
    setMcpTokenAccess: async (tokenId, access) =>
      data(await c.PUT("/api/v1/mcp/tokens/{id}/access", { ...id(tokenId), body: access })),
    revokeMcpToken: async (tokenId) => done(await c.DELETE("/api/v1/mcp/tokens/{id}", id(tokenId))),
    revokeAllMcpTokens: async () => data(await c.POST("/api/v1/mcp/tokens/revoke-all")).revoked,
    dismissMcpTokensReview: async () => done(await c.DELETE("/api/v1/mcp/tokens/review")),
    oauthRequest: async (params) => data(await c.GET("/api/v1/oauth/authorize", { params: { query: params } })),
    decideOAuth: async (decision) => data(await c.POST("/api/v1/oauth/authorize", { body: decision })).redirect,
    variables: async () => data(await c.GET("/api/v1/variables")) ?? [],
    putVariable: async ({ name, kind, value, script }) =>
      data(await c.PUT("/api/v1/variables/{name}", { params: { path: { name } }, body: { kind, value, script } })),
    deleteVariable: async (name, script) =>
      done(await c.DELETE("/api/v1/variables/{name}", { params: { path: { name }, query: script ? { script } : {} } })),
    tasks: async (filter) =>
      data(await c.GET("/api/v1/tasks", { params: { query: filter === "active" ? {} : { status: filter } } })) ?? [],
    task: async (taskId) => data(await c.GET("/api/v1/tasks/{id}", id(taskId))),
    createTask: async (title, goal) => data(await c.POST("/api/v1/tasks", { body: { title, goal } })),
    updateTask: async (taskId, patch) => data(await c.PATCH("/api/v1/tasks/{id}", { ...id(taskId), body: patch })),
    deleteTask: async (taskId) => done(await c.DELETE("/api/v1/tasks/{id}", id(taskId))),
    addTaskNote: async (taskId, text, pinned) =>
      data(await c.POST("/api/v1/tasks/{id}/notes", { ...id(taskId), body: { text, pinned } })),
    updateTaskNote: async (taskId, noteId, patch) =>
      data(await c.PATCH("/api/v1/tasks/{id}/notes/{note}", { ...note(taskId, noteId), body: patch })),
    deleteTaskNote: async (taskId, noteId) =>
      done(await c.DELETE("/api/v1/tasks/{id}/notes/{note}", note(taskId, noteId))),
    taskObservation: async (taskId, observationId) =>
      data(await c.GET("/api/v1/tasks/{id}/observations/{observation}", observation(taskId, observationId))),
    deleteTaskObservation: async (taskId, observationId) =>
      done(await c.DELETE("/api/v1/tasks/{id}/observations/{observation}", observation(taskId, observationId))),
    compareTaskObservations: async (taskId, a, b) =>
      data(await c.GET("/api/v1/tasks/{id}/compare", { params: { path: { id: taskId }, query: { a, b } } })),
    taskObservationImageUrl: (taskId, observationId) =>
      `${baseUrl}/api/v1/tasks/${encodeURIComponent(taskId)}/observations/${encodeURIComponent(observationId)}/image`,
    agentControl: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/agent-control", id(deviceId))),
    putLogin: async ({ name, ...body }) =>
      data(await c.PUT("/api/v1/logins/{name}", { params: { path: { name } }, body })),
    revealLogin: async (name, script) =>
      data(
        await c.POST("/api/v1/logins/{name}/reveal", { params: { path: { name }, query: script ? { script } : {} } }),
      ),
    loginCode: async (name, script) =>
      data(await c.GET("/api/v1/logins/{name}/totp", { params: { path: { name }, query: script ? { script } : {} } })),
    importLogins: async (csv) => data(await c.POST("/api/v1/logins/import", { body: { csv } })),
    variableRequests: async () => data(await c.GET("/api/v1/variables/requests")) ?? [],
    dismissVariableRequest: async (requestId) =>
      done(await c.DELETE("/api/v1/variables/requests/{id}", { params: { path: { id: requestId } } })),
    schedules: async () => data(await c.GET("/api/v1/schedules")) ?? [],
    traffic: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/traffic", id(deviceId))),
    setTrafficMode: async (deviceId, mode) =>
      data(await c.PUT("/api/v1/devices/{id}/traffic", { ...id(deviceId), body: { mode } })),
    openTrafficCapture: async (deviceId, minutes) =>
      data(await c.POST("/api/v1/devices/{id}/traffic/capture", { ...id(deviceId), body: minutes ? { minutes } : {} })),
    closeTrafficCapture: async (deviceId) => data(await c.DELETE("/api/v1/devices/{id}/traffic/capture", id(deviceId))),
    trafficFlows: async (deviceId, query) =>
      data(await c.GET("/api/v1/devices/{id}/traffic/flows", { params: { path: { id: deviceId }, query } })),
    ai: async () => data(await c.GET("/api/v1/ai")),
    putAI: async (settings, keys) =>
      data(await c.PUT("/api/v1/ai", { body: { settings, keys: keys.length > 0 ? keys : undefined } })),
    testAIProvider: async (name) =>
      data(await c.POST("/api/v1/ai/providers/{name}/test", { params: { path: { name } } })),
    aiUsage: async (month) => data(await c.GET("/api/v1/ai/usage", { params: { query: { month } } })),
    trafficFlow: async (deviceId, flowId) =>
      data(
        await c.GET("/api/v1/devices/{id}/traffic/flows/{flow}", { params: { path: { id: deviceId, flow: flowId } } }),
      ),
    approveSchedule: async (scheduleId, rev) =>
      data(await c.POST("/api/v1/schedules/{id}/approve", { ...id(scheduleId), body: { rev } })),
    setScheduleEnabled: async (scheduleId, enabled) =>
      data(await c.PATCH("/api/v1/schedules/{id}", { ...id(scheduleId), body: { enabled } })),
    deleteSchedule: async (scheduleId) => done(await c.DELETE("/api/v1/schedules/{id}", id(scheduleId))),
    runScript: async (slug, device) =>
      data(await c.POST("/api/v1/scripts/{slug}/runs", { params: { path: { slug } }, body: { device } })),
    agentInbox: async () => data(await c.GET("/api/v1/agent-notifications")),
    readAgentNotifications: async (ids) =>
      data(await c.POST("/api/v1/agent-notifications/read", { body: { ids } })).changed,
    clearAgentNotifications: async (ids) =>
      data(await c.POST("/api/v1/agent-notifications/clear", { body: { ids } })).changed,
    muteAgentSender: async (sender, muted) =>
      done(
        muted
          ? await c.PUT("/api/v1/agent-notifications/mutes/{sender}", { params: { path: { sender } } })
          : await c.DELETE("/api/v1/agent-notifications/mutes/{sender}", { params: { path: { sender } } }),
      ),
    setAgentControl: async (deviceId, action) =>
      data(await c.POST("/api/v1/devices/{id}/agent-control", { ...id(deviceId), body: { action } })),
    widgets: async (kind) => data(await c.GET("/api/v1/widgets", { params: { query: kind ? { kind } : {} } })) ?? [],
    deleteWidget: async (kind, widgetId) =>
      done(await c.DELETE("/api/v1/widgets/{kind}/{id}", { params: { path: { kind, id: widgetId } } })),
    runWidget: async (kind, widgetId, input) =>
      data(await c.POST("/api/v1/widgets/{kind}/{id}/run", { params: { path: { kind, id: widgetId } }, body: input })),
    prompts: async () => data(await c.GET("/api/v1/prompts")) ?? [],
    answerPrompt: async (promptId, answer) =>
      done(await c.POST("/api/v1/prompts/{id}", { ...id(promptId), body: answer })),
    approvals: async () => data(await c.GET("/api/v1/approvals")) ?? [],
    decideApproval: async (approvalId, approve) =>
      done(await c.POST("/api/v1/approvals/{id}", { ...id(approvalId), body: { approve } })),
    appBlocks: async (deviceId) => data(await c.GET("/api/v1/devices/{id}/app-blocks", id(deviceId))),
    setAppBlocks: async (deviceId, blocks) =>
      data(await c.PUT("/api/v1/devices/{id}/app-blocks", { ...id(deviceId), body: blocks })),
    appIconUrl: (pkg) => `${baseUrl}/api/v1/icons/app/${encodeURIComponent(pkg)}`,
    watchActivity: (deviceId, onEvent, onOpen) =>
      watchEvents(`${baseUrl}/api/v1/devices/${encodeURIComponent(deviceId)}/activity`, onEvent, onOpen),
    builtinAgent: async () => data(await c.GET("/api/v1/agent")),
    putBuiltinAgent: async (settings) => data(await c.PUT("/api/v1/agent", { body: { settings } })),
    stopBuiltinAgent: async () => data(await c.POST("/api/v1/agent/stop")).canceled,
    agentBackend: async (backend) =>
      data(await c.GET("/api/v1/agent/backends/{backend}", { params: { path: { backend } } })),
    installAgentBackend: async (backend) =>
      data(await c.POST("/api/v1/agent/backends/{backend}/install", { params: { path: { backend } } })),
    loginAgentBackend: async (backend) =>
      data(await c.POST("/api/v1/agent/backends/{backend}/login", { params: { path: { backend } } })),
    agentBackendCode: async (backend, code) =>
      data(
        await c.POST("/api/v1/agent/backends/{backend}/login/code", { params: { path: { backend } }, body: { code } }),
      ),
    logoutAgentBackend: async (backend) =>
      data(await c.DELETE("/api/v1/agent/backends/{backend}/login", { params: { path: { backend } } })),
    agentTasks: async (query) => {
      const list = data(await c.GET("/api/v1/agent/tasks", { params: { query } }))
      return { ...list, tasks: list.tasks ?? [] }
    },
    agentTask: async (taskId) => {
      const d = data(await c.GET("/api/v1/agent/tasks/{id}", id(taskId)))
      return { ...d, events: d.events ?? [] }
    },
    askAgent: async (input) => data(await c.POST("/api/v1/agent/tasks", { body: input })),
    cancelAgentTask: async (taskId) => done(await c.DELETE("/api/v1/agent/tasks/{id}", id(taskId))),
    watchAgent: (options, onUpdate, onOpen) => watchAgentStream(baseUrl, options, onUpdate, onOpen),

    integrations: async () => data(await c.GET("/api/v1/integrations")),
    updateIntegrations: async (patch) => data(await c.PUT("/api/v1/integrations", { body: patch })),
    identity: async () => data(await c.GET("/api/v1/identity")),
    revealPhrase: async () => data(await c.POST("/api/v1/identity/reveal")).phrase.split(/\s+/),
    adoptIdentity: async (phrase, merge) => data(await c.POST("/api/v1/identity/use", { body: { phrase, merge } })),
    generateIdentity: async () => data(await c.POST("/api/v1/identity/generate")),

    host: async () => data(await p.GET("/api/v1/host")),
    activity: async () => data(await p.GET("/api/v1/activity")),
    skills: async () => data(await p.GET("/api/v1/skills")),
    inbox: async () => data(await p.GET("/api/v1/inbox")),
    storage: async () => data(await p.GET("/api/v1/storage")),
    achievements: async () => data(await c.GET("/api/v1/achievements")),
    syncAchievements: async () => data(await c.POST("/api/v1/achievements/sync")),
    lastBatch: async () => data(await c.GET("/api/v1/achievements/last-batch")),
    support: async () => data(await c.GET("/api/v1/support")),
    reminder: async () => reminderInputs(data(await c.GET("/api/v1/reminders"))),
    reminderAction: async (action, variant) =>
      done(await c.POST("/api/v1/reminders/actions", { body: { action, variant } })),
  }
}
