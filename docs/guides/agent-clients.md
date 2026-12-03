# Connect a client

Every client needs the same three things:

```
URL:       https://molo.example.dev/mcp
Header:    Authorization: Bearer <your token>
Transport: streamable HTTP
```

Take the URL from **Settings → MCP access → Endpoint** and a token from **New token** ([Agents and tokens](agents.md#create-a-token)). The panel shows the configs below with your URL filled in; the ones here add ways to keep the token out of config files.

In the examples the token lives in an environment variable:

```sh
export MOLO_TOKEN=mo_…
```

After connecting, ask the agent something read-only first: *"Use Molo to list my devices."* It should call `molo_look` with `action: "devices"`.

## Claude Code

```sh
claude mcp add --transport http molo https://molo.example.dev/mcp \
  --header "Authorization: Bearer $MOLO_TOKEN"
```

Your shell expands `$MOLO_TOKEN` here, so the value is stored in Claude Code's config. `--scope user` makes the server available in every project; the default `local` scope keeps it to the current one.

To share the setup with a repository without sharing the token, commit a `.mcp.json` that reads the variable (Claude Code expands `${VAR}` in `url` and `headers`):

```json
{
  "mcpServers": {
    "molo": {
      "type": "http",
      "url": "https://molo.example.dev/mcp",
      "headers": { "Authorization": "Bearer ${MOLO_TOKEN}" }
    }
  }
}
```

Check with `claude mcp list` or `/mcp` inside Claude Code. If Molo rejects the header, Claude Code reports the connection as failed: the token is wrong or revoked.

## Claude Desktop

Claude Desktop's own connectors (added by URL in Settings) can't send a custom header, and Molo has no OAuth yet. Until it does, connect through [`mcp-remote`](https://github.com/geelen/mcp-remote), a small local bridge that needs Node.js (`npx`).

Edit `claude_desktop_config.json` (Settings → Developer → Edit Config; on macOS `~/Library/Application Support/Claude/`, on Windows `%APPDATA%\Claude\`):

```json
{
  "mcpServers": {
    "molo": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "https://molo.example.dev/mcp", "--header", "Authorization: Bearer <your token>"]
    }
  }
}
```

This is the config the panel shows. On Windows, spaces inside `args` aren't escaped; move the value into `env` without a space after the colon:

```json
{
  "mcpServers": {
    "molo": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "https://molo.example.dev/mcp", "--header", "Authorization:${AUTH_HEADER}"],
      "env": { "AUTH_HEADER": "Bearer <your token>" }
    }
  }
}
```

Restart Claude Desktop after editing.

*Coming soon:* adding Molo as a connector by URL with OAuth sign-in, in Claude Desktop and on claude.ai.

## Cursor

`~/.cursor/mcp.json` (all projects) or `.cursor/mcp.json` in a project:

```json
{
  "mcpServers": {
    "molo": {
      "url": "https://molo.example.dev/mcp",
      "headers": { "Authorization": "Bearer <your token>" }
    }
  }
}
```

Prefer the file in your home directory: a project file with the token in it is easy to commit by accident.

## VS Code

`.vscode/mcp.json` in the workspace (or **MCP: Open User Configuration** for all workspaces):

```json
{
  "servers": {
    "molo": {
      "type": "http",
      "url": "https://molo.example.dev/mcp",
      "headers": { "Authorization": "Bearer <your token>" }
    }
  }
}
```

To keep the token out of the file, let VS Code ask for it once and store it:

```json
{
  "inputs": [{ "type": "promptString", "id": "molo-token", "description": "Molo MCP token", "password": true }],
  "servers": {
    "molo": {
      "type": "http",
      "url": "https://molo.example.dev/mcp",
      "headers": { "Authorization": "Bearer ${input:molo-token}" }
    }
  }
}
```

## Codex CLI

The panel has no Codex tab yet. Add the server to `~/.codex/config.toml`; `bearer_token_env_var` names the variable that holds the token and Codex sends it as `Authorization: Bearer …`:

```toml
[mcp_servers.molo]
url = "https://molo.example.dev/mcp"
bearer_token_env_var = "MOLO_TOKEN"
```

Codex's docs show `codex mcp add --url …` only with OAuth options, so edit the config file for a bearer token. Run `codex` with `MOLO_TOKEN` exported and check with `/mcp`.

## Any other MCP client

Use the three values at the top of this page. Molo speaks Streamable HTTP in stateless mode with JSON responses: no SSE stream and no session id are needed, so clients that only support the older SSE transport won't connect. A client that can't send headers can use `mcp-remote` as above.

An optional header `X-Molo-Client: <name>` (up to 40 characters) is appended to the token's name in the activity feed, which helps when one token is used from several places.

## Troubleshooting

| Symptom | Cause |
|---|---|
| `401` | missing or wrong header, revoked token, or the token was created on a server with `database.type: memory` that restarted |
| only `molo_help` and `molo_look` | a Viewer token; create an Assistant one to act |
| `paused_by_owner` / `stopped_by_owner` | you paused or stopped agents on the device's **Agent** tab; press **Resume** |
| `status: "starting"` | the device is still waking up; the agent should call again |
| `rate_limited` | over 120 calls a minute or 30 screenshots a minute; the answer says when to retry |
| connection refused or TLS errors from a cloud agent | the server isn't reachable from there: see [Make the server reachable](agents.md#make-the-server-reachable) |
