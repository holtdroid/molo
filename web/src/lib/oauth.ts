import type { OAuthParams } from "@/api/types"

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

export function defaultCapabilities(preset: string[], requested: string[]): string[] {
  const asked = preset.filter((c) => requested.includes(c))
  return asked.length > 0 ? asked : preset
}

const labels: Record<string, string> = {
  screen: "See screens and the element tree",
  input: "Tap, type and open apps",
  "studio.read": "Read scripts, tasks and widgets",
  "studio.write": "Write scripts, tasks and widgets",
  "skills.run": "Run scripts",
  wallet: "Update Wallet cards",
  notify: "Send you notifications",
}

export const capabilityLabel = (c: string) => labels[c] ?? c
