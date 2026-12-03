export type ClientConfig = { id: string; label: string; text: string }

export const tokenPlaceholder = "<your token>"

export function mcpClientConfigs(url: string): ClientConfig[] {
  const header = `Bearer ${tokenPlaceholder}`
  return [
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
    },
    {
      id: "other",
      label: "Other",
      text: `URL:       ${url}\nHeader:    Authorization: ${header}\nTransport: streamable HTTP`,
    },
  ]
}
