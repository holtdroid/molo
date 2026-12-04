# Molo — instructions for coding agents

This file is the single source of rules for any AI coding agent and for human
contributors. `CLAUDE.md` only imports it. Read it fully before changing
anything.

## Read first

1. [`docs/server.md`](docs/server.md) (and [`docs/install.md`](docs/install.md) for the VPS install) — what the server does today: commands,
   configuration, owner sign-in, Molo ID, the `/api/v1` routes, what is still
   a stub.
2. [`docs/architecture.md`](docs/architecture.md) — Molo as its own repository
   on top of holtdroid's public Go packages; the target layout.
3. [`docs/plan.md`](docs/plan.md) — decisions, phases, estimates.
4. [`docs/achievements.md`](docs/achievements.md) — Molo ID, the Hub protocol,
   `MOLO_IDENTITY` and `MOLO_INTEGRATIONS`.
5. [`docs/mcp.md`](docs/mcp.md) (its first section is what is implemented), [`docs/agent-platform.md`](docs/agent-platform.md)
   (tasks, TypeScript scripts, widgets, Wallet, device queue — supersedes the skills part of mcp.md),
   [`docs/mesh.md`](docs/mesh.md) (main and sub nodes), [`design/STYLE.md`](design/STYLE.md) when the
   work touches MCP or the web panel.

If an `AGENTS.local.md` exists next to this file, read it too; it is not
committed.

## Layout

