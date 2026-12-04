import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { AgentBackend, AgentEvent, AgentHost, AgentSettings, AgentStatus, AgentTask, AgentUpdate } from "./types"

type BuiltinAgentApi = Pick<
  MoloApi,
  | "builtinAgent"
  | "putBuiltinAgent"
  | "stopBuiltinAgent"
  | "agentBackend"
  | "installAgentBackend"
  | "loginAgentBackend"
  | "agentBackendCode"
  | "logoutAgentBackend"
  | "agentTasks"
  | "agentTask"
  | "askAgent"
  | "cancelAgentTask"
  | "watchAgent"
>

const later = (ms: number, fn: () => void) => void setTimeout(fn, ms)

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

const minutesAgo = (m: number, from = Date.now()) => new Date(from - m * 60_000).toISOString()

export const fixtureAgentSettings: AgentSettings = {
  enabled: true,
  backend: "claude",
  scriptsAi: "provider",
  capabilities: ["screen", "input", "studio.read", "notify"],
  devices: ["pixel-ish"],
  egress: ["api.greenleaf.example.dev"],
  maxTurns: 30,
  timeoutSec: 300,
  budget: { server: { tasks: 300, minutes: 600, usd: 0 }, script: { tasks: 100, minutes: 120, usd: 0 } },
}

const backendHosts: Record<string, string[]> = {
  claude: ["anthropic.com", "claude.ai", "claude.com"],
  codex: ["openai.com", "chatgpt.com"],
  agy: ["googleapis.com", "accounts.google.com", "antigravity.google"],
  fake: [],
}

function task(t: Partial<AgentTask> & Pick<AgentTask, "id" | "title" | "prompt">): AgentTask {
  return {
    kind: "task",
    mode: "act",
    backend: "claude",
    status: "ok",
    requestedBy: "script",
    requester: "greenleaf-digest",
    capabilities: ["screen", "input", "studio.read", "notify"],
    inputTokens: 0,
    outputTokens: 0,
    turns: 0,
    durationMs: 0,
    hosts: [],
    createdAt: minutesAgo(60),
    ...t,
  }
}

export const runningTaskId = "at_7d1c2e90a4b3"

export function fixtureAgentEvents(id: string, now = Date.now()): AgentEvent[] {
  const at = (s: number) => new Date(now - (60 - s) * 1000).toISOString()
  const list: Omit<AgentEvent, "task" | "seq">[] = [
    { at: at(0), type: "init", text: "claude-opus-5-5" },
    { at: at(2), type: "text", text: "I'll open Greenleaf Market and look at the Offers tab." },
    {
      at: at(3),
      type: "tool_call",
      tool: "molo_do",
      toolId: "tu_1",
      args: { device: "pixel-ish", steps: [{ launch: "greenleaf.market" }], note: "Opening Greenleaf Market" },
    },
    { at: at(6), type: "tool_result", tool: "molo_do", toolId: "tu_1", text: "launched greenleaf.market · 1 step ok" },
    {
      at: at(7),
      type: "tool_call",
      tool: "molo_look",
      toolId: "tu_2",
      args: { device: "pixel-ish", want: ["tree"] },
    },
    {
      at: at(9),
      type: "tool_result",
      tool: "molo_look",
      toolId: "tu_2",
      text: '<untrusted source="screen">\nOffers (7) · Double points on dairy · 2 for 1 on bread · Activate all\n</untrusted>',
    },
    { at: at(10), type: "log", text: "egress: api.greenleaf.example.dev allowed" },
    { at: at(11), type: "text", text: "Found 7 promotions. Activating them one by one." },
    {
      at: at(12),
      type: "tool_call",
      tool: "molo_do",
      toolId: "tu_3",
      args: { device: "pixel-ish", steps: [{ tap: 'text="Activate all"' }] },
    },
    {
      at: at(14),
      type: "tool_result",
      tool: "molo_do",
      toolId: "tu_3",
      text: 'tap failed: no element matches text="Activate all"',
      isError: true,
    },
    { at: at(15), type: "error", text: "tracker.example.dev denied by the egress proxy" },
  ]
  return list.map((e, i) => ({ ...e, task: id, seq: i + 1 }))
}

