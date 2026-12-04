import { describe, expect, test } from "bun:test"
import {
  fixtureAgentEvents,
  fixtureAgentSettings,
  fixtureAgentStatus,
  fixtureAgentTasks,
} from "@/api/fixture-builtin-agent"
import type { AgentBackend, AgentEvent, AgentTask } from "@/api/types"
import {
  applyUpdate,
  chatBusy,
  chatReducer,
  containerView,
  emptyChat,
  emptyLive,
  followUpId,
  formatMs,
  hostProblem,
  lastSeq,
  limitsText,
  mergeEvents,
  parseCount,
  parseUsd,
  prettyJson,
  replyText,
  requesterLabel,
  signInState,
  sortHosts,
  statusPoll,
  taskMeta,
  timeline,
  untilText,
  untrustedBody,
  usageLine,
  withBackend,
  withHost,
  withLive,
} from "./agent"

const now = Date.parse("2026-12-04T12:00:00Z")
const tasks = fixtureAgentTasks(now)
const base = tasks[3] as AgentTask
const ev = (seq: number, e: Partial<AgentEvent> = {}): AgentEvent => ({
  task: "t1",
  seq,
  at: "2026-12-04T12:00:00Z",
  type: "text",
  text: `step ${seq}`,
  ...e,
})

describe("labels", () => {
  test.each([
    [{ requestedBy: "owner", requester: "owner" }, "You"],
    [{ requestedBy: "script", requester: "greenleaf-digest" }, "Script greenleaf-digest"],
    [
      { requestedBy: "schedule", requester: "parcel-classify · every 30 min" },
      "Schedule parcel-classify · every 30 min",
    ],
    [{ requestedBy: "script", requester: "", script: "s1" }, "Script s1"],
  ] as const)("requester %o", (t, want) => {
    expect(requesterLabel(t)).toBe(want)
  })

  test.each([
    [0, "0 s"],
    [400, "0.4 s"],
    [6_400, "6 s"],
    [248_000, "4 m 08 s"],
  ])("formatMs %d", (ms, want) => {
    expect(formatMs(ms)).toBe(want)
  })

  test("task meta skips what is unknown", () => {
    expect(taskMeta({ ...base, turns: 0, durationMs: 0, costUsd: undefined })).toBe("Claude Code")
    expect(taskMeta(base)).toBe("Claude Code · 1 turn · 6 s · $0.01")
  })

  test("usage", () => {
    expect(usageLine({ month: "2026-12", tasks: 1, minutes: 2.04, turns: 3 })).toBe("1 task · 2 min")
    expect(usageLine({ month: "2026-12", tasks: 42, minutes: 96.5, turns: 311, costUsd: 3.84 })).toBe(
      "42 tasks · 96.5 min · $3.84",
    )
  })

  test("limits", () => {
    expect(limitsText({ tasks: 0, minutes: 0, usd: 0 })).toBe("No limit")
    expect(limitsText({ tasks: 300, minutes: 600, usd: 5 })).toBe("300 tasks · 600 min · $5.00 a month")
  })

  test.each([
    [undefined, undefined],
    ["2026-12-04T11:00:00Z", "expired"],
    ["2026-12-04T12:20:00Z", "expires in 20 min"],
    ["2026-12-04T17:00:00Z", "expires in 5 h"],
    ["2026-12-25T12:00:00Z", "expires in 21 days"],
  ])("until %s", (iso, want) => {
    expect(untilText(iso, now)).toBe(want)
  })
})

describe("sign-in", () => {
  const b = (x: Partial<AgentBackend>): AgentBackend => ({ name: "claude", installed: true, checkedAt: "", ...x })
  test.each([
    [undefined, "Unknown"],
    [b({ installed: false }), "Not installed"],
    [b({ loggedIn: false, login: { url: "u", needsCode: true, startedAt: "", expiresAt: "" } }), "Signing in"],
    [b({}), "Sign-in unknown"],
    [b({ loggedIn: false }), "Not signed in"],
    [b({ loggedIn: true, expiresAt: "2026-12-01T00:00:00Z" }), "Sign-in expired"],
    [b({ loggedIn: true, expiresAt: "2027-01-01T00:00:00Z" }), "Signed in"],
  ])("%#", (backend, want) => {
    expect(signInState(backend, now).label).toBe(want)
  })

  test("withBackend replaces one backend", () => {
    const s = fixtureAgentStatus(now)
    const next = withBackend(s, b({ name: "codex", loggedIn: true }))
    expect(next.daemon?.backends.find((x) => x.name === "codex")?.loggedIn).toBe(true)
    expect(next.daemon?.backends).toHaveLength(s.daemon?.backends.length ?? 0)
    expect(withBackend({ ...s, daemon: undefined }, b({})).daemon).toBeUndefined()
  })
})

