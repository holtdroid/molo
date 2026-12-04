# App traffic

Agents and scripts can read the HTTP(S) requests the apps on a device make: which addresses they call, the status codes, the headers and the bodies. A script can check "the server answered `{"status": "ok"}`" instead of guessing from the screen, and take a balance for a Wallet card from the app's own answer.

Reading traffic is a browser-panel and MCP feature only. The mobile app never offers it.

## Turn it on for a device

Open the device in the web panel → **Traffic** and pick a mode:

| Mode | What happens |
|---|---|
| **Off** (default) | Nobody reads this device's traffic. Agents get "traffic is off on this device". |
| **On demand** | Secure (HTTPS) traffic is decoded only while someone captures it: you (**Capture 10 min**), an agent reading traffic, or a script that declared it needs traffic. A capture lasts at most 30 minutes from when it started. Outside a capture, secure requests show only as "Encrypted". |
| **Always** | Secure traffic is always decoded. |

The first time decoding turns on, Molo installs the device's own certificate authority on it. Some apps pin their certificates and refuse to connect while their traffic is decoded; their requests show as **Failed**. Switch the device back to **On demand** or **Off** if an app stops working.

Below the mode the tab shows whether decoding is on, who is capturing and until when, and the latest requests. Filter them by address or status and click one to see its headers and bodies.

## When the tab says "Not available"

Traffic goes through a small network sidecar next to each device. The default install runs devices without it. To turn it on, add a location to the provider settings in your server's config file (it needs no external VPN: `direct` means "straight to the internet"):

```yaml
provider:
  docker:
    vpn:
      locations:
        - id: home
          label: Home
          outbound: { type: direct }
```

Restart Molo, then put the device to sleep and wake it: devices pick the sidecar up when they start.

## Agents

An agent needs a token or connector with the **Read traffic** capability: Assistant has it, Viewer and Automation don't (tick it for a custom token). Ask it to call `molo_help traffic` first. The usual pattern:

1. `molo_do` the action in the app.
2. `molo_look traffic` with `since: "task"` (requests since that `molo_do`), a filter such as `{"host": "api.example.dev", "path": "/v1/cart"}` and `waitMs: 5000` to wait for the answer.
3. `molo_look traffic.get` with the request's `id` to read the body.

In **On demand** mode each `molo_look traffic` call starts or extends the agent's capture (10 minutes, `captureMinutes` up to 30). Requests from before it show as encrypted, so the agent reads traffic once before it acts.

Tokens and connectors made before Molo had traffic don't get **Read traffic** on upgrade: old Assistant tokens become custom tokens with their old capabilities. When a connector asks for traffic, the consent page leaves it unticked. Tick it yourself if you want to allow it.

Molo masks the secrets you stored in **Settings → Variables** in everything it returns, and agents can't save traffic answers into task observations. Headers and bodies are otherwise returned as the app sent them, including the app's own sign-in tokens.

## Apps agents can't use

The device's **Apps agents can't use** list (Agent tab) covers traffic too. Requests don't say which app sent them, so while any app on that list is installed on the device, agents and scripts can't read the device's traffic at all: they get "app blocked" with the app's name. Let the app through (**Let agents use anyway**) or uninstall it to open traffic again. Requests from before that point stay hidden from agents. While traffic is closed, agents and scripts can't start an On demand capture, and any capture they already had ends. Molo's own apps (`dev.molo.*`) don't close traffic. Banking or password apps built into the device image do. You still see everything in the Traffic tab.

A script that can read traffic may return or log what it read. Its result, log and error are shown only to you and to tokens with **Read traffic**.

## Scripts

A script declares `needs: ["screen", "input", "traffic"]` in its `meta` and gets three functions:

```ts
// Opens the cart and reads the cart API's answer instead of the screen
let cart: unknown
await step({
  why: "Open the cart and read what the cart API answered",
  done: async () => false,
  act: async () => {
    await device.do([{ tap: "text~=Cart" }])
  },
  verify: async () => {
    const flow = await traffic.waitFor({ host: "api.example.dev", path: "/v1/cart", status: "2xx" }, { timeoutMs: 8000 })
    cart = await traffic.json(flow)
    return true
  },
})
```

- `traffic.capture(fn, filter?)` runs `fn` and returns the requests that finished meanwhile.
- `traffic.waitFor(filter, {timeoutMs?, since?})` waits (10 s by default, at most 60 s) for the first matching request after the script's latest `device.do`, and fails if none comes.
- `traffic.json(flow)` parses a request's response body.

In **On demand** mode a script that needs traffic captures for as long as it runs (at most 30 minutes). Your secrets are masked in what the functions return.