export function fixtureAgentTasks(now = Date.now()): AgentTask[] {
  return [
    task({
      id: runningTaskId,
      title: "Check Greenleaf offers",
      prompt: "Open Greenleaf Market on the device, activate every weekly promotion and report which need a code.",
      context:
        '<untrusted source="script">\n{"store":"greenleaf-0142","last":"6 of 7 activated","coupon":"***"}\n</untrusted>',
      status: "running",
      device: "pixel-ish",
      run: "r_4e1f09a2b3c4",
      script: "greenleaf-digest",
      model: "claude-opus-5-5",
      turns: 4,
      inputTokens: 18_420,
      outputTokens: 1_210,
      durationMs: 60_000,
      token: "t5",
      createdAt: minutesAgo(2, now),
      startedAt: minutesAgo(1, now),
      hosts: [
        { host: "api.anthropic.com", allowed: true, count: 9, last: minutesAgo(0.2, now), task: runningTaskId },
        { host: "api.greenleaf.example.dev", allowed: true, count: 2, last: minutesAgo(0.5, now), task: runningTaskId },
        { host: "tracker.example.dev", allowed: false, count: 1, last: minutesAgo(0.3, now), task: runningTaskId },
      ],
    }),
    task({
      id: "at_51aa0c7e12f9",
      title: "Classify parcel messages",
      prompt: "Sort these delivery messages into arrived, delayed and needs action.",
      kind: "ask",
      mode: "answer",
      status: "queued",
      position: 1,
      requestedBy: "schedule",
      requester: "parcel-classify · every 30 min",
      script: "parcel-classify",
      capabilities: [],
      createdAt: minutesAgo(1, now),
      schema: {
        type: "object",
        properties: { arrived: { type: "array" }, delayed: { type: "array" }, action: { type: "array" } },
      },
    }),
    task({
      id: "at_0b3e88d1c6a2",
      title: "What changed in Chatterly settings?",
      prompt: "Look at Chatterly's privacy screen and tell me what changed since last week.",
      kind: "owner",
      status: "queued",
      position: 2,
      requestedBy: "owner",
      requester: "owner",
      device: "tablet",
      createdAt: minutesAgo(0.5, now),
    }),
    task({
      id: "at_9f20d4b7a133",
      title: "Summarize Notewise inbox",
      prompt: "Summarize today's notes.",
      kind: "ask",
      mode: "answer",
      status: "ok",
      answer: "Three notes today: groceries for Saturday, a reminder to renew the parking permit, and a draft reply.",
      model: "claude-opus-5-5",
      turns: 1,
      inputTokens: 2_100,
      outputTokens: 180,
      durationMs: 6_400,
      costUsd: 0.012,
      capabilities: [],
      createdAt: minutesAgo(40, now),
      startedAt: minutesAgo(40, now),
      finishedAt: minutesAgo(39.9, now),
    }),
    task({
      id: "at_33cc9a01e7d5",
      title: "Parcelo: track order 4411",
      prompt: "Open Parcelo and read the status of order 4411.",
      status: "failed",
      code: "agent_turns",
      error: "agent_turns: the task used all 30 turns",
      device: "pixel-ish",
      model: "claude-opus-5-5",
      turns: 30,
      inputTokens: 96_300,
      outputTokens: 4_020,
      durationMs: 248_000,
      costUsd: 0.52,
      createdAt: minutesAgo(180, now),
      startedAt: minutesAgo(180, now),
      finishedAt: minutesAgo(176, now),
      requester: "parcel-track",
      script: "parcel-track",
    }),
    task({
      id: "at_c0ffee12ab34",
      title: "Read the loyalty barcode",
      prompt: "Open the Greenleaf loyalty card and read the barcode.",
      status: "timeout",
      code: "agent_timeout",
      error: "agent_timeout: the task ran for 300 s",
      device: "pixel-ish",
      turns: 12,
      durationMs: 300_000,
      createdAt: minutesAgo(600, now),
      finishedAt: minutesAgo(595, now),
      requestedBy: "schedule",
      requester: "greenleaf-weekly",
    }),
    task({
      id: "at_ab12cd34ef56",
      title: "Translate Test Shop release notes",
      prompt: "Translate the release notes to German.",
      kind: "ask",
      mode: "answer",
      status: "canceled",
      backend: "codex",
      requestedBy: "owner",
      requester: "owner",
      capabilities: [],
      createdAt: minutesAgo(1440, now),
      finishedAt: minutesAgo(1439, now),
    }),
    task({
      id: "at_7788aa99bb00",
      title: "Extract promo codes",
      prompt: "Extract the promo codes from these messages.",
      kind: "ask",
      mode: "answer",
      status: "ok",
      structured: { codes: ["DAIRY2X", "BREAD21"] },
      schema: { type: "object", properties: { codes: { type: "array", items: { type: "string" } } } },
      model: "claude-opus-5-5",
      turns: 1,
      inputTokens: 1_480,
      outputTokens: 60,
      durationMs: 4_100,
      capabilities: [],
      createdAt: minutesAgo(2000, now),
      finishedAt: minutesAgo(1999.9, now),
    }),
  ]
}

