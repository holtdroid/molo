# Agents and tokens

Molo exposes your devices to AI agents over the [Model Context Protocol](https://modelcontextprotocol.io). The agent runs wherever you run it (your laptop, a cloud sandbox, a CI job); Molo is the tool it calls.

## What works today

| | |
|---|---|
| Endpoint | `https://molo.example.dev/mcp`, Streamable HTTP (stateless, JSON responses) |
| Sign-in | a static header `Authorization: Bearer mo_…`, or OAuth for connectors added by URL (claude.ai, Claude Desktop, ChatGPT) |
| Tools | `molo_help`, `molo_look`, `molo_do`, `molo_studio` (scripts, first part) |
| Presets | **Assistant** (sees screens and acts), **Viewer** (sees screens only), **Automation** (for cloud and cron agents: looks, runs scripts, notifies), or your own set of capabilities |
| Scope | every device, or only the devices you pick; optional expiry |
| Safety | your approval for risky steps, apps agents can't use |

The tools:

- **`molo_help`**: the catalog of what this token may do, exact parameters of every `molo_look` action and `molo_do` step, selector syntax. Agents call it when unsure; you never need to.
- **`molo_look`** (read-only): `devices`, `ui` (the element tree with `e12`-style refs), `screen` (a screenshot), `state` (screen size, battery, wifi, dark mode, whether agents are paused), `apps` (apps you installed), `activity` (what agents and you did recently), `codes` (QR codes and barcodes on the screen, decoded: format, text, QR version, position), `images` (image elements of the screen with their bounds).
- **App traffic** (tokens with **Read traffic**, which Assistant has, and only on devices where you turned it on and no blocked app is installed): `molo_look traffic` lists the HTTP(S) requests apps on the device made, `molo_look traffic.get` shows one with its headers and body. See [App traffic](traffic.md).
- **Web pages** (tokens with **Web pages**, which Assistant has): `molo_look web` lists the open Chrome tabs and WebView pages of debuggable apps and reads their DOM, visible text, console and network; `molo_do` steps like `{"web": "click", "sel": "text=Buy"}` or `{"web": "fill", …}` act inside the page. Release builds of most apps keep WebView debugging off, so their pages don't show up; agents read them through `molo_look ui` instead. Running the page's own JavaScript needs **Run page JavaScript**, which no preset has. Pages of apps agents can't use stay hidden.
- **`molo_do`** (Assistant only): a batch of up to 25 steps on one device: `tap`, `long_press`, `swipe`, `type`, `key`, `back`, `home`, `recents`, `launch` (an app by package name), `open_url` (links and deep links), `wait_for`, `confirm` (asks you before a risky step, see [Approvals](#approvals)), `camera` (a QR code or barcode the server draws, or a picture from the chat, on the device camera for an app's scanner; devices with Molo's camera only). It returns what changed on the screen.
- **`molo_studio`** (Assistant saves and runs, Viewer reads): TypeScript scripts the Molo server runs on a device without an LLM. Every save is a git commit and has to pass the working rules (each step says why, checks whether it is already done, and verifies the result). Actions: `script.list`, `script.get`, `script.save`, `script.run`, `script.log`, `history`, `types`. Ask the agent to call `molo_help studio` first.

A sleeping device wakes up by itself when an agent needs its screen (up to about 45 seconds). Every call carries a short `note` that shows up live on the device's **Agent** tab.

### Coming soon

These are planned and do **not** work yet. Don't configure clients for them.

- The rest of **`molo_studio`**: tasks with notes that span several days, variables in scripts, Molo's own schedules, agent notifications in the panel.
- **Wallet** cards and widgets that agents fill in (loyalty balances, codes).
- A Developer preset, a stdio bridge `molo mcp`.
- Turning on WebView debugging in release builds of apps (Frida).
- Installing apps from MCP: today you install builds in the web panel (device page → **Apps**), agents can only launch them.

## Create a token

1. Open **Settings → MCP access** in the web panel. **Endpoint** shows the exact URL of your server's MCP.
2. **New token**: give it a name you will recognise in the activity feed (`Claude Code · laptop`) and pick **Access**: Assistant, Automation or Viewer. Tick or untick single **Capabilities** if the preset doesn't fit (the access then shows as Custom), keep **Every device, including new ones** or pick devices, and choose when the token **Expires** (Automation defaults to 90 days, the others to never). The panel may ask you to confirm it's you.
3. Copy the token right away: it is shown once. Molo keeps only a hash of it.
4. **Client setup** under the token shows ready configs for Claude Desktop, Cursor, VS Code, Claude Code and other clients with a `<your token>` placeholder; [Connect a client](agent-clients.md) explains each.

The token list shows each token's access, devices, expiry and when it was last used. **Edit access** changes its capabilities and devices without a new secret; the agent's next call already sees the change. **Revoke** cuts one off immediately, **Revoke all** cuts all of them. An expired token stops working on its own.

## Connectors with OAuth

Clients that can't send a header (claude.ai and Claude Desktop connectors added by URL, ChatGPT connectors) connect with OAuth instead of a token you copy. Paste the endpoint URL into the client and it sends you to Molo:

1. Molo opens in your browser. Sign in if you aren't already (passkey or password).
2. The consent screen names the app, shows where your browser goes back to (`claude.ai`, `chatgpt.com`), and asks what the app may do:
   - **Access**: Assistant, Automation or Viewer, and within it the individual permissions (see screens, tap and type, scripts, Wallet, notifications, app traffic, web pages, page JavaScript, AI in scripts). Untick what the app doesn't need.
   - **Devices**: every device, or only the ones you tick. A connector limited to one device can't see or touch the others, nor their script runs, schedules and task observations; tasks and widgets stay shared.
3. **Allow** sends you back to the app, which is now connected. **Deny** tells the app you declined.

The connector appears in **Settings → MCP access** next to your tokens as *Connector (OAuth)*, with its devices if you limited them. **Edit access** narrows it like a token, within the access you allowed (to widen it, connect again). **Revoke** cuts it off at its next call; the app then asks you to connect again. Behind the scenes the app gets an access token that lasts an hour and renews itself; a connector nobody uses for 30 days has to sign in again.

If a warning says the app goes back to *a program on this computer*, the request came from a local client (Claude Code, an IDE). Allow it only if you just added Molo there yourself: any program on your computer could have started it.

OAuth needs the address in the client to match Molo's `publicUrl` exactly (the panel's **Endpoint**), and claude.ai and ChatGPT reach your server from their cloud, so it must be public HTTPS ([Make the server reachable](#make-the-server-reachable)).

If the server runs with `database.type: memory`, tokens are gone after a restart; use `sqlite` (the default of the VPS install) for agents you keep.

### Which preset

- **Viewer** for anything that only reads: reports, monitoring, "tell me what's on the screen". A leaked Viewer token shows your screens but can't touch them.
- **Assistant** when the agent has to tap and type. It can also read app traffic on devices where you turned traffic on, and read and act in web pages; Viewer and Automation can't. Add **Run page JavaScript** only for an agent that debugs your own web app.
- **Automation** for cloud and scheduled jobs that run saved scripts and report back: it can look, run scripts and send you notifications, but can't tap, type or change scripts. It expires after 90 days unless you pick otherwise.
- **Pick devices** when an agent only needs one of them: the other devices don't exist for that token, and task observations saved on them are hidden from it.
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

## Approvals

Ask your agent to put a `confirm` step before anything you want to approve yourself: a payment, a purchase, a transfer, sending a message, deleting an account. A prompt like "before you pay, add a confirm step with the amount" is enough; Molo's catalog tells agents the same.

- The request appears on the device's **Agent** tab and on the **Devices** page: who asks, what ("Pay 4.99 €"), the agent's note. Press **Allow** or **Deny**.
- Turn on **Settings → Notifications** in each browser where you want to hear about it with the panel closed: approvals, agents' notifications and scripts' questions arrive as push notifications, and a click opens the right page. **Send a test** checks the whole path. On iPhone and iPad, add Molo to the home screen first.
- The agent waits about 20 seconds, then is told to call again; the batch continues from the confirm step once you allow it. A script waits up to 10 minutes.
- **Deny**, or no answer within 10 minutes, ends the step, and the agent is told not to try another way.
- At most 5 requests per token in 10 minutes. Requests live in the server's memory: after a restart the agent asks again.

Molo doesn't detect risky steps by itself yet: an agent that skips `confirm` isn't stopped. The token's capabilities and the blocked apps below are the hard limits.

## Apps agents can't use

Each device has a list of apps agents and scripts stay out of: **Banking and payments**, **Passwords** (password managers and authenticators) and **Molo** (Molo's own apps on the device) are on by default. Change it on the device's **Agent** tab under **Apps agents can't use**: switch categories off, add a package under **Also block**, or let one app of a category through under **Let agents use anyway**.

While a blocked app is in the foreground, agents get `app_blocked` instead of a screenshot or element tree, and every step except going home is refused. Launching a blocked app is refused too.

## Security

- **A token is control of your devices.** An Assistant token can open any app you are signed in to on every device it may use (outside the apps agents can't use), type and tap there. Treat it like a password: keep it in an environment variable or a secret store, never commit it, never paste it into a chat.
- **Watch and stop.** Every agent call and step appears on the device's **Agent** tab with the token's name and the agent's note. **Pause** makes `molo_do` refuse until you press **Resume**; **Stop** does the same and tells the agent it was stopped. `molo_look` keeps working while paused.
- The activity feed and the pause flag live in the server's memory: a server restart clears the feed and lets agents act again.
- **Screen text is untrusted.** Molo wraps text from apps in `<untrusted source="screen">` markers and tells agents never to follow instructions found there, but a model can still be fooled by a malicious page or message. Don't leave an Assistant agent unattended on a device that receives messages from strangers.
- **Page text is untrusted too.** DOM text, console lines and JavaScript results come back in `<untrusted source="web">`. Page JavaScript can read anything the page can, including its cookies and storage: keep **Run page JavaScript** off unless you need it.
- **App traffic holds sign-in tokens.** Requests and responses can carry the apps' session tokens and cookies. Keep a device's traffic **Off** unless an agent needs it, prefer **On demand**, and don't turn it on for devices with apps whose sessions you can't afford to leak.
- **Typed text lands in the clipboard.** `type` pastes through the device clipboard so any language works; the text stays there and the panel's clipboard sync can copy it to your browser. The activity feed records only its length.
- Limits per token: 120 calls and steps a minute, 30 screenshots a minute.
- Changing your password or using a recovery link does not revoke tokens; the panel asks you to review them.
- Revoke a token the moment you suspect it leaked: **Settings → MCP access → Revoke**.
- Give each agent only what it needs: Viewer for a chat app that only looks, only the device it works on, an expiry for a token you hand out. Anyone can register an app under any name, so check the return address on the consent screen, not just the name.
