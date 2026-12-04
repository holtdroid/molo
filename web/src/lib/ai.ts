import type { AIConfig, AILimit, AIProvider, AIProviderKind } from "@/api/types"

export const providerKinds: { value: AIProviderKind; label: string; hint: string }[] = [
  { value: "anthropic", label: "Anthropic", hint: "the Claude Messages API" },
  { value: "openai", label: "OpenAI-compatible", hint: "OpenAI, OpenRouter, Ollama, vLLM, LM Studio, Groq" },
]

export const defaultModels: Record<AIProviderKind, string> = { anthropic: "claude-opus-5-5", openai: "" }

export const defaultBaseUrls: Record<AIProviderKind, string> = {
  anthropic: "https://api.anthropic.com",
  openai: "https://api.openai.com/v1",
}

export function keySecretFor(provider: string): string {
  return `AI_${provider.toUpperCase().replaceAll("-", "_")}_KEY`
}

export function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${trim(n / 1_000_000)}M`
  if (n >= 1_000) return `${trim(n / 1_000)}k`
  return String(n)
}

function trim(v: number): string {
  return v.toFixed(v >= 100 ? 0 : 1).replace(/\.0$/, "")
}

export function formatUSD(v: number): string {
  if (v === 0) return "$0"
  if (v < 0.01) return "<$0.01"
  return `$${v.toFixed(2)}`
}

export type Spent = { tokens: number; usd: number }

export function budgetLine(used: Spent, limit: AILimit): string {
  const tokens =
    limit.tokens > 0
      ? `${formatTokens(used.tokens)} of ${formatTokens(limit.tokens)} tokens`
      : `${formatTokens(used.tokens)} tokens`
  const money = limit.usd > 0 ? `${formatUSD(used.usd)} of ${formatUSD(limit.usd)}` : formatUSD(used.usd)
  const none = limit.tokens <= 0 && limit.usd <= 0 ? " · no limit" : ""
  return `${tokens} · ${money}${none}`
}

export function budgetShare(used: Spent, limit: AILimit): number | undefined {
  const shares: number[] = []
  if (limit.tokens > 0) shares.push(used.tokens / limit.tokens)
  if (limit.usd > 0) shares.push(used.usd / limit.usd)
  if (shares.length === 0) return undefined
  return Math.min(100, Math.round(Math.max(...shares) * 100))
}

export function limitText(limit: AILimit): string {
  const parts: string[] = []
  if (limit.tokens > 0) parts.push(`${formatTokens(limit.tokens)} tokens`)
  if (limit.usd > 0) parts.push(formatUSD(limit.usd))
  return parts.length === 0 ? "No limit" : `${parts.join(" and ")} a month`
}

export function parseLimit(tokens: string, usd: string): AILimit | null {
  const t = tokens.trim() === "" ? 0 : Number(tokens.replaceAll(/[\s_,]/g, ""))
  const u = usd.trim() === "" ? 0 : Number(usd.trim())
  if (!Number.isInteger(t) || t < 0 || !Number.isFinite(u) || u < 0 || u > 1_000_000) return null
  return { tokens: t, usd: u }
}

const namePattern = /^[a-z0-9][a-z0-9-]{0,31}$/
const secretPattern = /^[A-Z][A-Z0-9_]{0,63}$/

export function providerProblem(p: AIProvider, others: AIProvider[]): string | null {
  if (!namePattern.test(p.name)) return "A name is a–z, 0–9 and -, up to 32 characters."
  if (others.some((o) => o.name === p.name)) return `Another provider is named ${p.name}.`
  if (p.model.trim() === "" || /\s/.test(p.model.trim())) return "Enter the model id the provider expects."
  if (p.keySecret && !secretPattern.test(p.keySecret)) return "The key secret is a variable name: A–Z, 0–9 and _."
  if ((p.inputPrice ?? 0) < 0 || (p.outputPrice ?? 0) < 0) return "Prices can't be negative."
  if (p.baseUrl) {
    try {
      const u = new URL(p.baseUrl)
      if ((u.protocol !== "https:" && u.protocol !== "http:") || u.username || u.search || u.hash)
        return "The base URL is http(s)://host/path without credentials or a query."
    } catch {
      return "The base URL is not a URL."
    }
  }
  return null
}

export function withProvider(settings: AIConfig, p: AIProvider, replacing?: string): AIConfig {
  const providers = replacing
    ? settings.providers.map((x) => (x.name === replacing ? p : x))
    : [...settings.providers, p]
  let def = settings.default
  if (replacing && def === replacing) def = p.name
  return { ...settings, providers, default: def || p.name }
}

export function withoutProvider(settings: AIConfig, name: string): AIConfig {
  const providers = settings.providers.filter((p) => p.name !== name)
  const def = settings.default === name ? providers[0]?.name : settings.default
  return { ...settings, providers, default: def }
}

export function setScriptLimit(settings: AIConfig, script: string, limit: AILimit | null): AIConfig {
  const rest = settings.scripts.filter((l) => l.script !== script)
  return {
    ...settings,
    scripts: limit ? [...rest, { script, ...limit }].toSorted((a, b) => a.script.localeCompare(b.script)) : rest,
  }
}