function backends(now = Date.now()): AgentBackend[] {
  const checkedAt = new Date(now).toISOString()
  return [
    {
      name: "claude",
      installed: true,
      version: "2.4.1",
      loggedIn: true,
      account: "owner@example.dev",
      method: "subscription",
      expiresAt: new Date(now + 21 * 86_400_000).toISOString(),
      checkedAt,
    },
    { name: "codex", installed: true, version: "0.98.0", loggedIn: false, checkedAt },
    { name: "agy", installed: false, experimental: true, checkedAt },
  ]
}

export function fixtureAgentStatus(now = Date.now()): AgentStatus {
  const tasks = fixtureAgentTasks(now)
  return {
    settings: fixtureAgentSettings,
    mode: "provider",
    backends: ["claude", "codex", "agy"],
    container: {
      exists: true,
      running: true,
      status: "running",
      image: "ghcr.io/holtdroid/molo-agent:0.9.4",
      memoryMb: 412,
      startedAt: minutesAgo(90, now),
    },
    daemon: { version: "0.9.4", backends: backends(now), proxy: "molo-egress:3128" },
    proxy: true,
    allowlist: [...backendHosts.claude!, "api.greenleaf.example.dev"],
    hosts: tasks[0]!.hosts,
    installing: [],
    signingIn: [],
    queue: 2,
    running: tasks[0],
    usage: { month: "2026-12", tasks: 42, minutes: 96.5, turns: 311, costUsd: 3.84 },
  }
}

const answers = [
  "Greenleaf Market has 7 promotions this week; 6 are active and one needs a coupon code.",
  "Tablet 11″ is asleep; wake it to look at its screen.",
]

