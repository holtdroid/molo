export type ClientConfig = { id: string; label: string; text: string; file?: string; note?: string }

export const tokenPlaceholder = "<your token>"

export const tokenEnv = "MOLO_TOKEN"

export function mcpClientConfigs(url: string): ClientConfig[] {
  const header = `Bearer ${tokenPlaceholder}`
  const all: ClientConfig[] = [
    {
      id: "claude-desktop",
      label: "Claude Desktop",
      text: JSON.stringify(
        {
          mcpServers: {
            molo: { command: "npx", args: ["-y", "mcp-remote", url, "--header", `Authorization: ${header}`] },
          },
        },
        null,
        2,
      ),
    },
    {
      id: "cursor",
      label: "Cursor",
      text: JSON.stringify({ mcpServers: { molo: { url, headers: { Authorization: header } } } }, null, 2),
    },
    {
      id: "vscode",
      label: "VS Code",
      text: JSON.stringify({ servers: { molo: { type: "http", url, headers: { Authorization: header } } } }, null, 2),
    },
    {
      id: "claude-code",
      label: "Claude Code",
      text: `claude mcp add --transport http molo ${url} \\\n  --header "Authorization: ${header}"`,
      note: "Run it in a terminal; --scope user makes it work in every project.",
    },
    {
      id: "codex",
      label: "Codex CLI",
      file: "~/.codex/config.toml",
      text: `[mcp_servers.molo]\nurl = "${url}"\nbearer_token_env_var = "${tokenEnv}"`,
      note: `Codex reads the token from the environment: export ${tokenEnv}="${tokenPlaceholder}" in your shell profile.`,
    },
    {
      id: "agy",
      label: "Antigravity",
      file: "~/.gemini/config/mcp_config.json",
      text: JSON.stringify({ mcpServers: { molo: { serverUrl: url, headers: { Authorization: header } } } }, null, 2),
      note: "agy keeps headers literally in this file, so the token sits there in plain text: keep the file private.",
    },
    {
      id: "other",
      label: "Other",
      text: `URL:       ${url}\nHeader:    Authorization: ${header}\nTransport: streamable HTTP`,
    },
  ]
  const first = ["claude-code", "codex", "agy"]
  return [...first.flatMap((id) => all.filter((c) => c.id === id)), ...all.filter((c) => !first.includes(c.id))]
}