describe("status", () => {
  test("polls faster while something moves", () => {
    const s = fixtureAgentStatus(now)
    expect(statusPoll(undefined)).toBe(false)
    expect(statusPoll({ ...s, installing: ["agy"] })).toBe(2_000)
    expect(statusPoll(s)).toBe(5_000)
    expect(statusPoll({ ...s, running: undefined, queue: 0 })).toBe(15_000)
    expect(statusPoll({ ...s, running: undefined, queue: 0, settings: { ...s.settings, enabled: false } })).toBe(false)
  })

  test.each([
    ["none", {}, "Not available"],
    ["provider", { container: { exists: true, running: false, error: "pull failed" } }, "Container error"],
    ["provider", {}, "Running"],
    ["provider", { container: undefined, settings: { ...fixtureAgentSettings, enabled: false } }, "Off"],
    ["provider", { container: undefined, daemonError: "dial: refused" }, "Agent unreachable"],
  ] as const)("container %s %#", (mode, patch, want) => {
    expect(containerView({ ...fixtureAgentStatus(now), mode, ...patch }).label).toBe(want)
  })
})

describe("egress", () => {
  test.each([
    ["", null],
    ["api.example.dev", null],
    ["*.example.dev", null],
    ["API.Example.dev ", null],
    ["api.greenleaf.example.dev", "Already in the list."],
    ["localhost", "A domain name like api.example.dev or *.example.dev."],
    ["10.0.0.1", "A domain name like api.example.dev or *.example.dev."],
    ["https://example.dev", "A domain name like api.example.dev or *.example.dev."],
  ])("%s", (host, want) => {
    expect(hostProblem(host, fixtureAgentSettings.egress)).toBe(want)
  })

  test("withHost adds once, normalized", () => {
    const s = withHost(fixtureAgentSettings, " Tracker.Example.dev ")
    expect(s.egress).toEqual(["api.greenleaf.example.dev", "tracker.example.dev"])
    expect(withHost(s, "tracker.example.dev")).toBe(s)
  })

  test("denied hosts come first", () => {
    expect(sortHosts(tasks[0]?.hosts ?? []).map((h) => h.host)).toEqual([
      "tracker.example.dev",
      "api.anthropic.com",
      "api.greenleaf.example.dev",
    ])
  })
})

describe("numbers", () => {
  test.each([
    ["", 0, 0],
    ["", 1, null],
    ["30", 1, 30],
    ["0", 1, null],
    ["201", 1, null],
    ["3.5", 0, null],
    ["-1", 0, null],
  ])("count %p min %d", (v, min, want) => {
    expect(parseCount(v, min, 200)).toBe(want)
  })
  test.each([
    ["", 0],
    ["2.5", 2.5],
    ["-1", null],
    ["x", null],
  ])("usd %p", (v, want) => {
    expect(parseUsd(v)).toBe(want)
  })
})

