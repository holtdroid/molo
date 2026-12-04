# Cloud and scheduled agents

An agent doesn't have to run on your computer. Cloud sandboxes and CI jobs can use Molo too, as long as they reach the server over HTTPS and get a token from a secret store.

What all of them need:

1. **A public HTTPS address** for Molo: [Make the server reachable](agents.md#make-the-server-reachable).
2. **Network access to it** from the sandbox. Many cloud agents restrict outbound traffic; add your Molo domain to the allowed list.
3. **A token of its own**, stored as a secret of that platform and exposed as an environment variable (`MOLO_TOKEN` below). Viewer if the job only reads, Automation if it runs saved scripts and reports, Assistant if it has to act. Limit it to the device the job needs and give it an expiry. Name it after the job (`GitHub Actions · promo check`) so the activity feed tells you which job did what, and revoke it when you retire the job.
4. **An MCP config that reads the variable**, never the token itself, committed to the repository the agent works in.

## Today: an LLM runs every time

Until Molo has saved scripts and schedules of its own (*coming soon*: `molo_studio`), a scheduled job means the agent runs from scratch each time: it reads the screen, decides and acts with an LLM on every run. That works, but it costs model usage per run and can take a different path through the app each time. Keep the prompt precise (which app, which screen, what to report) and give it a Viewer token when the job only reports.

*Coming soon:* the cloud agent writes and fixes a script once, Molo repeats it on its own schedule without an LLM, and the agent is only called when the script breaks.

## Claude Code on the web and routines

Claude Code on the web and its scheduled routines run in a cloud environment with your repository checked out, and in a session with one repository they load the project's `.mcp.json`:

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

In the environment settings, add `MOLO_TOKEN` as an environment variable, set **Network access** to **Limited** and add your Molo domain to **Allowed domains**. Everyone who can use the environment can read its variables, so keep the token in an environment of your own. A routine's prompt can then be one of the [examples](agent-examples.md), with the result reported back in the session.

## Codex cloud

Codex cloud tasks run in a container built from your environment settings, and agent internet access is off by default. If your Codex setup supports MCP servers in cloud tasks, configure Molo as in [Codex CLI](agent-clients.md#codex-cli), add `MOLO_TOKEN` as a secret and your Molo domain to the internet access allowlist. Check Codex's current documentation first: cloud tasks and the CLI don't always support the same features.

## GitHub Actions on a cron

A workflow that runs Claude Code headless every morning. The repository holds `.mcp.json` (as above) and the prompt; `claude -p` loads the project's `.mcp.json` without the approval prompt it shows interactively. `ANTHROPIC_API_KEY` and `MOLO_TOKEN` are repository secrets.

```yaml
name: Daily promo check
on:
  schedule:
    - cron: "0 7 * * *"
  workflow_dispatch:

jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@v4
      - run: npm install -g @anthropic-ai/claude-code
      - name: Ask the agent
        env:
          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}
          MOLO_TOKEN: ${{ secrets.MOLO_TOKEN }}
        run: |
          claude -p "$(cat prompts/daily-promo.md)" \
            --allowedTools "mcp__molo__molo_help,mcp__molo__molo_look,mcp__molo__molo_do" \
            > report.md
          cat report.md >> "$GITHUB_STEP_SUMMARY"
```

- `--allowedTools` lets the headless agent call Molo without asking; list only `molo_help` and `molo_look` for a read-only job and give it a Viewer token.
- The report ends up in the run summary. Sending it elsewhere (email, chat) is up to the workflow.
- The same works with any MCP client that runs headless, for example `codex exec` with the `[mcp_servers.molo]` config from [Codex CLI](agent-clients.md#codex-cli).
- The runner reaches Molo over the public internet, so the server needs a public HTTPS address.

## A plain cron job

On any machine with Claude Code installed, with the same `.mcp.json` in `~/molo-jobs`, `crontab -e`:

```
0 7 * * * cd ~/molo-jobs && MOLO_TOKEN=mo_… claude -p "$(cat prompts/daily-promo.md)" --allowedTools "mcp__molo__molo_look,mcp__molo__molo_do" >> reports.log 2>&1
```

Prefer reading the token from a file only you can read over writing it into the crontab.

## Keeping it safe

- Every run shows up on the device's **Agent** tab under the token's name. Look at it now and then, especially after changing a prompt.
- **Pause** on the **Agent** tab stops all agents on that device until you resume, including scheduled ones; **Revoke** in **Settings → MCP access** stops one token for good.
- A token in CI is readable by anyone who can change the workflow. Use a Viewer token when you can, and a separate token per repository.