export function createFixtureBuiltinAgent(): BuiltinAgentApi {
  let settings = structuredClone(fixtureAgentSettings)
  let list = fixtureAgentTasks()
  const events = new Map<string, AgentEvent[]>([[runningTaskId, fixtureAgentEvents(runningTaskId)]])
  let bs = backends()
  let installing: string[] = []
  let recent = false
  let containerOn = true
  let hosts: AgentHost[] = list[0]!.hosts
  const subs = new Set<(u: AgentUpdate) => void>()
  const emit = (u: AgentUpdate) => subs.forEach((fn) => fn(u))

  const find = (id: string) => {
    const t = list.find((x) => x.id === id)
    if (!t) throw new ApiError(404, "agent: no such task")
    return t
  }
  const put = (t: AgentTask) => {
    list = list.map((x) => (x.id === t.id ? t : x))
    emit({ task: t })
  }
  const event = (id: string, e: Omit<AgentEvent, "task" | "seq" | "at">) => {
    const prev = events.get(id) ?? []
    const ev: AgentEvent = { ...e, task: id, seq: prev.length + 1, at: new Date().toISOString() }
    events.set(id, [...prev, ev])
    emit({ event: ev })
  }
  const queued = () => list.filter((t) => t.status === "queued")
  const backend = (name: string) => {
    const b = bs.find((x) => x.name === name)
    if (!b) throw new ApiError(422, `agent: unknown backend ${name}`)
    return b
  }
  const setBackend = (b: AgentBackend) => {
    bs = bs.map((x) => (x.name === b.name ? b : x))
    return structuredClone(b)
  }
  const status = (): AgentStatus => {
    const base = fixtureAgentStatus()
    const running = list.find((t) => t.status === "running")
    const on = settings.enabled && containerOn
    return {
      ...base,
      settings: structuredClone(settings),
      container: on ? base.container : { exists: true, running: false, status: "exited", exitCode: 0 },
      daemon: on ? { ...base.daemon!, backends: structuredClone(bs) } : undefined,
      daemonError: on ? undefined : "agent: the container is off",
      allowlist: [...(backendHosts[settings.backend] ?? []), ...settings.egress],
      hosts,
      installing,
      signingIn: [],
      queue: queued().length,
      running,
    }
  }
  const finishAsk = (t: AgentTask) => {
    const words = t.device
      ? `I looked at ${t.device} and ${answers[0]!.charAt(0).toLowerCase()}${answers[0]!.slice(1)}`
      : (answers[list.length % answers.length] ?? "")
    put({ ...t, status: "running", position: undefined, startedAt: new Date().toISOString() })
    event(t.id, { type: "init", text: "claude-opus-5-5" })
    if (t.device) {
      later(500, () => event(t.id, { type: "text", text: "Let me look at the screen first." }))
      later(800, () =>
        event(t.id, {
          type: "tool_call",
          tool: "molo_look",
          toolId: `${t.id}-1`,
          args: { device: t.device, want: ["tree"] },
        }),
      )
      later(1300, () =>
        event(t.id, {
          type: "tool_result",
          tool: "molo_look",
          toolId: `${t.id}-1`,
          text: '<untrusted source="screen">\nOffers (7) · Activate all\n</untrusted>',
        }),
      )
    }
    later(t.device ? 1800 : 700, () => {
      const cur = find(t.id)
      if (cur.status !== "running") return
      event(t.id, { type: "text", text: words })
      event(t.id, { type: "result", text: words })
      put({
        ...cur,
        status: "ok",
        answer: words,
        model: "claude-opus-5-5",
        turns: t.device ? 2 : 1,
        inputTokens: 1_900,
        outputTokens: 120,
        durationMs: t.device ? 1_800 : 700,
        costUsd: 0.009,
        finishedAt: new Date().toISOString(),
      })
    })
  }

  return {
    async builtinAgent() {
      await delay()
      return status()
    },
    async putBuiltinAgent(next) {
      await delay()
      const newHost = next.egress.some((h) => !settings.egress.includes(h))
      const sensitive =
        (next.enabled && !settings.enabled) ||
        newHost ||
        (next.apiKeySecret !== settings.apiKeySecret && Boolean(next.apiKeySecret))
      if (sensitive && !recent) {
        recent = true
        throw new ApiError(403, "owner: sign in again to do this")
      }
      if (next.capabilities.length === 0)
        throw new ApiError(422, "agent: invalid settings: the agent needs at least one capability")
      const bad = next.egress.find((h) => !/^(\*\.)?([a-z0-9-]+\.)+[a-z]{2,63}$/.test(h))
      if (bad) throw new ApiError(422, `agent: invalid settings: egress host "${bad}" is not a domain name`)
      if (next.enabled && !settings.enabled) containerOn = true
      settings = structuredClone(next)
      hosts = hosts.map((h) => (next.egress.includes(h.host) ? { ...h, allowed: true } : h))
      return status()
    },
    async stopBuiltinAgent() {
      await delay()
      const active = list.filter((t) => t.status === "queued" || t.status === "running")
      for (const t of active)
        put({ ...t, status: "canceled", position: undefined, finishedAt: new Date().toISOString() })
      settings = { ...settings, enabled: false }
      containerOn = false
      return active.length
    },
    async agentBackend(name) {
      await delay()
      return structuredClone(backend(name))
    },
    async installAgentBackend(name) {
      await delay()
      if (!containerOn || !settings.enabled) throw new ApiError(409, "agent: the container is off")
      const b = backend(name)
      installing = [...installing, name]
      later(1500, () => {
        installing = installing.filter((x) => x !== name)
        setBackend({ ...backend(name), installed: true, installing: false, version: b.version ?? "1.0.0" })
      })
      return setBackend({ ...b, installing: true })
    },
    async loginAgentBackend(name) {
      await delay()
      const b = backend(name)
      if (!b.installed) throw new ApiError(409, `agent: ${name} is not installed`)
      const startedAt = new Date().toISOString()
      const expiresAt = new Date(Date.now() + 10 * 60_000).toISOString()
      const login =
        name === "codex"
          ? {
              url: "https://auth.example.dev/codex/device",
              userCode: "WXYZ-1234",
              needsCode: false,
              startedAt,
              expiresAt,
            }
          : { url: `https://auth.example.dev/${name}/oauth?code=true`, needsCode: true, startedAt, expiresAt }
      if (name === "codex")
        later(4000, () =>
          setBackend({
            ...backend(name),
            loggedIn: true,
            account: "owner@example.dev",
            method: "subscription",
            login: { ...login, done: true },
          }),
        )
      return setBackend({ ...b, login })
    },
    async agentBackendCode(name, code) {
      await delay(300)
      const b = backend(name)
      if (!b.login) throw new ApiError(409, "agent_login: no sign-in is waiting for a code")
      if (code.trim().length < 6) throw new ApiError(422, "agent_login: the code was not accepted")
      return setBackend({
        ...b,
        loggedIn: true,
        account: "owner@example.dev",
        method: "subscription",
        expiresAt: new Date(Date.now() + 30 * 86_400_000).toISOString(),
        login: { ...b.login, done: true },
      })
    },
    async logoutAgentBackend(name) {
      await delay()
      const b = backend(name)
      return setBackend({
        ...b,
        loggedIn: false,
        account: undefined,
        method: undefined,
        expiresAt: undefined,
        login: undefined,
      })
    },
    async agentTasks({ q, status: st, before, limit = 20 }) {
      await delay()
      const needle = q?.trim().toLowerCase() ?? ""
      let all = list.toSorted((a, b) => b.createdAt.localeCompare(a.createdAt))
      if (needle)
        all = all.filter((t) =>
          [t.title, t.prompt, t.answer ?? "", t.error ?? ""].some((s) => s.toLowerCase().includes(needle)),
        )
      if (st) all = all.filter((t) => t.status === st)
      const start = before ? all.findIndex((t) => t.id === before) + 1 : 0
      const page = all.slice(start, start + limit)
      const next = start + limit < all.length ? page[page.length - 1]?.id : undefined
      return { tasks: structuredClone(page), ...(next ? { next } : {}) }
    },
    async agentTask(id) {
      await delay()
      return { task: structuredClone(find(id)), events: structuredClone(events.get(id) ?? []) }
    },
    async askAgent({ prompt, device, followUp }) {
      await delay()
      if (!prompt.trim()) throw new ApiError(422, "agent: the prompt is empty")
      if (!settings.enabled) throw new ApiError(409, "agent: the built-in agent is off")
      const t = task({
        id: `at_${Math.random().toString(16).slice(2, 14).padEnd(12, "0")}`,
        title: prompt.trim().slice(0, 60),
        prompt: prompt.trim(),
        kind: "owner",
        mode: device ? "act" : "answer",
        status: "queued",
        position: queued().length + 1,
        requestedBy: "owner",
        requester: "owner",
        device,
        capabilities: device ? settings.capabilities : [],
        createdAt: new Date().toISOString(),
        ...(followUp ? { context: `follow-up to ${followUp}` } : {}),
      })
      list = [t, ...list]
      emit({ task: t })
      later(600, () => {
        const cur = find(t.id)
        if (cur.status === "queued") finishAsk(cur)
      })
      return structuredClone(t)
    },
    async cancelAgentTask(id) {
      await delay()
      const t = find(id)
      if (t.status !== "queued" && t.status !== "running") throw new ApiError(409, "agent: the task already ended")
      put({ ...t, status: "canceled", position: undefined, finishedAt: new Date().toISOString() })
    },
    watchAgent(options, onUpdate, onOpen) {
      subs.add(onUpdate)
      const local: ReturnType<typeof setTimeout>[] = []
      local.push(
        setTimeout(() => {
          onOpen?.()
          if (options.task) {
            const t = list.find((x) => x.id === options.task)
            if (t) onUpdate({ task: structuredClone(t) })
            for (const e of events.get(options.task) ?? []) if (e.seq > (options.after ?? 0)) onUpdate({ event: e })
          }
        }, 50),
      )
      return () => {
        subs.delete(onUpdate)
        local.forEach(clearTimeout)
      }
    },
  }
}
