# Molo guides

User guides in English. The design and planning docs in [`docs/`](..) are in Russian.

## Agents

Molo has no AI agent of its own. You bring yours (Claude, Codex, Cursor, any MCP client) and Molo gives it your devices over MCP.

1. [Agents and tokens](agents.md): what works today, the MCP endpoint, tokens and presets, connectors with OAuth, making the server reachable, security.
2. [Connect a client](agent-clients.md): Claude Code, claude.ai and Claude Desktop connectors, ChatGPT, Cursor, VS Code, Codex CLI, any other MCP client.
3. [Cloud and scheduled agents](cloud-agents.md): Claude Code on the web and routines, Codex cloud, GitHub Actions on a cron.
4. [App traffic](traffic.md): letting agents and scripts read the requests apps make, the Off, On demand and Always modes, turning it on in the server.
5. [AI in scripts](ai.md): providers and keys, budgets, a daily digest in your language, what the model can and can't be trusted with.
6. [Examples](agent-examples.md): prompts for a daily promo check, reading a code, setting up an app, collecting loyalty balances.

Hostnames in these guides are placeholders: replace `molo.example.dev` with your server's address.
