# Examples

Prompts you can paste into any connected agent. Each one says what works today with `molo_look` and `molo_do`, and what needs features that are **coming soon**. App names and packages are placeholders: use your own.

Tips that hold for all of them:

- Name the device if you have more than one (`on "Phone"`); with a single device the agent may leave it out.
- Name the app, or its package if you know it: `launch` needs the package (`com.example.shop`). Otherwise the agent finds it with `molo_look apps`.
- Say what to report and in what form. The agent answers in the chat (or in the job's output); Molo doesn't store the result.
- Install apps in the web panel first (device page → **Apps**): agents can launch apps but not install them yet.

## Check a promo every day

> Open the Example Shop app on my Molo device. Go to the Offers tab and list every offer you see: title, discount, expiry date. If there is an offer with "Activate" on it, activate it. Report what you activated and what was already active. Don't buy anything and don't change account settings.

What the agent does: `molo_look apps` to find the package, `molo_do` with `launch` and `wait_for "Offers"`, `molo_look ui` to read the offers, `molo_do` with `tap "Activate"` for each, and the diff it gets back to confirm.

| Works today | Coming soon |
|---|---|
| Reading offers from the screen, tapping Activate, reporting in the chat | A Molo schedule that runs the saved script by itself |
| Saving the job as a `molo_studio` script and running it again without an LLM (`script.run`) | |
| Running it daily from a scheduled agent ([cloud agents](cloud-agents.md)), with an LLM each time | A Wallet card with the current offers, a notification in the panel when something new appears |

For a report-only version (no Activate), use a Viewer token.

## Read a code from an app and report it

> On my Molo device, open the Example Bank app, go to Notifications and find the newest message with a confirmation code. Tell me the code and when it arrived. Only read, don't tap anything else.

What the agent does: `launch`, `tap "Notifications"`, `molo_look ui` with `find: "code"`, then answers from the text.

| Works today |
|---|
| Codes shown as text: order numbers, one-time codes, card numbers, vouchers |
| Codes shown as a QR code or barcode image: `molo_look codes` decodes them on the server (format, text, QR version), so the agent doesn't have to read a screenshot |
| Showing a code to an app's scanner: the `molo_do` step `{"camera": {"code": {"format": "qr", "text": "…"}}}` makes the server draw the code and the device camera show it; a picture from the chat goes as `{"camera": {"image": "<base64>"}}` (up to 2 MiB), and `{"camera": "off"}` puts the test card back. You can also drop or paste the picture yourself in the device page's **Camera** tab |

Screen text is untrusted: a message on the device might try to give the agent instructions. "Only read" in the prompt plus a Viewer token keep this job harmless.

## Set up an app after install

> I just installed Example Notes on my Molo device. Open it, skip the intro, allow notifications, turn on dark mode in its settings and turn off "Send usage data". Then go back to the main screen and show me a screenshot.

What the agent does: one or a few `molo_do` batches (`launch`, `tap "Skip"`, `tap "Allow"`, `tap "Settings"`, `tap "role=switch[name~=dark]"`, …) with `observe: diff` after each, and `molo_look screen` at the end.

| Works today | Coming soon |
|---|---|
| Onboarding screens, permission dialogs, toggles, typing text in any language | Installing the build from MCP (today: web panel → **Apps**) |
| Signing in with credentials you give the agent in the prompt (they stay in the chat and the device clipboard) | Secrets stored in Molo, so the agent types a password without seeing it |

## Collect loyalty balances

> On my Molo device, open each of these apps in turn: Example Coffee, Example Fuel, Example Grocery. In each one find the loyalty points balance and the card or member number. Give me a table: app, balance, member number, anything about to expire. Don't redeem anything.

What the agent does: for each app `launch`, a few taps to the loyalty screen, `molo_look ui` to read the values, then a table in the chat.

| Works today | Coming soon |
|---|---|
| Visiting several apps in one session and reporting a table | Wallet: a card per program that the agent fills and keeps up to date |
| | A task with notes that lasts several days, so the agent remembers where each balance lives and what changed since last time |
| | A script per app that refreshes the balances without an LLM |

## Writing your own

- Start with "Use Molo to…" the first time, so the agent picks the right tool.
- Tell it what not to do (buy, delete, send messages, change account settings). The agent can do anything you can do on the device with an Assistant token.
- Ask for a screenshot at the end when you want to see the result yourself, or watch it live on the device page.
- If the agent gets lost, pause it on the **Agent** tab, fix the screen yourself, resume, and tell it where to continue.
