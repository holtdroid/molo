# Agents and tokens

Molo exposes your devices to AI agents over the [Model Context Protocol](https://modelcontextprotocol.io). The agent runs wherever you run it (your laptop, a cloud sandbox, a CI job); Molo is the tool it calls.

## What works today

| | |
|---|---|
| Endpoint | `https://molo.example.dev/mcp`, Streamable HTTP (stateless, JSON responses) |
| Sign-in | a static header `Authorization: Bearer mo_…`, or OAuth for connectors added by URL (claude.ai, Claude Desktop, ChatGPT) |
| Tools | `molo_help`, `molo_look`, `molo_do`, `molo_studio` (scripts, first part) |
| Presets | **Assistant** (sees screens and acts) and **Viewer** (sees screens only) |
| Scope | a token works on every device of the server; an OAuth connector can be limited to some devices |

The tools:

- **`molo_help`**: the catalog of what this token may do, exact parameters of every `molo_look` action and `molo_do` step, selector syntax. Agents call it when unsure; you never need to.
- **`molo_look`** (read-only): `devices`, `ui` (the element tree with `e12`-style refs), `screen` (a screenshot), `state` (screen size, battery, wifi, dark mode, whether agents are paused), `apps` (apps you installed), `activity` (what agents and you did recently), `codes` (QR codes and barcodes on the screen, decoded: format, text, QR version, position), `images` (image elements of the screen with their bounds).
- **`molo_do`** (Assistant only): a batch of up to 25 steps on one device: `tap`, `long_press`, `swipe`, `type`, `key`, `back`, `home`, `recents`, `launch` (an app by package name), `open_url` (links and deep links), `wait_for`. It returns what changed on the screen.
- **`molo_studio`** (Assistant saves and runs, Viewer reads): TypeScript scripts the Molo server runs on a device without an LLM. Every save is a git commit and has to pass the working rules (each step says why, checks whether it is already done, and verifies the result). Actions: `script.list`, `script.get`, `script.save`, `script.run`, `script.log`, `history`, `types`. Ask the agent to call `molo_help studio` first.

A sleeping device wakes up by itself when an agent needs its screen (up to about 45 seconds). Every call carries a short `note` that shows up live on the device's **Agent** tab.

### Coming soon

These are planned and do **not** work yet. Don't configure clients for them.

- The rest of **`molo_studio`**: tasks with notes that span several days, variables in scripts, Molo's own schedules, agent notifications in the panel.
- **Wallet** cards and widgets that agents fill in (loyalty balances, codes).
- Feeding a code to the device camera, app traffic for agents.
- More presets (Automation for cloud and cron agents, Developer), expiry and device lists for static tokens, owner approvals for risky steps, a stdio bridge `molo mcp`.
- Installing apps from MCP: today you install builds in the web panel (device page → **Apps**), agents can only launch them.

## Create a token

1. Open **Settings → MCP access** in the web panel. **Endpoint** shows the exact URL of your server's MCP.
2. **New token**: give it a name you will recognise in the activity feed (`Claude Code · laptop`) and pick **Access**: Assistant or Viewer. The panel may ask you to confirm it's you.
3. Copy the token right away: it is shown once. Molo keeps only a hash of it.
4. **Client setup** under the token shows ready configs for Claude Desktop, Cursor, VS Code, Claude Code and other clients with a `<your token>` placeholder; [Connect a client](agent-clients.md) explains each.

The token list shows when each token was last used. **Revoke** cuts one off immediately, **Revoke all** cuts all of them.

## Connectors with OAuth

Clients that can't send a header (claude.ai and Claude Desktop connectors added by URL, ChatGPT connectors) connect with OAuth instead of a token you copy. Paste the endpoint URL into the client and it sends you to Molo:

1. Molo opens in your browser. Sign in if you aren't already (passkey or password).
2. The consent screen names the app, shows where your browser goes back to (`claude.ai`, `chatgpt.com`), and asks what the app may do:
   - **Access**: Assistant or Viewer, and within it the individual permissions (see screens, tap and type, scripts, Wallet, notifications). Untick what the app doesn't need.
   - **Devices**: every device, or only the ones you tick. A connector limited to one device can't see or touch the others, nor their script runs and schedules; tasks, observations and widgets stay shared.
3. **Allow** sends you back to the app, which is now connected. **Deny** tells the app you declined.

The connector appears in **Settings → MCP access** next to your tokens as *Connector (OAuth)*, with its devices if you limited them. **Revoke** cuts it off at its next call; the app then asks you to connect again. Behind the scenes the app gets an access token that lasts an hour and renews itself; a connector nobody uses for 30 days has to sign in again.

If a warning says the app goes back to *a program on this computer*, the request came from a local client (Claude Code, an IDE). Allow it only if you just added Molo there yourself: any program on your computer could have started it.

OAuth needs the address in the client to match Molo's `publicUrl` exactly (the panel's **Endpoint**), and claude.ai and ChatGPT reach your server from their cloud, so it must be public HTTPS ([Make the server reachable](#make-the-server-reachable)).

If the server runs with `database.type: memory`, tokens are gone after a restart; use `sqlite` (the default of the VPS install) for agents you keep.

### Which preset

- **Viewer** for anything that only reads: reports, monitoring, "tell me what's on the screen". A leaked Viewer token shows your screens but can't touch them.
- **Assistant** when the agent has to tap and type.
- **One token per agent and place.** Separate tokens for your laptop, a cloud sandbox and a CI job let you see who did what and revoke one without breaking the others.
- Give cloud and scheduled agents the narrowest token that does the job, and revoke it when the job ends.

## Make the server reachable

A local client on the same network can use a private address. Anything that runs elsewhere (cloud agents, CI, your laptop on the road) needs a public HTTPS address:

- **Built-in HTTPS.** `scripts/install.sh --domain molo.example.dev` turns on Let's Encrypt in Molo itself (ports 80 and 443).
- **Your own reverse proxy** (Caddy, nginx, Traefik) in front of Molo. `/mcp` is plain request and response JSON, so it needs no special proxy settings; the web panel needs WebSocket and SSE passed through.
- Plain HTTP on a bare IP is only for trying things out: the token travels in clear text.

Install details: [docs/install.md](../install.md) (Russian). Check from the machine the agent runs on:

```sh
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://molo.example.dev/mcp
```

`401` means the endpoint is reachable and wants a token.

## Security

- **A token is control of your devices.** An Assistant token can open any app you are signed in to on any device of the server, type and tap there. Treat it like a password: keep it in an environment variable or a secret store, never commit it, never paste it into a chat.
- **Watch and stop.** Every agent call and step appears on the device's **Agent** tab with the token's name and the agent's note. **Pause** makes `molo_do` refuse until you press **Resume**; **Stop** does the same and tells the agent it was stopped. `molo_look` keeps working while paused.
- The activity feed and the pause flag live in the server's memory: a server restart clears the feed and lets agents act again.
- **Screen text is untrusted.** Molo wraps text from apps in `<untrusted source="screen">` markers and tells agents never to follow instructions found there, but a model can still be fooled by a malicious page or message. Don't leave an Assistant agent unattended on a device that receives messages from strangers.
- **Typed text lands in the clipboard.** `type` pastes through the device clipboard so any language works; the text stays there and the panel's clipboard sync can copy it to your browser. The activity feed records only its length.
- Limits per token: 120 calls and steps a minute, 30 screenshots a minute.
- Changing your password or using a recovery link does not revoke tokens; the panel asks you to review them.
- Revoke a token the moment you suspect it leaked: **Settings → MCP access → Revoke**.
- OAuth connectors can be narrower than tokens: give a chat app Viewer, or only the device it needs. Anyone can register an app under any name, so check the return address on the consent screen, not just the name.
