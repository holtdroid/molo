import { describe, expect, test } from "bun:test"
import { mcpClientConfigs, tokenPlaceholder } from "./mcp"

describe("mcpClientConfigs", () => {
  const url = "https://molo.example.dev/mcp"
  const configs = mcpClientConfigs(url)

  test.each(configs.map((c) => [c.id, c]))("%s names the url and the header", (_, c) => {
    expect(c.text).toContain(url)
    expect(c.text).toContain(`Authorization: Bearer ${tokenPlaceholder}`.replace("Authorization: ", ""))
  })

  test.each([
    ["cursor", { mcpServers: { molo: { url, headers: { Authorization: `Bearer ${tokenPlaceholder}` } } } }],
    ["vscode", { servers: { molo: { type: "http", url, headers: { Authorization: `Bearer ${tokenPlaceholder}` } } } }],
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
