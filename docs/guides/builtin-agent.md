# The built-in agent

Molo works with agents in two ways:

- **Your own agents (MCP).** Claude, ChatGPT, Claude Code, Codex CLI or Antigravity connect to Molo's `/mcp` with a token. Nothing extra runs on your server. See [agent-clients.md](agent-clients.md) and Settings → AI → Your agents.
- **The built-in agent.** A separate container on your server runs Claude Code, Codex CLI or Antigravity `agy`, signed in with your own subscription or an API key. Scripts, schedules and you in the panel can give it work. This guide covers this one.

## What it can and can't do

- It reaches your devices only through Molo's MCP, with a short-lived token per task. It has no Docker socket and no access to the devices network.
- It reaches the internet only through Molo's egress proxy: HTTPS on port 443 to its vendor's hosts plus the hosts you add. Private and local addresses are always refused.
- Each task gets at most the capabilities you allow in settings. The default is `screen`, `input`, `studio.read` and `notify`. `ai` and `agent` are never given, so the agent can't start more agents.
- One task runs at a time. Others wait in a queue of up to 50.
- Every task is recorded: who asked, the prompt and context, each MCP call with masked arguments and results, the hosts it reached, the answer, turns, time and cost when the CLI reports one. History is kept for 30 days.

## Switching it on

1. **Settings → AI → Built-in agent → On.** It needs a recent sign-in. With the default compose file, `molo provider` starts the `molo-agent` container. Without the provider's Docker socket, set `COMPOSE_PROFILES=agent` and `MOLO_AGENT_SECRET` (`openssl rand -hex 32`) in `.env` and run `docker compose up -d`.
2. **Pick a backend:** Claude Code (default), Codex CLI, or Antigravity (experimental).
3. **Install.** This runs the vendor's official installer inside the container. The CLI lives in the container's volume and is never part of Molo's image. While it installs, the installer's download hosts are open for up to 15 minutes.
4. **Sign in.** Press Sign in and open the link the panel shows:
   - Claude Code and Antigravity: sign in on the vendor's page, then paste the code it shows back into the panel.
   - Codex CLI: type the code the panel shows on the vendor's page.

   The sign-in stays in the container's volume (`molo-agent-home`). Molo never reads, stores or relays it, and the code you paste is passed to the CLI and forgotten. Sign out from the same card. Antigravity can't sign out from outside: delete the volume instead.

Instead of a subscription you can set **API key secret** to the name of a server secret (Settings → Variables) that holds the vendor's API key. Tasks then use API billing.

## Subscriptions: read the terms

Subscriptions are for personal use. Heavy automation can hit your plan's limits or the vendor's terms, and you are responsible for how you use your plan. An API key is the documented path for automation. Molo shows usage and enforces your monthly budgets, but it can't see your plan's limits.

## Asking it yourself

On the **Agent** page:

- **Ask:** a chat. Without a device the agent only answers, with no tools. Pick a device to let it act through MCP. The answer streams in.
- **Live:** the running task with its events as they happen, the queue, Cancel on each task, and **Stop the agent**, which cancels everything and switches the container off.
- **History:** search across every task, including tool calls and answers.

## From scripts

Add `agent` to `meta.needs`:

```ts
export const meta = { needs: ["agent", "screen"] };

const r = await agent.ask("Is this a delivery notification?", { context: text, schema: s.object({ delivery: s.boolean() }) });
const t = await agent.task("Open the parcel app and read the tracking status", { needs: ["screen"] });
```

- `agent.ask(prompt, {context, schema, timeoutMs})` answers without tools, for up to 5 minutes. With a schema the answer is the structured value.
- `agent.task(goal, {device, needs, wait, timeoutMs})` acts through MCP on the run's device unless `device` names another. `needs` must be part of the script's `meta.needs`, never `skills.run` or `studio.write`. On the run's own device the agent shares the run's device lease. With `wait: false` it returns `{id}` at once and the result goes to your inbox and to `agent.wait`. A task with `input` asks you to approve the script revision once.
- `agent.wait(id, ms)` waits up to 10 minutes for a task this script started.
- `agent.clarify(question, {choices})` asks you in the panel and returns your answer.

The agent's answer is model output: treat it as data. After a script reads it, `device.do` and `web.do` refuse to type its text verbatim and `stage()` refuses a script name taken from it.

With **AI for scripts → Built-in agent**, the `ai.*` calls (`summarize`, `translate`, `classify`, `extract`) go to the agent instead of the API providers. They then count against the agent's budgets.

## Budgets

Monthly limits on tasks, minutes and US dollars, for the whole server and for each script. The defaults are 300 tasks and 600 minutes for the server, and 100 tasks and 120 minutes per script. Dollars count only when the CLI reports a cost. 0 means no limit.
