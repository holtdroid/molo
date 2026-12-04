import { describe, expect, test } from "bun:test"
import { ApiError } from "./api"
import { createFixtureApi, type FixtureScenario } from "./fixtures"

describe("createFixtureApi", () => {
  const cases: [FixtureScenario, { identity: string; achievements: string; support: string; signedIn: boolean }][] = [
    ["default", { identity: "stored", achievements: "on", support: "full", signedIn: true }],
    ["signed-out", { identity: "stored", achievements: "on", support: "full", signedIn: false }],
    ["env-identity", { identity: "env", achievements: "on", support: "full", signedIn: true }],
    ["integrations-off", { identity: "off", achievements: "off", support: "abstract", signedIn: true }],
    ["achievements-paused", { identity: "stored", achievements: "paused", support: "abstract", signedIn: true }],
    ["memory", { identity: "none", achievements: "needs-persistence", support: "full", signedIn: true }],
    ["hub-down", { identity: "stored", achievements: "on", support: "abstract", signedIn: true }],
  ]

  test.each(cases)("%s", async (scenario, want) => {
    const api = createFixtureApi(scenario)
    expect((await api.identity()).mode).toBe(want.identity as never)
    expect((await api.achievements()).state).toBe(want.achievements as never)
    expect((await api.support()).mode).toBe(want.support as never)
    expect((await api.auth()).signedIn).toBe(want.signedIn)
  })

  test("first run needs setup and a password", async () => {
    const api = createFixtureApi("first-run")
    expect((await api.auth()).setupRequired).toBe(true)
    const short = await api.setup({ token: "t", password: "short" }).catch((e: unknown) => e)
    expect(short).toBeInstanceOf(ApiError)
    await api.setup({ token: "t", password: "a long enough password" })
    expect(await api.auth()).toMatchObject({ setupRequired: false, signedIn: true, passwordSet: true })
  })

  test("schedules wait for approval and the agents inbox reads and clears", async () => {
    const api = createFixtureApi()
    const pending = (await api.schedules()).find((s) => s.state === "pending")
    expect(pending).toBeDefined()
    const stale = await api.approveSchedule(pending?.id ?? "", "stale").then(
      () => "approved",
      (e: unknown) => (e instanceof Error ? e.message : ""),
    )
    expect(stale).toContain("changed")
    expect((await api.approveSchedule(pending?.id ?? "", pending?.rev ?? "")).state).toBe("active")
    expect((await api.setScheduleEnabled(pending?.id ?? "", false)).state).toBe("disabled")
    const inbox = await api.agentInbox()
    expect(inbox.unread).toBeGreaterThan(0)
    expect(await api.readAgentNotifications()).toBe(inbox.unread)
    expect((await api.agentInbox()).unread).toBe(0)
    await api.muteAgentSender("greenleaf-promos", true)
    expect((await api.agentInbox()).muted).toEqual(["greenleaf-promos"])
    expect(await api.clearAgentNotifications()).toBe(inbox.notifications.length)
  })

  test("sleep and wake change the device state", async () => {
    const api = createFixtureApi()
    expect((await api.power("pixel-ish", "sleep")).state).toBe("stopped")
    expect((await api.power("pixel-ish", "wake")).state).toBe("running")
  })

  test("revoking all tokens clears the review", async () => {
    const api = createFixtureApi("tokens-review")
    expect((await api.me()).tokensReview).toBeString()
    expect(await api.revokeAllMcpTokens()).toBe(5)
    expect(await api.mcpTokens()).toEqual([])
    expect((await api.me()).tokensReview).toBeUndefined()
  })

  test("tokens take capabilities, devices and an expiry; approvals and block lists", async () => {
    const api = createFixtureApi("default")
    const { token } = await api.createMcpToken({ name: "cron", preset: "automation" })
    expect(token.preset).toBe("automation")
    expect(token.expiresAt).toBeString()
    const custom = await api.setMcpTokenAccess(token.id, { capabilities: ["screen"], devices: ["pixel-ish"] })
    expect(custom.preset).toBe("custom")
    const [approval] = await api.approvals()
    expect(approval?.status).toBe("pending")
    await api.decideApproval(approval!.id, false)
    expect(await api.approvals()).toEqual([])
    expect(api.decideApproval(approval!.id, true)).rejects.toThrow()
    const blocks = await api.setAppBlocks("pixel-ish", {
      categories: ["banking"],
      blocked: ["com.example.shop"],
      allowed: [],
    })
    expect((await api.appBlocks("pixel-ish")).blocked).toEqual(blocks.blocked)
    expect(api.setAppBlocks("pixel-ish", { categories: [], blocked: ["bad name"], allowed: [] })).rejects.toThrow()
  })

  test("first run starts empty, creates a device and runs out of slots", async () => {
    const api = createFixtureApi("first-run")
    await api.setup({ token: "t", password: "a long enough password" })
    expect(await api.devices()).toEqual([])
    const d = await api.createDevice({ name: " Phone ", mode: "on-demand", android: "15" })
    expect(d).toMatchObject({ name: "Phone", state: "stopped", android: "15" })
    expect((await api.updateDevice(d.id, { name: "Work" })).name).toBe("Work")
    for (let i = 0; i < 4; i++) await api.createDevice({ name: `d${i}` })
    expect((await api.settings()).devices?.slots).toEqual({ used: 4, total: 4 })
    const full = await api.createDevice({ name: "one more" }).catch((e: unknown) => e)
    expect(full).toMatchObject({ status: 409 })
    await api.deleteDevice(d.id)
    expect((await api.devices()).map((x) => x.name)).not.toContain("Work")
  })

  test("integrations off can't be changed from the panel", async () => {
    const api = createFixtureApi("integrations-off")
    const err = await api.updateIntegrations({ achievements: true }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
  })
})

test("fixture tasks: filter, notes and compare", async () => {
  const api = createFixtureApi()
  const active = await api.tasks("active")
  expect(active.map((t) => t.status)).not.toContain("done")
  const created = await api.createTask("Notewise: export notes", "")
  expect((await api.tasks("active")).map((t) => t.id)).toContain(created.id)
  expect(await api.createTask(" ", "").catch((e: unknown) => e)).toBeInstanceOf(ApiError)
  const note = await api.addTaskNote(created.id, "Export lives under Settings", true)
  expect((await api.task(created.id)).task.pinned?.id).toBe(note.id)
  await api.deleteTaskNote(created.id, note.id)
  const detail = await api.task(created.id)
  expect(detail.notes).toHaveLength(0)
  expect(detail.cleared).toHaveLength(1)
  await api.updateTask(created.id, { status: "done" })
  expect((await api.tasks("done")).map((t) => t.id)).toContain(created.id)

  const promos = (await api.task(active[0]?.id ?? "")).observations.filter((o) => o.label === "offers")
  const [after, before] = promos
  if (!after || !before) throw new Error("fixture observations missing")
  const diff = await api.compareTaskObservations(active[0]?.id ?? "", before.id, after.id)
  expect(diff.diff).toContain('+ [e2] txt "1 promotion left"')
})

test("fixture push browsers and the camera", async () => {
  const api = createFixtureApi()
  const before = await api.push()
  expect(before.persistent).toBe(true)
  const added = await api.subscribePush({
    endpoint: "https://push.example.dev/x",
    keys: { p256dh: "p", auth: "a" },
    label: "Firefox on Linux",
  })
  expect((await api.push()).subscriptions).toHaveLength(before.subscriptions.length + 1)
  expect((await api.testPush()).sent).toBe(before.subscriptions.length + 1)
  await api.unsubscribePush(added.id)
  expect(await api.unsubscribePush(added.id).catch((e: unknown) => e)).toBeInstanceOf(ApiError)
  expect((await createFixtureApi("memory").push()).persistent).toBe(false)

  const id = (await api.devices())[0]?.id ?? ""
  expect((await api.camera(id)).source).toBe("bars")
  expect((await api.setCamera(id, "black")).source).toBe("black")
  expect(await api.uploadCamera(id, new File(["x"], "qr.png", { type: "image/png" }))).toMatchObject({
    source: "file",
    file: "qr.png",
  })
  const bad = await api.uploadCamera(id, new File(["x"], "a.txt", { type: "text/plain" })).catch((e: unknown) => e)
  expect(bad).toBeInstanceOf(ApiError)
})

describe("fixture built-in agent", () => {
  test("the built-in agent queues, answers, cancels and stops", async () => {
    const api = createFixtureApi()
    const status = await api.builtinAgent()
    expect(status.settings.enabled).toBe(true)
    expect(status.running?.status).toBe("running")
    const page = await api.agentTasks({ limit: 3 })
    expect(page.tasks).toHaveLength(3)
    expect(page.next).toBeDefined()
    const rest = await api.agentTasks({ limit: 3, before: page.next })
    expect(rest.tasks[0]?.id).not.toBe(page.tasks[0]?.id)
    expect((await api.agentTasks({ q: "parcel" })).tasks.length).toBeGreaterThan(0)
    expect((await api.agentTasks({ status: "failed" })).tasks.every((t) => t.status === "failed")).toBe(true)
    const detail = await api.agentTask(status.running?.id ?? "")
    expect(detail.events.length).toBeGreaterThan(0)
    const asked = await api.askAgent({ prompt: "How many promotions?" })
    expect(asked).toMatchObject({ status: "queued", mode: "answer", requestedBy: "owner" })
    await api.cancelAgentTask(asked.id)
    expect((await api.agentTask(asked.id)).task.status).toBe("canceled")
    const added = { ...status.settings, egress: [...status.settings.egress, "tracker.example.dev"] }
    const reauth = await api.putBuiltinAgent(added).catch((e: unknown) => e)
    expect(reauth).toMatchObject({ status: 403 })
    expect((await api.putBuiltinAgent(added)).allowlist).toContain("tracker.example.dev")
    expect(await api.stopBuiltinAgent()).toBeGreaterThan(0)
    const off = await api.builtinAgent()
    expect(off.settings.enabled).toBe(false)
    expect(off.daemon).toBeUndefined()
  })

  test("signing a backend in takes the vendor's code", async () => {
    const api = createFixtureApi()
    const started = await api.loginAgentBackend("claude")
    expect(started.login?.needsCode).toBe(true)
    const short = await api.agentBackendCode("claude", "x").catch((e: unknown) => e)
    expect(short).toMatchObject({ status: 422 })
    expect((await api.agentBackendCode("claude", "abc-123456")).loggedIn).toBe(true)
    expect((await api.logoutAgentBackend("claude")).loggedIn).toBe(false)
    expect((await api.loginAgentBackend("codex")).login?.userCode).toBeDefined()
  })
})
