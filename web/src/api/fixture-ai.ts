import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { AIConfig, AIState, AIUsage } from "./types"

type AIApi = Pick<MoloApi, "ai" | "putAI" | "testAIProvider" | "aiUsage">

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

const keyName = (provider: string) => `AI_${provider.toUpperCase().replaceAll("-", "_")}_KEY`

export function createFixtureAI(): AIApi {
  let settings: AIConfig = {
    providers: [
      {
        name: "claude",
        kind: "anthropic",
        model: "claude-opus-5-5",
        keySecret: "AI_CLAUDE_KEY",
        inputPrice: 4,
        outputPrice: 20,
      },
      { name: "local", kind: "openai", baseUrl: "http://ollama.example.dev:11434/v1", model: "llama3.3" },
    ],
    default: "claude",
    server: { tokens: 2_000_000, usd: 10 },
    script: { tokens: 200_000, usd: 1 },
    scripts: [{ script: "greenleaf-digest", tokens: 50_000, usd: 0 }],
  }
  const keys = new Set(["AI_CLAUDE_KEY"])
  const state = (): AIState => ({
    settings,
    missingKeys: settings.providers.filter((p) => p.keySecret && !keys.has(p.keySecret)).map((p) => p.name),
  })
  const usage = (month: string): AIUsage => ({
    month,
    resetsAt: "2027-01-01T00:00:00Z",
    server: { tokens: 48_210, usd: 0.31, calls: 37 },
    limit: settings.server,
    scripts: [
      { script: "greenleaf-digest", tokens: 41_900, usd: 0.27, calls: 30, limit: { tokens: 50_000, usd: 0 } },
      { script: "parcel-classify", tokens: 6_200, usd: 0.04, calls: 6, limit: settings.script },
      { script: "", tokens: 110, usd: 0.0008, calls: 1, limit: { tokens: 0, usd: 0 } },
    ],
    models: [
      { provider: "claude", model: "claude-opus-5-5", inputTokens: 39_800, outputTokens: 8_410, usd: 0.31, calls: 36 },
      { provider: "local", model: "llama3.3", inputTokens: 0, outputTokens: 0, usd: 0, calls: 1 },
    ],
    calls: [
      {
        at: "2026-12-04T09:00:12Z",
        script: "greenleaf-digest",
        run: "r_4e1f09a2b3c4",
        op: "summarize",
        provider: "claude",
        model: "claude-opus-5-5",
        inputTokens: 1_310,
        outputTokens: 280,
        usd: 0.0108,
        status: "ok",
      },
      {
        at: "2026-12-03T18:30:00Z",
        script: "parcel-classify",
        op: "classify",
        provider: "local",
        model: "llama3.3",
        inputTokens: 0,
        outputTokens: 0,
        usd: 0,
        status: "ai_provider",
        error: "ai_provider: the provider is unreachable: connection refused",
      },
    ],
  })
  return {
    async ai() {
      await delay()
      return state()
    },
    async putAI(next, newKeys) {
      await delay()
      const names = new Set<string>()
      for (const p of next.providers) {
        if (!/^[a-z0-9][a-z0-9-]{0,31}$/.test(p.name))
          throw new ApiError(422, `ai: invalid settings: provider name "${p.name}"`)
        if (names.has(p.name)) throw new ApiError(422, `ai: invalid settings: two providers are named ${p.name}`)
        names.add(p.name)
      }
      const providers = next.providers.map((p) => {
        const key = newKeys.find((k) => k.provider === p.name)
        if (!key) return p
        const secret = p.keySecret || keyName(p.name)
        keys.add(secret)
        return { ...p, keySecret: secret }
      })
      settings = { ...next, providers, default: next.default || providers[0]?.name }
      return state()
    },
    async testAIProvider(name) {
      await delay(400)
      const p = settings.providers.find((x) => x.name === name)
      if (!p) throw new ApiError(422, `ai_invalid: no AI provider named ${name}`)
      if (p.keySecret && !keys.has(p.keySecret))
        throw new ApiError(409, `ai_unconfigured: the key of AI provider ${name} (secret ${p.keySecret}) is not set`)
      if (p.kind === "openai") throw new ApiError(502, "ai_provider: the provider is unreachable: connection refused")
      return { text: "OK", provider: p.name, model: p.model, inputTokens: 21, outputTokens: 4, usd: 0.000164 }
    },
    async aiUsage(month) {
      await delay()
      return usage(month ?? "2026-12")
    },
  }
}
