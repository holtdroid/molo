import type { McpCapability, OAuthParams } from "@/api/types"
import { capabilityInfo } from "@/lib/tokens"

const fields = [
  "response_type",
  "client_id",
  "redirect_uri",
  "code_challenge",
  "code_challenge_method",
  "state",
  "scope",
  "resource",
] as const

export function oauthParams(search: string): OAuthParams {
  const q = new URLSearchParams(search)
  const out: Record<string, string> = {}
  for (const f of fields) {
    const v = q.get(f)
    if (v !== null) out[f] = v
  }
  return {
    response_type: out.response_type ?? "",
    client_id: out.client_id ?? "",
    redirect_uri: out.redirect_uri ?? "",
    code_challenge: out.code_challenge ?? "",
    code_challenge_method: out.code_challenge_method ?? "",
    ...(out.state !== undefined && { state: out.state }),
    ...(out.scope !== undefined && { scope: out.scope }),
    ...(out.resource !== undefined && { resource: out.resource }),
  }
}

const optInNotes: Record<string, string> = {
  traffic: "Off unless you tick it: request bodies can hold the apps' session tokens.",
  ai: "Off unless you tick it: scripts it saves can send screen text to your AI provider and spend your budget.",
}

export const optInCapabilities: readonly string[] = Object.keys(optInNotes)

export const optInNote = (c: string): string | undefined => optInNotes[c]

export function defaultCapabilities(preset: string[], requested: string[]): string[] {
  const base = preset.filter((c) => !optInCapabilities.includes(c))
  const asked = base.filter((c) => requested.includes(c))
  return asked.length > 0 ? asked : base
}

export const capabilityLabel = (c: string) => (c in capabilityInfo ? capabilityInfo[c as McpCapability].label : c)
