import { describe, expect, test } from "bun:test"
import { capabilityLabel, defaultCapabilities, oauthParams } from "./oauth"

describe("oauthParams", () => {
  test("keeps the authorization parameters and drops the rest", () => {
    const p = oauthParams(
      "?response_type=code&client_id=mc_1&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fauth_callback&code_challenge=abc&code_challenge_method=S256&state=xyz&resource=https%3A%2F%2Fmolo.example.dev%2Fmcp&extra=1",
    )
    expect(p).toEqual({
      response_type: "code",
      client_id: "mc_1",
      redirect_uri: "https://claude.ai/api/mcp/auth_callback",
      code_challenge: "abc",
      code_challenge_method: "S256",
      state: "xyz",
      resource: "https://molo.example.dev/mcp",
    })
  })

  test("missing parameters are empty", () => {
    expect(oauthParams("")).toEqual({
      response_type: "",
      client_id: "",
      redirect_uri: "",
      code_challenge: "",
      code_challenge_method: "",
    })
  })
})

describe("defaultCapabilities", () => {
  const assistant = ["screen", "input", "notify"]
  test.each([
    ["the requested part", ["screen", "offline_access"], ["screen"]],
    ["the whole preset when nothing was asked", [], assistant],
    ["the whole preset when nothing asked fits", ["wallet"], assistant],
  ])("%s", (_, requested, want) => {
    expect(defaultCapabilities(assistant, requested)).toEqual(want)
  })

  test("traffic stays off until the owner ticks it, even when asked", () => {
    const withTraffic = [...assistant, "traffic"]
    expect(defaultCapabilities(withTraffic, ["screen", "input", "notify", "traffic"])).toEqual(assistant)
    expect(defaultCapabilities(withTraffic, [])).toEqual(assistant)
  })

  test("ai stays off until the owner ticks it, even when asked", () => {
    const withAI = [...assistant, "traffic", "ai"]
    expect(defaultCapabilities(withAI, ["screen", "ai"])).toEqual(["screen"])
    expect(defaultCapabilities(withAI, ["ai"])).toEqual(assistant)
  })
})

test("capabilityLabel", () => {
  expect(capabilityLabel("input")).toBe("Act")
  expect(capabilityLabel("unknown")).toBe("unknown")
})
