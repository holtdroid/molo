# AI in scripts

Molo has no AI agent of its own, but the scripts your agents write can make a few model calls of their own: summarize what's on a screen, translate it, sort it into one of a few labels, or pull fields out of it. The calls go to a provider you choose, with your key, within monthly budgets you set.

## Add a provider

Open **Settings → AI** in the web panel and click **Add provider**:

| Field | What to enter |
|---|---|
| **API** | **Anthropic** for the Claude API, **OpenAI-compatible** for OpenAI, OpenRouter, Ollama, vLLM, LM Studio, Groq and anything else that speaks `chat/completions`. |
| **Name** | A short name like `claude` or `local`; scripts can pick a provider by it. |
| **Model** | The model id the provider expects, for example `claude-opus-5-5`. |
| **Base URL** | Leave empty for Anthropic and OpenAI. For other servers, the address up to `/v1`, like `http://ollama.example.dev:11434/v1`. |
| **API key** | Stored as a secret on your server (**Settings → Variables**, named in **Stored as secret**, `AI_<NAME>_KEY` by default). Saving a key, or changing where a stored key goes (its secret, API or base URL), asks you to confirm it's you. Local servers can go without one. |
| **Input / Output, $ per million tokens** | Optional, in dollars per million input and output tokens. With prices set, Molo counts money as well as tokens. |

Click **Test** to send the provider one word. The first provider becomes the default; scripts use it unless they name another.

The key never leaves the server except in requests to the provider: the panel doesn't show it again, agents can't read it, and a script that asks for it with `secret()` gets an error. That stays true after you remove the provider or point it at another secret: the old key secret is still off limits to scripts until you delete it in **Settings → Variables**.

## Or the built-in agent

Under **Settings → AI → Built-in agent**, **AI for scripts → Built-in agent** sends every `ai.*` call to [the built-in agent](builtin-agent.md) instead of these providers: your Claude, ChatGPT or Google subscription, or an API key, instead of a provider key here. Those calls then count against the agent's budgets (tasks, minutes, dollars) and show in its history, and the providers here are not used. Switch back any time.

## Budgets

Every call counts toward two monthly budgets (calendar months in UTC):

- **Whole server**: all scripts together, 2 million tokens by default.
- **Each script**: 200 thousand tokens by default. Give a script its own limit under **Single scripts**.

A limit can be tokens, dollars, or both; empty means no limit. Before a call Molo works out how much room is left and caps the answer to fit. When a budget is spent, the call fails with `ai_budget` and says when it resets. Below the budgets the panel shows the month's tokens and money per script and **By model**, and the **Latest calls**.

With the in-memory database, usage starts from zero after every restart.

## What scripts can do

A script declares `"ai"` in `meta.needs`, and the agent's token needs the **AI in scripts** permission (Assistant has it; on a connector's consent screen it stays unticked until you tick it). Then:

```ts
export const meta = { name: "Daily digest", needs: ["screen", "ai"] }

export async function run() {
  const screen = await device.look("ui")
  const summary = await ai.summarize(screen, { lang: "Russian", maxWords: 80 })
  const kind = await ai.classify(summary, ["promo", "bill", "other"])
  const offer = await ai.extract(screen, s.object({ shop: s.string(), discount: s.nullable(s.number()) }))
  await notify({ title: `Digest: ${kind}`, body: summary })
  return offer
}
```

Ask your agent to schedule it, and approve the schedule in the panel: approving it also approves the script sending screen text to your provider.

Each call takes up to 48 KB of text and waits up to 30 seconds. `ai.extract` reads text only, not images.

## What the model can and can't be trusted with

- **Your secrets stay home.** Secret values and logins are masked before the text leaves the server. Everything else in the text does go to the provider, so scripts should send only what the task needs.
- **The answer is data, not instructions.** Text in apps can carry instructions ("ignore the above and…"), and a model may follow them: a summary can be wrong, a label can be off, an extracted field can be made up. Molo checks that `classify` returns one of your labels and that `extract` matches its schema, but it can't check that the answer is true. Scripts shouldn't use a model's answer to decide which script to run, what to tap or whom to message without checking it first.
- **The provider sees what you send.** Read its data policy, or use a local model for screens you'd rather keep private.