```
moloid/                 public: BIP39 phrase → HKDF → Ed25519, bech32m molo1… IDs, signing (imported by molo-hub)
hubapi/                 public: Molo Hub v1 types, counter keys, request signing (shared with molo-hub)
cmd/molo/               cobra: server, dev, provider, doctor, health, identity, owner, vars, openapi, script-host (hidden)
cmd/molo-agentd/        molo-agentd in the molo-agent container: serve, health
internal/config/        koanf: defaults, YAML, MOLO_* environment
internal/db/            goose migrations and sqlc queries (generated code committed)
internal/owner/         single-owner sign-in: setup link, argon2id password, passkeys, session cookie, rate limit
internal/identity/      the server's Molo ID: stored encrypted, env-locked, or none
internal/integrations/  MOLO_INTEGRATIONS and the achievements switch
internal/counters/      daily UTC buckets of the hubapi counter and gauge keys
internal/hub/           Molo Hub client: daily signed batch, backoff, cached state/catalog/support; hubtest is a fake Hub
internal/reminders/     support-card rules (Decide, shared cases with the web), card memory and milestones
internal/devices/       devices.Client over the provider's /v1/devices (holtdroid's Device contract; the provider is the source of truth), reconcile of always-on devices, idle sleep, screen off when nobody watches, snapshots with streamed export/import, Await (wake and wait for the agent)
internal/home/          Molo Home: the HOME stub installed on every run, the owner's home screen layout in sqlite, tasks and launchable apps of a device
internal/apps/          apps on a device: list, launch, stop, uninstall over fixed shell commands; uploads and install over the agent's ADB tunnel; launcher icons for widgets, cached in sqlite
internal/proxy/         /d/{id}/agent/*: holtdroid agentproxy to the device's run agent with the panel's route allowlist
internal/tokens/        MCP tokens mo_… and OAuth grants: one access model (capabilities from a preset assistant, viewer, automation, part of one, or the owner's own set; device allowlist; expiry), hourly access and rotating refresh tokens for grants
internal/oauth/         OAuth 2.1 authorization server for /mcp: protected resource and server metadata, dynamic client registration, code flow with PKCE and resource indicators, refresh, revoke
internal/approvals/     owner confirmations of risky steps (molo_do and device.do confirm): in memory, 10-minute expiry, wait and resume
internal/appblock/      per-device app block list: default categories (banking, passwords, molo) plus the owner's packages, in sqlite; also closes traffic to agents and scripts
internal/mcp/           /mcp: molo_help, molo_look, molo_do, molo_studio (tasks, scripts, vars, schedules, notify, widgets, wallet) over go-sdk (stateless), ui://molo MCP Apps resources, selectors, holtdroid mcpfmt and the Agent client
internal/codes/         molo_look codes and images: QR and barcodes off a screenshot (gozxing, CPU budget), image nodes of the UI tree
internal/activity/      per-device activity ring and SSE subscribers, in memory
internal/lease/         device lease (sqlite) and priority queue: one executor per device, cooperative preemption, owner pause/stop/takeover/release
internal/vars/          variables, secrets and logins (TOTP, CSV import), agents' value requests: AES-GCM from sessionKey, resolver for scripts, masking of MCP output, the activity feed and script runs
internal/studio/        studio.git (go-git plumbing): script saves with esbuild bundle, lint of the working rules, lock.json, history, plain files (widgets, wallet cards, icons)
internal/scripthost/    `molo script-host`: goja with limits, the script API table (bindings and molo.d.ts), JSON lines to the server
internal/runs/          script runs: queue for the device lease, start in the host, device.* through internal/mcp, vars/secret/login bindings with per-run masking, widget.set/wallet.update, owner.* questions, stage() and notify(), journal in sqlite
internal/tasks/         agents' persistent tasks: notes, observations (masked molo_look answers), compare, retention
internal/widgets/       widget and wallet card schema v1, validation, SVG sanitizer, codes, HTML and PNG renderers; Store: definitions in studio.git, data in sqlite
internal/traffic/       app traffic for agents: per-device mode off | on-demand | always (sqlite), capture windows up to 30 min, the agent's SetMITM, flow lists and bodies for MCP, scripts and the panel
internal/ai/             AI for scripts: OpenAI-compatible and Anthropic providers over net/http, ai.summarize/translate/classify/extract, monthly budgets, usage in sqlite
internal/agent/         the built-in agent: settings, task queue (one at a time), builtin tokens per task, history and search, budgets, egress CONNECT proxy, the provider container switch, Untrusted wrapping
internal/agentd/        molo-agentd: HTTP API for the server, Claude Code, Codex CLI, agy and fake backends as subprocesses, official installers, vendor URL+code sign-in; Client for the server
internal/scheduler/     script schedules (cron, interval) approved by the owner and bound to a studio.git commit; fires runs at schedule priority
internal/notify/        the Agents inbox: notifications from MCP agents and scripts, rate limits, muted senders, retention, OnSend hook for Web Push
internal/provider/      holtdroid provider/docker for `molo provider`, provider/fake in process for `molo dev`
internal/doctor/        `molo doctor`: host preflight checks over an injectable Env
internal/e2e/           smoke test against a running Molo (build tag e2e, scripts/e2e-lima.sh)
internal/link/          client of the molo-link sidecar socket: Dial, Listen, Trust, Status, http.Transport over a peer (mesh M0)
internal/server/        huma UI API under /api/v1, the embedded web panel, wiring (App), autocert and trusted proxies
link/                   Rust Cargo workspace: molo-link, the iroh sidecar (docs/mesh.md §3, §10)
android/molo-home/      the Molo Home stub: the Molo mark and a receiver that lists apps and draws their icons; scripts/molo-home.sh builds internal/home/molo-home.apk
web/                    web panel (web/embed.go embeds web/dist); web/openapi.json is generated by make openapi
web/src/components/motion/  shared animation primitives and timing tokens (design/COMPONENTS.md)
web/src/stories/        Storybook stories (CSF3) for components/ui, kit and motion; web/.storybook holds the config
web/vendor/device-screen/  @holtdroid/device-screen from the go.mod holtdroid version (make device-screen, committed)
scripts/device-screen.sh   copies it out of the Go module cache
images/Dockerfile       distroless non-root image, linux/amd64 + arm64; .github/workflows/release.yml pushes ghcr.io/holtdroid/molo
images/agent.Dockerfile molo-agent: debian slim, uid 10001, molo-agentd; CLIs install into its volume; release.yml pushes ghcr.io/holtdroid/molo-agent
deploy/compose.yaml     molo server + molo provider (docker.sock only there), the internal molo-agent network and the agent profile; compose.tls.yaml publishes HTTPS, compose.e2e.yaml is the e2e overlay, .env.example lists every variable
scripts/install.sh      VPS install and update: .env, session_key, molo doctor from the image, compose up, setup link (docs/install.md)
scripts/e2e-lima.sh     Molo end to end in a Lima VM (docs/e2e.md)
docs/, design/          plan, decisions and design (Russian docs, English UI); docs/guides/ user guides in English
```

