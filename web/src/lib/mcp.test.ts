import { describe, expect, test } from "bun:test"
import { mcpClientConfigs, tokenEnv, tokenPlaceholder } from "./mcp"

describe("mcpClientConfigs", () => {
  const url = "https://molo.example.dev/mcp"
  const configs = mcpClientConfigs(url)

  test.each(configs.filter((c) => c.id !== "codex").map((c) => [c.id, c]))(
    "%s names the url and the header",
    (_, c) => {
      expect(c.text).toContain(url)
      expect(c.text).toContain(`Bearer ${tokenPlaceholder}`)
    },
  )

  test("codex reads the token from the environment", () => {
    const c = configs.find((x) => x.id === "codex")
    expect(c?.text).toBe(`[mcp_servers.molo]\nurl = "${url}"\nbearer_token_env_var = "${tokenEnv}"`)
    expect(c?.file).toBe("~/.codex/config.toml")
  })

  test("claude code adds an http server with the header", () => {
    const c = configs.find((x) => x.id === "claude-code")
    expect(c?.text).toBe(
      `claude mcp add --transport http molo ${url} \\\n  --header "Authorization: Bearer ${tokenPlaceholder}"`,
    )
  })

  test.each([
    ["cursor", { mcpServers: { molo: { url, headers: { Authorization: `Bearer ${tokenPlaceholder}` } } } }],
    ["vscode", { servers: { molo: { type: "http", url, headers: { Authorization: `Bearer ${tokenPlaceholder}` } } } }],
    ["agy", { mcpServers: { molo: { serverUrl: url, headers: { Authorization: `Bearer ${tokenPlaceholder}` } } } }],
    [
      "claude-desktop",
      {
        mcpServers: {
          molo: {
            command: "npx",
            args: ["-y", "mcp-remote", url, "--header", `Authorization: Bearer ${tokenPlaceholder}`],
          },
        },
      },
    ],
  ])("%s is valid JSON", (id, want) => {
    const c = configs.find((x) => x.id === id)
    expect(JSON.parse(c?.text ?? "")).toEqual(want)
  })
})
