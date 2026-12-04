import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { AppBlocks, Approval, McpCapability, McpTokenOptions } from "./types"

type SafetyApi = Pick<MoloApi, "mcpTokenOptions" | "approvals" | "decideApproval" | "appBlocks" | "setAppBlocks">

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

export const allCapabilities: McpCapability[] = [
  "screen",
  "input",
  "studio.read",
  "studio.write",
  "skills.run",
  "wallet",
  "notify",
  "traffic",
  "web",
  "web.eval",
  "ai",
  "agent",
]

export const tokenOptions: McpTokenOptions = {
  capabilities: allCapabilities,
  presets: [
    { name: "assistant", capabilities: allCapabilities.filter((c) => c !== "web.eval"), expiresInDays: 0 },
    { name: "automation", capabilities: ["screen", "studio.read", "skills.run", "notify"], expiresInDays: 90 },
    { name: "viewer", capabilities: ["screen", "studio.read"], expiresInDays: 0 },
  ],
}

const packageRe = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$/

export function createFixtureSafety(): SafetyApi {
  const now = Date.now()
  const approvals: Approval[] = [
    {
      id: "ap_5c0e91d2a7b3",
      device: "pixel-ish",
      agent: "Claude via MCP",
      agentKind: "agent",
      token: "t1",
      text: "Pay 4.99 € for the Greenleaf Plus trial",
      note: "The promo needs a paid membership first",
      task: "Greenleaf: activate promos",
      status: "pending",
      askedAt: new Date(now - 40_000).toISOString(),
      expiresAt: new Date(now + 560_000).toISOString(),
    },
  ]
  const blocks = new Map<string, AppBlocks>()
  return {
    async mcpTokenOptions() {
      await delay()
      return structuredClone(tokenOptions)
    },
    async approvals() {
      await delay()
      return structuredClone(approvals.filter((a) => a.status === "pending"))
    },
    async decideApproval(id, approve) {
      await delay()
      const a = approvals.find((x) => x.id === id)
      if (!a) throw new ApiError(404, "approvals: no such request")
      if (a.status !== "pending") throw new ApiError(409, "approvals: the request was already answered or expired")
      Object.assign(a, { status: approve ? "approved" : "denied", decidedAt: new Date().toISOString() })
    },
    async appBlocks(deviceId) {
      await delay()
      return structuredClone(
        blocks.get(deviceId) ?? { categories: ["banking", "passwords", "molo"], blocked: [], allowed: [] },
      )
    },
    async setAppBlocks(deviceId, list) {
      await delay()
      for (const p of [...list.blocked, ...list.allowed]) {
        if (!packageRe.test(p)) throw new ApiError(422, `appblock: invalid: "${p}" is not a package name`)
      }
      const both = list.blocked.find((p) => list.allowed.includes(p))
      if (both) throw new ApiError(422, `appblock: invalid: ${both} is both blocked and allowed`)
      const saved: AppBlocks = {
        categories: [...new Set(list.categories)],
        blocked: [...new Set(list.blocked)].toSorted(),
        allowed: [...new Set(list.allowed)].toSorted(),
      }
      blocks.set(deviceId, saved)
      return structuredClone(saved)
    },
  }
}