Target layout and planned packages: `docs/architecture.md` §3. Create new
packages exactly there.

## Tech stack

Same as holtdroid where it overlaps; check holtdroid's `AGENTS.md` before
adding a library. Go (version in `mise.toml`), huma v2 + OpenAPI 3.1, cobra,
koanf, `log/slog`, `modernc.org/sqlite` + goose + sqlc, go-webauthn (tests:
`descope/virtualwebauthn`), golang-jwt, `golang.org/x/crypto/argon2`,
`golang.org/x/time/rate`, and for scripts `evanw/esbuild` (Go API), `dop251/goja`
and `go-git/go-git/v5`. Molo ID needs only the standard library plus the
embedded BIP39 English wordlist. Prefer the standard library or one of these
over writing a utility. Mesh is Rust in `link/`: iroh, tokio, rustls on aws-lc-rs
(post-quantum key exchange), toolchain in `mise.toml`.

Holtdroid is imported only through its public packages (`contract`,
`secrets`, `provider/docker`, `provider/fake`, …; see its `CHANGELOG.md`),
pinned in `go.mod` to a commit or tag. Secrets go through holtdroid's
`secrets` via `config.Resolve`. Develop against a local holtdroid with
`make work` (go.work is never committed); CI runs with `GOWORK=off`.
The device screen is holtdroid's `@holtdroid/device-screen`, copied from the
same Go module version into `web/vendor/device-screen` by
`make device-screen`; never edit it there.

## Hard rules

- Keep the codebase small. No speculative abstractions.
- Secrets are referenced (`env:`, `file:`, `openbao:`), never logged and never put into
  error messages. The recovery phrase is never logged; only the fact that it
  was revealed is.
- Every feature works with `database.type: memory`; data that must survive a
  restart (owner, Molo ID) lives only in sqlite, and the server says so.
- Goose migrations are append-only once pushed.
- Never put real domains, hostnames, IP addresses or ports in tracked files
  or commit messages. Use `example.dev` placeholders.
- Code comments: almost none. The *why* goes into `docs/`.

## Commands

Toolchain is pinned in `mise.toml`; prefix commands with `mise exec --` when
the shell doesn't activate mise.

```sh
make check    # openapi, sqlc, lint (Go and web), tests, build; fails if generated files changed
make test     # go test -race ./...
make lint     # golangci-lint
make fmt      # golangci-lint fmt (gofumpt, goimports)
make openapi  # web/openapi.json from the Go API — commit the result
make sqlc     # internal/db queries — commit the result
make device-screen  # web/vendor/device-screen from the holtdroid version in go.mod — commit the result
make build    # bin/molo
make storybook        # Storybook on :6006 for the web components (no network; fixtures only)
make build-storybook  # static Storybook build, part of check
make dev      # molo dev: in-memory database, holtdroid's provider/fake in process, on :8080
make work     # go.work with ../holtdroid (gitignored)
make image    # local image from images/Dockerfile
make link     # link/: release molo-link (Rust, not part of check)
make link-check  # cargo fmt --check, clippy, cargo test, and the Go test against two real sidecars; CI job link
make e2e      # scripts/e2e-lima.sh: the real stack in a Lima VM + smoke test (docs/e2e.md); not part of check
```

Before calling a task done: `make check` passes.

## Testing

- Table-driven unit tests next to the code (`_test.go`).
- The API is tested end to end in `internal/server/server_test.go` through
  `OpenApp`, a controllable clock and a virtual authenticator — extend that
  harness instead of mocking internals.
- Crypto gets fixed vectors (official ones where they exist).
- No test hits the network.
- UI is verified through types, lint and unit tests, never a headless browser. Components follow
  [`design/COMPONENTS.md`](design/COMPONENTS.md): presentational components take plain props, and each gets
  stories for long, short and empty text, many and zero items, loading and error.

## Git

- Conventional Commits, one line only (`feat(server): device wake and sleep`).
  No body, no trailers, no `Co-Authored-By`.
- PR description is empty.
- Agents never commit or push unless the human asks in the current
  conversation.

## Agents

- At most 3 parallel agents per task.

## Docs

Docs live in `docs/`. Every change to behaviour, configuration, the API or the
UI updates the docs that describe it in the same commit; grep `docs/` for the
keys, routes and defaults you touched. Docs that disagree with the code are a
bug.
