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

  test("sleep and wake change the device state", async () => {
    const api = createFixtureApi()
    expect((await api.power("pixel-ish", "sleep")).state).toBe("stopped")
    expect((await api.power("pixel-ish", "wake")).state).toBe("running")
  })

  test("revoking all tokens clears the review", async () => {
    const api = createFixtureApi("tokens-review")
    expect((await api.me()).tokensReview).toBeString()
    expect(await api.revokeAllMcpTokens()).toBe(2)
    expect(await api.mcpTokens()).toEqual([])
    expect((await api.me()).tokensReview).toBeUndefined()
  })

  test("integrations off can't be changed from the panel", async () => {
    const api = createFixtureApi("integrations-off")
    const err = await api.updateIntegrations({ achievements: true }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
  })
})