describe("text", () => {
  test("prettyJson", () => {
    expect(prettyJson({ a: 1 })).toBe('{\n  "a": 1\n}')
    expect(prettyJson('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(prettyJson("not json")).toBe("not json")
    expect(prettyJson(undefined)).toBe("")
  })

  test("untrustedBody strips the markers", () => {
    expect(untrustedBody('<untrusted source="screen">\nOffers (7)\n</untrusted>')).toBe("Offers (7)")
    expect(untrustedBody("plain")).toBe("plain")
  })
})

describe("timeline", () => {
  test("pairs calls with results by toolId", () => {
    const items = timeline(fixtureAgentEvents("t1", now))
    expect(items.map((i) => i.kind)).toEqual(["init", "text", "tool", "tool", "log", "text", "tool", "error"])
    const tools = items.filter((i) => i.kind === "tool")
    expect(tools.every((t) => t.call && t.result)).toBe(true)
    expect(tools[2]?.result?.isError).toBe(true)
  })

  test("a result without its call stands alone; a call waits for its result", () => {
    const items = timeline([
      ev(1, { type: "tool_result", toolId: "x", tool: "molo_look", text: "late" }),
      ev(2, { type: "tool_call", toolId: "y", tool: "molo_do", args: { a: 1 } }),
      ev(3, { type: "result", text: "done", isError: false }),
    ])
    expect(items).toHaveLength(3)
    expect(items[0]).toMatchObject({ kind: "tool", tool: "molo_look", result: { text: "late" } })
    expect(items[0]?.kind === "tool" && items[0].call).toBeFalsy()
    expect(items[1]).toMatchObject({ kind: "tool", tool: "molo_do", args: { a: 1 } })
    expect(items[1]?.kind === "tool" && items[1].result).toBeFalsy()
    expect(items[2]).toMatchObject({ kind: "result", isError: false })
  })

  test("same toolId twice pairs each call with the next result", () => {
    const items = timeline([
      ev(1, { type: "tool_call", toolId: "a", tool: "t" }),
      ev(2, { type: "tool_result", toolId: "a", text: "1" }),
      ev(3, { type: "tool_call", toolId: "a", tool: "t" }),
      ev(4, { type: "tool_result", toolId: "a", text: "2" }),
    ])
    expect(items.map((i) => (i.kind === "tool" ? i.result?.text : ""))).toEqual(["1", "2"])
  })
})

describe("merging", () => {
  test("mergeEvents dedupes by seq and keeps order", () => {
    const a = [ev(1), ev(3)]
    const got = mergeEvents(a, [ev(2), ev(3), ev(4)])
    expect(got.map((e) => e.seq)).toEqual([1, 2, 3, 4])
    expect(mergeEvents(a, [ev(1)])).toBe(a)
    expect(lastSeq(got)).toBe(4)
  })

  test("applyUpdate keeps the latest task and every event once", () => {
    let live = applyUpdate(emptyLive, { task: base })
    live = applyUpdate(live, { event: ev(1, { task: base.id }) })
    const same = applyUpdate(live, { event: ev(1, { task: base.id }) })
    expect(same).toBe(live)
    live = applyUpdate(live, { task: { ...base, status: "failed" } })
    expect(live.tasks[base.id]?.status).toBe("failed")
    expect(live.events[base.id]).toHaveLength(1)
  })

  test("withLive overlays the stream on the loaded detail", () => {
    const id = base.id
    const live = applyUpdate(applyUpdate(emptyLive, { task: { ...base, turns: 9 } }), { event: ev(3, { task: id }) })
    const got = withLive({ task: base, events: [ev(1, { task: id }), ev(2, { task: id })] }, live, id)
    expect(got?.task.turns).toBe(9)
    expect(got?.events.map((e) => e.seq)).toEqual([1, 2, 3])
    expect(withLive(undefined, emptyLive, "nope")).toBeUndefined()
  })
})

describe("chat", () => {
  const queued: AgentTask = { ...base, id: "c1", status: "queued", answer: undefined, position: 1 }

  test("ignores updates for tasks it didn't send", () => {
    const chat = chatReducer(emptyChat, { type: "update", update: { task: base } })
    expect(chat).toBe(emptyChat)
  })

  test("merges the stream into its turns", () => {
    let chat = chatReducer(emptyChat, { type: "sent", task: queued })
    expect(chatBusy(chat)).toBe(true)
    chat = chatReducer(chat, { type: "update", update: { task: { ...queued, status: "running" } } })
    chat = chatReducer(chat, { type: "update", update: { event: ev(1, { task: "c1", text: "Hello" }) } })
    chat = chatReducer(chat, { type: "update", update: { event: ev(1, { task: "c1", text: "Hello" }) } })
    chat = chatReducer(chat, { type: "update", update: { event: ev(2, { task: "c1", text: "there" }) } })
    expect(chat.events.c1).toHaveLength(2)
    expect(replyText(chat.tasks.c1 as AgentTask, chat.events.c1 ?? [])).toBe("Hello\n\nthere")
    chat = chatReducer(chat, { type: "update", update: { task: { ...queued, status: "ok", answer: "Hi" } } })
    expect(chatBusy(chat)).toBe(false)
    expect(replyText(chat.tasks.c1 as AgentTask, [])).toBe("Hi")
    expect(followUpId(chat)).toBe("c1")
  })

  test("a stream update that arrives before the POST answer wins over it", () => {
    let chat = chatReducer(emptyChat, { type: "sent", task: queued })
    chat = chatReducer(chat, { type: "update", update: { task: { ...queued, status: "running" } } })
    chat = chatReducer(chat, { type: "sent", task: queued })
    expect(chat.order).toEqual(["c1"])
    expect(chat.tasks.c1?.status).toBe("running")
  })

  test("seed fills events of a restored turn", () => {
    let chat = chatReducer(emptyChat, { type: "sent", task: queued })
    chat = chatReducer(chat, { type: "seed", detail: { task: queued, events: [ev(1, { task: "c1" })] } })
    expect(chat.events.c1).toHaveLength(1)
    chat = chatReducer(chat, { type: "seed", detail: { task: { ...queued, status: "ok" }, events: [] } })
    expect(chat.tasks.c1?.status).toBe("ok")
    chat = chatReducer(chat, { type: "seed", detail: { task: queued, events: [] } })
    expect(chat.tasks.c1?.status).toBe("ok")
    expect(chatReducer(chat, { type: "clear" })).toBe(emptyChat)
    expect(followUpId(emptyChat)).toBeUndefined()
  })
})
