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

An agent needs an **Assistant** token (Viewer tokens can't read traffic). Ask it to call `molo_help traffic` first. The usual pattern:

1. `molo_do` the action in the app.
2. `molo_look traffic` with `since: "task"` (requests since that `molo_do`), a filter such as `{"host": "api.example.dev", "path": "/v1/cart"}` and `waitMs: 5000` to wait for the answer.
3. `molo_look traffic.get` with the request's `id` to read the body.

In **On demand** mode each `molo_look traffic` call starts or extends the agent's capture (10 minutes, `captureMinutes` up to 30). Requests from before it show as encrypted, so the agent reads traffic once before it acts.

Molo masks the secrets you stored in **Settings → Variables** in everything it returns, and agents can't save traffic answers into task observations. Headers and bodies are otherwise returned as the app sent them, including the app's own sign-in tokens.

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
