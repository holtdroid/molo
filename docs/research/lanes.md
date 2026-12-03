### LANE reuse
# Codebase reuse map: a personal edition of holtdroid ("eternal devices")

Scope: what in `holtdroid` (HEAD `29e8568c`) can carry a single-owner, Docker-only product with long-lived devices and native clients, what gets in the way, and how to package it.

## 1. TL;DR

- **About 55–65% of the server side already exists**: the Docker runtime, the session spec, the streaming bridge, camera, microphone, clipboard, GPS, app-data export, MCP, passkeys, tokens and the in-process provider wiring. **Almost none of the client side exists.** That covers native iOS and Android apps, an in-guest companion APK (IME, notifications, document provider), a sensor HAL, push and the relay.
- **The core conflict is in the data model, not the code.** Today everything assumes `session = one APK under test, ephemeral, reaped`. That shows up in `contract.CreateSession` (`ArtifactRef` and `Package` are `minLength:1`), the agent boot sequence (it downloads and installs the APK, then watches that one package), `provider-docker` (it deletes the `/data` volume on Delete), and the api reaper (idle 30 min, TTL 8 h).
- **Recommendation: build it in the same repo and the same Go module.** Add a new **"device" kind of session** with `persistent: true` to the existing contract and `provider-docker`, an all-in-one subcommand **`holtdroid personal`** (api with a personal profile plus in-process `provider-docker`), a separate web entry, and a separate compose file. Do **not** fork a second backend repo or binary. Put the native apps, the guest companion APK and the push relay in **separate repos**, the same pattern as `holtdroid-webview` and `holtdroid-sync` (decisions #43, #62). The relay may be a subcommand (`holtdroid relay`) of the same binary.
- **Rough total for a credible v1**: about 30–40 engineer-weeks. Backend and image work is about 10–13 of that. The native iOS and Android clients are 14–18. The companion APK and sensor HAL are 4–6, and relay/push is 2–3.

## 2. Existing building blocks (file-level)

| Block | Where | Notes |
|---|---|---|
| Docker runtime for redroid | `internal/provider/docker/docker.go` (1226 LOC), `client.go` (Engine API v1.44 over plain `net/http`), `state.go` | `[vpn ->] android -> agent` topology. Unprivileged mode (`CapDrop ALL` + 22 caps + `MKNOD`, seccomp + `userfaultfd`, device cgroup rules for binder and loop) needs no NRI (decision #207). Async image pull. Session state lives in immutable container labels; `stateFile` holds `lastActivity` and maintenance. |
| Runtime-neutral spec | `internal/session/spec.go`, `screens.go`, `devices.json`, `seccomp_linux.go` | Screens, boot args, agent env (`AgentEnv`), arch-aware ABIs, GPU `guest` fallback (#208). Imports `internal/agent` and k8s `apimachinery/resource` (only for `DataSize`). |
| Provider contract | `internal/contract/provider.go:12` | `Capabilities/Capacity/List/Create/Get/Delete/Touch/Install/Inventory/SetMaintenance`. **No Stop/Start/Snapshot.** |
| In-process provider wiring | `api.WithProvider(name, p)` (`internal/api/server.go:90`), used by `devCmd` (`cmd/holtdroid/commands.go:271`) | `holtdroid dev` already runs api, provider and ssh-gateway in one process. That is the template for `holtdroid personal`. |
| Screen and touch | `internal/agent/scrcpy.go` (WS bridge `/display/scrcpy`, `/display/audio` Opus; codec/maxSize/fps/bitrate query params; shared encoders #220–#224); `web/src/lib/scrcpy.ts` (Tango) | Real multi-touch, keys and the control socket already go through scrcpy. A native client can speak the same scrcpy protocol over the same WebSocket. |
| Keyboard | Decision #36: scrcpy inject-text (Latin only) plus a UHID virtual USB keyboard | IME composition is not forwarded (#34). Not enough for "native client keyboard". |
| Camera | `internal/agent/camera.go` (`/camera/browser`: JPEG frames over WS → ffmpeg → I420 over `@holtdroid-camera`); camera HAL in holtdroid-redroid (#155) | Reusable as is for native clients, which send JPEG frames. **One LIMITED back camera only**: no front camera. |
| Microphone | `internal/agent/microphone.go` (browser PCM over WS → `Mic.java` AudioPolicy loop-back, #146) | Reusable as is. |
| Clipboard | `internal/agent/clipboard.go`, `images/session/Clip.java` (#36, #126) | Reusable as is. |
| GPS (real or fake) | `images/session/Geo.java` (test providers via `ILocationManager`), `PUT /v1/network/location`, routes (#98–#100), geomap proxy (`internal/api/geomap.go`) | Reusable. "Real location" just means the client streams its own fixes into the same call. |
| Device controls | `internal/agent/device.go` (`wm density`, rotation, dark mode, locale/time zone, battery, radios #101) | Reusable. `wm size` is only read today, never set. |
| App launch and deep links | `POST /v1/app/open` (`appOpen`), `internal/agent/launcher.go`; icons from `internal/apk` (incl. vector icons, #63) | The base for phone shortcuts and widgets once there is a "list installed apps" endpoint. |
| Per-app backup | `internal/agent/appdata.go` (tar export/restore with uid rewrite), `internal/api/appdata.go` (#144) | Per-app only. Not a whole-device snapshot. |
| MCP | `internal/api/mcp*.go` (`holtdroid_discover/inspect/act`, #205), `internal/mcpfmt` | Reusable. `sessions.launch` and artifacts need a "device" variant. |
| Auth | `internal/auth/auth.go` (modes `anonymous`, `password`, `oidc`, `header`, `none`, `users`); passkeys in `internal/users/passkeys.go` (go-webauthn); scoped access tokens `internal/api/tokens.go` (`ScopeMCP`/`ScopeAPI`/`ScopeWebDriver`) | `password` mode plus tokens is almost the personal model already. See §5 for passkeys and native apps. |
| Device-key enrollment pattern | `internal/contract/control/`, `internal/connect/` (CA-signed certs, refresh) | A good model for pairing native clients with a QR code plus a per-device key. |
| SQLite and Litestream | `internal/db` (#22, #102) | Personal mode should require `database.type: sqlite`: device registry, push subscriptions, snapshot index. |

## 3. Feature-by-feature verdict

Legend: **R** = exists and reusable as is · **C** = exists, needs change · **N** = new.

| Product feature | Verdict | What / where |
|---|---|---|
| Plain Docker on any VPS | **C** | `provider-docker` works. Wanted: unprivileged mode by default (`redroid.privileged: false`), `redroid.gpu: ""` (VPSes have no `/dev/dri`, so software `guest` rendering, which is CPU-heavy). **Host kernel needs binderfs** (`CONFIG_ANDROID_BINDERFS`). Many cloud kernels ship it only in `linux-modules-extra` (Ubuntu), and some VPS kernels (OpenVZ/LXC VPSes, some managed kernels) can't load it at all. An installer preflight is new. |
| Single owner, password or passkey | **C** | `auth.mode: password` exists. Passkeys exist only inside `users` mode, so they need extracting into a single-owner variant (see §5). |
| Latest Android only | **R/C** | `session.DefaultImage` is `holtdroid-redroid:15`, and 16 exists. Hide the version picker. Upgrading an existing `/data` to a newer image is untested (**unverified**); take a snapshot first. |
| Eternal devices, persistent `/data` | **C** (core) | `startContainers` creates a named volume per session (`docker.go:851`), and `removeSessionResources` deletes it (`docker.go:1080-1090`). Needed: volume keyed by **device id**, not session id; a Stop that keeps the volume; a Start that reattaches it; container `RestartPolicy` `unless-stopped` for always-on (today `"no"`, `docker.go:865,921,992`). |
| Always-on vs start on demand | **N** (contract) | Add `StopSession`/`StartSession` (or `PUT /v1/sessions/{id}/power`) to `internal/contract/provider.go`. The reaper (`internal/api/run.go:55`) must *stop* idle on-demand devices, never Delete them, and skip always-on ones. Start on demand needs a "wake on connect" path in the proxy. |
| Snapshots, rollback, no full disk | **N** | See §6. `appdata.go` covers per-app only. |
| Browser client | **C** | Reuse the session page's screen, keyboard, camera and microphone components. Needs a new, minimal shell: a separate Vite entry or route tree in `web/` without the dock, apps, recordings and so on. |
| Native iOS/Android clients (not webview) | **N** | Separate repos. Speak the scrcpy protocol over `/s/{provider}/{id}/display/scrcpy` (H.264 → VideoToolbox / MediaCodec), Opus audio, JSON REST from the OpenAPI spec (`make openapi` already emits `web/openapi*.json`, so Swift and Kotlin clients can be generated). |
| Client's native keyboard (incl. IME, emoji, CJK) | **N** | scrcpy inject-text is Latin-only. Needs a **guest IME APK** that reports focus and `EditorInfo` (input type, action, show/hide) to the agent, and takes `commitText`/`setComposingText`/`deleteSurroundingText` from the client. The client shows or hides its own keyboard on those events. This is the single most important UX piece. |
| Screen adapts to client resolution | **C** | Screen size is fixed at boot (#82). `max_size` only scales. Options: `wm size WxH` + `wm density` per active client (cheap; whether redroid accepts a size override that differs from the boot framebuffer is **unverified**, test it), or restart with a new `redroid_width/height` (slow; on-demand devices could do it at start). scrcpy 3.x virtual displays (`new_display`) are an option, but apps on secondary displays misbehave (**unverified** on redroid). |
| Camera (client) | **R/C** | The `/camera/browser` WS protocol is reusable by native apps. Front camera, plus switching between front and back, is **N** in the HAL (#155 publishes one back camera). |
| Microphone (client) | **R** | `microphone.go` + `Mic.java`. |
| Accelerometer and gyro | **N** | redroid has no sensors HAL. The pattern exists: a HAL fed over an abstract socket by the agent, like the camera (#155). Build `android.hardware.sensors` (AIDL) in holtdroid-redroid plus `/sensors/client` WS in the agent. Auto-rotation then follows the sensor instead of `user_rotation` (`device.go:1040`). |
| Native file/photo pickers | **N** | A guest **DocumentsProvider** ("Client device" root) in the companion APK. On `openDocument` it asks the agent to ask the client, the client opens its native picker and streams the file back. Cheaper interim: an "upload to Downloads plus media scan" button (agent `adb push`, already possible through `adb.go`/`/v1/adb/run`). |
| All touch gestures | **R** | scrcpy multi-touch. Pinch, rotate and multi-finger work. |
| Real or fake geolocation | **R/C** | `Geo.java` + `/v1/network/location` + routes. Add a client-streamed mode with throttled updates. Note the VPN geo-follow (`followLocationGeo`) is unrelated and should be off. |
| No screen recording | **R** (disable) | `recordings.enabled: false`. Hide `/v1/recording` in the proxy for personal mode. |
| MCP | **C** | `internal/api/mcp*.go`. Replace `sessions.launch {artifact}` with `devices.start/stop/list`. Keep the inspect and act tools. Token scope `mcp` exists. |
| Notifications when the client is closed | **N** | Guest `NotificationListenerService` (companion APK) → agent → api → Web Push (VAPID, RFC 8291 payload encryption is already end to end to the browser; e.g. `SherClockHolmes/webpush-go`) and → maintainer's relay → APNs/FCM (`sideshow/apns2`, FCM HTTP v1). For E2E, encrypt with a per-client public key enrolled at pairing, so the relay sees an opaque blob plus a push token only. Interim hack: poll `dumpsys notification --noredact` (fragile). **Hard limit: a device that is stopped (on-demand mode) produces no notifications.** "Notifications while off" only works for always-on devices. Say so in the product. |
| Several devices on several servers | **C/N** | One server already handles N slots (`Slots`, `Names`). Multi-server is a pure client concern: a list of paired servers. Nothing server-side beyond pairing. |
| Phone home-screen widgets and app shortcuts | **N** (client) + **C** (server) | Server: `GET /v1/apps` (installed launchable packages + icons; icons can come from `pm path` → pull base.apk → `internal/apk`) and a deep link that starts the device if needed, then `appOpen`. Client: iOS WidgetKit / App Intents, Android pinned shortcuts / Glance widgets. |
| Install any apps, alternative stores | **C** | Users need a normal launcher and normal `adb install`/APK sideload from the client. The single-package lifecycle has to go (see §4). |
| GApps (optional) | **N** (image) | Not in holtdroid-redroid. Community prior art: [ayasa520/redroid-script](https://github.com/ayasa520/redroid-script) (MindTheGapps, LiteGapps, OpenGapps, Magisk, libndk) and prebuilt images like [whojk/redroid](https://hub.docker.com/r/whojk/redroid/tags) (Android 13/14 MindTheGapps). A redroid device is not Play-certified, so the user must register the GSF id, and Play Integrity / banking apps will fail (**unverified** per app). Ship it as an opt-in image variant (`holtdroid-redroid:16-gapps`). Never default, and never shipped inside the store apps (licensing). |
| Light, fast boot | **R** | 5–11 s `boot_completed`, ready in 14–16 s (status.md, #213/#218). Persistent `/data` makes second boots faster still: no first-boot setup. But see the dexopt note in §4. |
| Hide "Android" in UI and branding | **C** | holtdroid-redroid overlays already replace the wallpaper and launcher search (#126). The client and web shell are new anyway. The guest's Settings will still say "Android" (unavoidable without deeper rebranding). |

## 4. What in the current design conflicts with eternal devices

1. **Session = one APK.** `CreateSession.ArtifactRef/Package minLength:1` (`internal/contract/types.go:165-166`). The agent always downloads `ArtifactURL` (`internal/agent/agent.go:374`), installs it, then `Watch`es that package (`agent.go:487`). `PlacesHome` + `redroid.Home(pkg)` wipe the home screen down to one icon (`internal/agent/redroid/redroid.go:133`, #126). Fix: `kind: device` (no artifact). The agent skips `run()`'s install branch and the home edit and runs only the device services: screen, clipboard, camera, mic, location, controls.
2. **Reaper deletes.** `internal/api/run.go:69-93` deletes on idle (30 min) or TTL (8 h, `config.go:191-193`). Fix: per-device `power: always|onDemand`. onDemand → Stop (keep the volume). Always-on → exempt. No TTL for devices.
3. **Volume lifecycle.** Per-session volume removed on Delete (`docker.go:1080`). Fix: device-scoped volume, labelled `holtdroid.device=<id>`, removed only by an explicit "delete device" with confirmation.
4. **"Quiet" redroid image.** holtdroid-redroid "leaves unused system packages out of user 0" (status.md, #223 entry) and blanks the Launcher3 search container (#126). A consumer device needs DocumentsUI, Gallery/Photos, Contacts, possibly a browser and so on. Which packages are removed is **unverified** (it's in the holtdroid-redroid repo). Fix: a "full" image variant or a boot flag that `install-existing`s them.
5. **Dexopt `skip`** (`session.DefaultRedroid().Dexopt = "skip"`, #213). Fine for ephemeral tests, bad for a long-lived phone: apps stay interpreted and JIT-only. Fix: `speed-profile` and let background dexopt run, at least for persistent devices.
6. **Frida everywhere.** frida-server as root, spawn watching, WebView DevTools (`agent.go` devtools, `frida.go`). Unneeded and a risk on a consumer box. Build or run the agent without it (the `nofrida.go` build path already exists).
7. **Root ADB shell for viewers** (`redroid.Shell` policy, `/v1/adb/run`, SSH gateway with ADB). On a VPS with unprivileged redroid this is less catastrophic than privileged (#82/#83: root in a privileged container = root on the node). **Personal mode must force `privileged: false`** and keep ADB reachable only through the authenticated proxy.
8. **MITM / VPN sidecar / DNS / connections / recordings / pixel perfect / webdriver / scripts / sources / APK cache / uploads / audit UI.** None of these are needed. They are all config-gated or proxy-reachable. Personal mode should turn them off and **refuse their agent routes in `internal/api/proxy.go`**, so the native app attack surface stays small.
9. **Agent restart = reinstall** (#35 consequence). `Resume` (`agent.go:76`) already skips install on restart. Device kind must always behave like `Resume`.
10. **Encoder per viewer at software rendering on a VPS.** With `guest` GPU mode and software H.264, one active viewer costs about 1 core (#220–#224 measurements). Fine for one owner. Cap viewers and maxSize by default.
11. **`internal/session` pulls `internal/agent` and k8s `apimachinery`** (`screens.go` imports). Acceptable inside one binary. Don't fork it.
12. **Passkeys are bound to the RP id (hostname)** (AGENTS.local note on the domain move). For self-hosted servers on arbitrary domains, native-app passkeys need Associated Domains / Digital Asset Links baked into the store app per domain, which is impossible for unknown user domains. Native apps must not depend on passkeys (§5).

## 5. Auth recommendation (single owner)

- **Server bootstrap**: on first start, print a one-time **setup link** to logs, like the existing "first admin" link in users mode. It registers a **passkey** for the web UI (go-webauthn already in `internal/users/passkeys.go`; extract a `users`-free single-owner store in SQLite) plus an optional password fallback (existing `password` mode code, Argon2/bcrypt hash, rate-limited).
- **Native clients**: pair with a **QR code** from the web UI. The QR holds the server URL, a one-time code and the server cert pin. The app generates a device keypair (Secure Enclave / Android Keystore) and enrolls it. The server stores the public key and issues short-lived scoped tokens (extend `internal/api/tokens.go` scopes with `device`). This mirrors `internal/contract/control` enrollment. It is revocable per phone and needs no passkey RP association.
- **MCP**: existing scoped access tokens.

## 6. Snapshots without killing the disk

The current state is per-app tar only (`appdata.go`). For whole-device snapshots:

- **Consistency**: snapshot only a stopped `android` container (on-demand devices are stopped anyway). For always-on devices: stop for about 10–20 s, then start again (boot 5–11 s). Do not snapshot a live `/data`: SQLite DBs of apps would tear.
- **Storage**:
  1. **Preferred (any host FS, incl. ext4, the VPS default)**: file-level **hardlink snapshots** (`rsync --link-dest` semantics in Go, about 300–500 LOC). Unchanged files, including large `/data/app/*/base.apk`, odex and media, share inodes. Android writes are mostly rename-replace, so earlier snapshots stay immutable. To be safe, copy any file whose size or mtime changed and never write into snapshot inodes.
  2. **Opportunistic**: reflinks (`FICLONE`) on XFS/btrfs give block-level copy-on-write for big changing files.
  3. Off-box backups: export a snapshot as a tar.zst stream (reuse `streamExport` style) to S3 via `internal/storage`. Optionally dedup with restic/kopia as an external tool. Avoid embedding kopia: it is a heavy dependency.
- **Guard rails**: a quota per device (sum of unique blocks: `du` counting each inode once), retention (N daily, M weekly), refusal to snapshot when free space < X% + estimated delta, an auto snapshot before image upgrades, and a "restore = new volume, keep the old one until confirmed" flow.
- Docker named volumes live under `/var/lib/docker/volumes/...`. For hardlinks the snapshot dir must be on the same FS. Simplest: bind-mount a host dir (`/var/lib/holtdroid/devices/<id>/data` + `.../snapshots/`) instead of named volumes for persistent devices. `provider-docker` runs as root with `docker.sock`, so it can manage that dir.

## 7. Packaging recommendation

**Same repo, same Go module, same binary and image, new profile.** Not a new provider and not a fork.

- `provider-docker`: add persistent devices (`CreateSession.Kind = "device"`, `Persistent`, `Power`), plus `Stop`/`Start`/`Snapshot*` in `internal/contract/provider.go`. Update `design/contracts.md` and add a conformance test. The emulator (k8s) provider can return `ErrUnsupported` at first.
- `holtdroid personal` subcommand: api (`api.WithProvider("local", dockerProvider)` in process, like `devCmd`), personal config defaults (auth single-owner, sqlite required, recordings/sources/mitm/vpn/devtools/webdriver/ssh off, proxy route allowlist), and the new web entry.
- `deploy/personal/compose.yaml`: one service plus the `docker.sock` mount (and an optional Caddy for TLS). An install script preflights binderfs, cgroup v2 and free disk.
- `holtdroid relay` subcommand (or a tiny separate repo): receives `{pushToken, ciphertext}` from servers it doesn't trust, forwards to APNs/FCM, rate-limits per server key. Holds no content.
- New repos:
  - `holtdroid-companion` (Kotlin guest APK: IME, NotificationListener, DocumentsProvider, maybe a share target), preinstalled by holtdroid-redroid as a priv-app.
  - `holtdroid-ios` (Swift).
  - `holtdroid-android-client` (Kotlin).
  - Sensor HAL and the GApps/"full" image variants go in the existing `holtdroid-redroid` repo.
- Why not a separate backend: about 60% of the value is `internal/agent` + `internal/session` + `provider-docker` + `internal/api` proxy/MCP. A fork would diverge within weeks (AGENTS.md "keep codebase small", #207 rationale "so the two providers cannot drift"). Branding can differ (a separate product name, store listings, landing page) without a separate backend.

## 8. Plan and effort (engineer-weeks)

| Phase | Content | Est. |
|---|---|---|
| P0 | Contract: device kind, persistent volume, Stop/Start, reaper semantics; agent "device mode" (no APK, no home edit, `Resume` semantics, no Frida); `holtdroid personal` + compose + preflight | 3–4 |
| P1 | Single-owner auth (passkey + password + QR pairing + device keys); personal web shell reusing the screen components; proxy allowlist | 2–3 |
| P2 | Image: "full" package set, `speed-profile` dexopt, latest Android only, optional GApps variant (opt-in, docs on GSF registration) | 2–3 |
| P3 | Snapshots: hardlink/reflink engine, quota and retention, restore-to-new-volume, S3 export | 2–3 |
| P4 | Companion APK: IME bridge + agent WS + web client support; NotificationListener; DocumentsProvider picker | 4–5 |
| P5 | Sensors HAL (accelerometer, gyro, maybe rotation vector) + agent WS; front camera in the HAL | 2–3 |
| P6 | Push: Web Push (VAPID) in the api; E2E envelope; relay with APNs/FCM | 2–3 |
| P7 | iOS native client (scrcpy decode, input, IME bridge, camera/mic/location/sensors upstream, multi-server, widgets/shortcuts, push) | 8–10 |
| P8 | Android native client (same) | 6–8 |
| P9 | MCP device tools, `/v1/apps` + icons, deep-link wake, docs | 1–2 |

## 9. Risks

- **Store moderation (verify with the store-policy lane)**: Apple's remote-desktop and code-execution rules (guidelines 4.2.7 and 2.5.2). A generic remote-OS client that installs arbitrary apps can be read as "app store inside an app". Positioning as a dev tool helps, but **unverified**. Keep app install out of the iOS client UI (do it via the web/adb) if needed.
- **VPS kernels**: no binderfs on many images or providers. That is a hard blocker for "any VPS". Needs a compatibility list plus preflight.
- **CPU-only rendering and encoding on a VPS**: the UI is OK, but WebGL and games are slow. About 1 core per active stream.
- **GApps**: uncertified device, Play Integrity fails, legal grey zone for redistribution. Keep it user-opt-in and user-built.
- **Persistent root-capable container on a public VPS**: unprivileged mode only. ADB and agent never exposed directly. Updates of redroid images over an existing `/data` are untested.
- **Notifications for stopped devices are impossible.** On-demand mode trades notifications for RAM and CPU.
- **Scope creep in the agent**: the device mode must share code, not grow `if personal` branches everywhere. Gate it at the contract (kind) and config level.

Sources: [ayasa520/redroid-script](https://github.com/ayasa520/redroid-script), [whojk/redroid tags](https://hub.docker.com/r/whojk/redroid/tags), [lwch/redroid-gapps](https://hub.docker.com/r/lwch/redroid-gapps).

### LANE runtime
# Lane: running the guest OS on any VPS

## TL;DR
- **It runs on any KVM-based VPS without nested virtualization.** redroid needs only the host's kernel with binder, so it works on Hetzner, DigitalOcean, OVH, Vultr, AWS, Oracle and similar VMs. It **cannot run on LXC, OpenVZ or Virtuozzo "VPS"** (no module loading, shared kernel). It cannot run on Docker Desktop or OrbStack either (no binderfs, already noted in decision #208), or on gVisor/Firecracker-style PaaS with their own kernels (unverified, but almost certainly no binder).
- **Ubuntu is the supported host OS.** The binder kernel module ships in `linux-modules-extra-$(uname -r)` for generic and every cloud flavour (aws/gcp/azure/oracle). Binder was enabled for AWS kernels in 2020 (Launchpad #1876165). One gap is reported: arm64 aws modules-extra was missing for at least one 5.15 build (Launchpad #2028275, unresolved).
- **Debian 12 and 13 have a gap with our current code.** I checked the `debian/6.1/bookworm` and `debian/6.12/trixie` kernel configs on salsa:
  - The amd64 and arm64 configs set `CONFIG_ANDROID_BINDER_IPC=m`, but `CONFIG_ANDROID_BINDERFS` is not set anywhere. A 2023 debian-kernel thread says BINDERFS=y breaks building binder as a module.
  - The cloud flavour configs (`config.cloud-*`) add nothing, so they inherit `=m` (layering inferred, unverified on a live box).
  - `internal/session/devices.go` and the Lima template both depend on **binderfs** (they mount it and parse the dynamic major from `/proc/devices`). So a stock Debian host very likely fails today.
  - Options: (a) document "Ubuntu 22.04/24.04 only"; (b) add a fallback to legacy static devices (`modprobe binder_linux devices=binder,hwbinder,vndbinder`, then pass `/dev/{binder,hwbinder,vndbinder}`), which is how Waydroid runs on Debian (~1 ew including tests); (c) a DKMS module (avoid it: it breaks on kernel updates).
  - `debian/latest` (sid, 6.18) builds `CONFIG_ANDROID_BINDER_IPC_RUST=m`. Whether Rust binder plus binderfs works with redroid is unverified.
- **Ashmem is not needed.** holtdroid-redroid 16 already answers ashmem ioctls on memfd through a shim (decision #171), and upstream recommends `androidboot.use_memfd`. On mainline kernels from 5.18 on (no ashmem) only binder(fs) and `userfaultfd` are hard requirements. Debian sets `CONFIG_USERFAULTFD=y`.
- **`mac80211_hwsim` should be optional in the consumer edition.** It is `=m` in Debian and in modules-extra on Ubuntu. Keep simulated Wi‑Fi when it is present and degrade to ethernet-only when it is not (some apps check Wi‑Fi). This needs a small change if provider-docker currently assumes it.
- **Recommended guest: Android 16 64-bit-only** (holtdroid-redroid `16` with `KERNEL_COMPAT` shims), with Android 15 kept as a "compat" image. Upstream redroid publishes `16.0.0-latest` and `16.0.0_64only-latest` for amd64 and arm64. Android 17 is only in a fork (Nredroid, unverified), so don't plan on it.
- **Prefer arm64 VPS** (Hetzner CAX on Ampere Altra, Oracle A1, Graviton) for the consumer product:
  - Consumer apps are ARM-native, so they run natively with no translation layer.
  - On x86_64, ARM-only apps need `libndk_translation` or `libhoudini`. Those are **proprietary Google/Intel binaries** that redroid images bundle. That is a redistribution and legal risk for a product we promote, and it costs CPU.
  - Limits: arm64 hosts can't run `armeabi-v7a`-only apps (rare now) or `x86_64`-only apps.
  - AArch32 EL0 exists on Neoverse N1 (Altra, Graviton2) but not on Graviton3/4 or AmpereOne (from memory, unverified). Irrelevant, since we ship `_64only` on arm64 anyway (#208).
- **Play Integrity is a hard wall.** Since May 2025 every verdict, including `MEETS_BASIC_INTEGRITY`, requires hardware-backed key attestation on Android 13+. A container device will never pass. Banking apps, Google Wallet, many games and some streaming or social apps will refuse to run. This is the strongest argument for the "developer test device" positioning and against marketing it as a phone replacement.

## 1. Host compatibility matrix

| Host | Works | Notes |
|---|---|---|
| Ubuntu 22.04/24.04 generic, `-aws`, `-gcp`, `-azure`, `-oracle` (KVM/Xen HVM VPS) | **Yes** | `apt install linux-modules-extra-$(uname -r)`, then `modprobe binder_linux` and mount binderfs. Re-check after kernel upgrades: modules-extra must match the new kernel. Some arm64 aws builds were missing modules-extra (Launchpad #2028275). |
| Hetzner Cloud CX/CPX/CAX, DigitalOcean, Vultr, OVH Public Cloud, Linode with Ubuntu images | Yes (expected) | These are KVM VMs with stock distro kernels. Exact kernel flavour per provider is unverified; the preflight decides. |
| Debian 12/13 stock | **No with current binderfs code**; yes with a legacy-devices fallback | `BINDER_IPC=m`, no `BINDERFS`. |
| Arch `linux-zen`, Fedora (if the module exists) | Yes | Already in the docs. |
| Oracle Cloud Always Free A1 (4 OCPU / 24 GB, Ampere) | Yes (Ubuntu image), high value | Free tier fits 3–4 devices. Oracle reclaims idle free instances: always-on keeps it busy enough (unverified policy detail). |
| AWS Graviton 3/4 | Yes, 64-bit only | Already handled by `_64only`. |
| LXC, OpenVZ, Virtuozzo, "container VPS" | **Impossible** | No kernel modules. Detect with `systemd-detect-virt -c`. |
| Docker Desktop, OrbStack, Colima default, WSL2 | No | Use a Lima VM (exists) or a real VPS. |
| Hosts with Secure Boot plus module signing | Yes with distro modules | Unsigned DKMS modules fail. Another reason to avoid DKMS. |

## 2. Preflight: `holtdroid doctor`
Build it as a Go subcommand in the existing binary. Run it as a one-shot privileged container (`docker run --rm --privileged --pid=host -v /lib/modules:/lib/modules:ro -v /etc/modules-load.d:/etc/modules-load.d holtdroid doctor [--fix]`) and from the installer script.

Each check below returns pass, warn or fail with a fix hint:
1. **Virtualization:** `systemd-detect-virt -c` (or `/proc/1/environ` and `/proc/vz`). A container means fail.
2. **Arch and CPU:** `x86_64` or `aarch64`. On arm64, report whether AArch32 exists (informational). On x86_64, warn that ARM apps need translation.
3. **Kernel:** version at least 5.10 (warn below 6.1). Binder (`/proc/filesystems` contains `binder`, or `modprobe binder_linux` succeeds). A trial binderfs mount in a temp directory. With `--fix`: install modules-extra on Ubuntu, then write `/etc/modules-load.d/holtdroid.conf`. Choose binderfs or legacy-devices mode and save it in the config.
4. **`userfaultfd`:** check the syscall (required for Android 15/16 ART, gotcha in status.md). Also check that Docker's seccomp is the default and AppArmor is not blocking.
5. **cgroup v2 and Docker:** cgroup v2 mounted with the freezer, `memory.reclaim` present (kernel 5.19+, needed for the "hibernate" mode), Docker Engine 25+.
6. **Optional modules:** `mac80211_hwsim`, the netem set, and a `/dev/dri/renderD128` render node. Without a GPU, report guest (software) rendering.
7. **Resources:**
   - CPU count, and a 5 s sample of `/proc/stat` steal time (warn above 5%: cheap shared vCPUs break the encoder).
   - RAM, swap or zram presence (recommend 1× RAM of swap or zram).
   - Free disk.
   - Root filesystem type and **reflink support** (try `cp --reflink=always` or the FICLONE ioctl on a temp file). This chooses the snapshot engine (section 6).
8. **Network:** public reachability of the panel and ingress port (optional, through the relay).
9. **Output:** a "devices that fit" estimate computed from the sizing below.

Effort: **1–1.5 ew** (plus 1 ew for the Debian legacy-binder mode).

## 3. Sizing and software rendering on VPS
Measured in this repo (docs `start/requirements.mdx`, decisions #220–#227):
- An idle device takes about 1 GB of RAM and 0.05 core.
- A changing screen costs about 1 core per 720p software-encoded stream. 30 Hz instead of 60 Hz saves 0.5 core.
- About 2.2 GiB with Chromium running WebGL.
- Hardware encoding (#223) is not an option on a VPS anyway.

Without a GPU, `guest` mode renders through SwiftShader/llvmpipe on the CPU. Upstream says the default is 15 fps without a GPU and 30 with one. Expect roughly **+0.5–1 core while animating** on top of the encoder at 1080p (an estimate I have not measured here). Mitigations:
- The stream adapts to the client's viewport. Phones need about 720–1080 px at 30 fps, not 1440p.
- Lower density.
- Turn animations off (`settings put global *_animation_scale 0.5`).
- 30 Hz by default (already done).

Recommended plans:

| VPS | Devices |
|---|---|
| 2 dedicated vCPU / 4 GB / 40 GB + 4 GB swap | 1 device, comfortable |
| 4 vCPU / 8 GB / 80 GB | 2 always-on, 1 viewed at a time smoothly |
| Oracle A1 4c / 24 GB | 3–4 devices |
| 8 vCPU / 16 GB | 4–6 devices, 2 viewed at once |
| Shared or burstable 1 vCPU | Will stutter. Doctor warns. |

The rule of thumb for a consumer: **RAM decides how many live devices fit; CPU decides how many can be watched at once.**

## 4. Always-on vs on-demand: power states
| State | Mechanism | RAM | CPU | Resume | Notifications |
|---|---|---|---|---|---|
| **Active** | Running, a viewer connected | 1–2.5 GB | 1–2 cores | — | yes |
| **Idle (always-on default)** | Running. No viewer, so no scrcpy server or encoder (sessions already share encoders and stop them). Display off (`input keyevent SLEEP` / `cmd power`), so SurfaceFlinger stops composing; Doze allowed. | ~1 GB | ~0.02–0.05 | <1 s | **yes** (FCM high-priority still arrives in Doze) |
| **Hibernate-lite** (new, needs a spike) | `docker pause` (cgroup v2 freezer), then write to `memory.reclaim` to push the frozen anonymous pages to swap or zram | ~0.1–0.3 GB resident (estimate) | 0 | 1–3 s (page faults back in) | no |
| **Stopped (on-demand)** | Container stopped, `/data` volume kept | 0 | 0 | cold boot: our measured `boot_completed` is 5–11 s, ready 14–16 s; on a VPS with software rendering expect 15–30 s (unverified) | no |

- **Pausing alone frees no RAM.** Docker's freezer keeps memory. The reclaim step is what helps, and it requires swap. Freezing one redroid container for minutes has not been tried. Expect network sockets to time out and the clock to jump; Android tolerates both.
- **CRIU or checkpointing is not viable.** CRIU can't checkpoint binder, binderfs mounts, memfd-backed graphics buffers or device nodes. Not tried, but conclusive enough to skip.
- **Cutting idle RAM further** (spikes, 1–2 ew):
  - host zram plus `memory.high` per device, so cold pages go to zram;
  - tune `lmkd` with PSI in the image;
  - lower `dalvik.vm.heapsize`;
  - KSM across devices with `prctl(PR_SET_MEMORY_MERGE)` (kernel 6.4+) on zygote, so identical boot-image and preload pages are shared between devices running the same image. Benefit unverified; could plausibly save 200–400 MB per extra device.
- **Wake-on-connect:**
  - On-demand devices start when a client opens them, when MCP calls them, or when a shortcut or widget is tapped.
  - The reaper's idle timer moves a device to Idle and then to Hibernate or Stopped according to its mode.
  - Optional scheduled wake, for example every 30 min, to let apps sync and deliver queued notifications (cheap compromise).
- **Notifications require the device to be running (Idle state).** Stopped or paused devices can't receive pushes. Be honest about this in the product. It also depends on GMS (section 7): without GMS or microG, most apps never get FCM pushes.

## 5. "Eternal" devices in provider-docker
- Today `provider-docker` mounts a Docker volume at `/data` and deletes it with the session (sized by `redroid.dataSize`). The consumer edition needs:
  - a device to be a persistent entity (name, image, screen, mode, data volume);
  - the container to be disposable and recreated from that entity;
  - `RestartPolicy: unless-stopped` for always-on devices;
  - no reaper deletion, only a power-state change.
- Image upgrades within one Android major (security or patch rebuilds of holtdroid-redroid 16) keep `/data`. A major upgrade (16 to 17) is an OTA-style data migration that redroid does not test. Treat it as "new device plus restore apps" until proven. Always snapshot before an image change.
- Effort: **1.5–2 ew** (provider changes, device entity in the api's sqlite (already persistent with `database.type: sqlite`), migration, tests).

## 6. Persistent storage, snapshots and rollback without filling the disk
`doctor` picks the engine from the host filesystem:
1. **btrfs:** one subvolume per device's `/data`. Snapshots are instant copy-on-write; rollback swaps subvolumes.
2. **XFS with `reflink=1`** (default for modern mkfs.xfs) or other reflink filesystems: `cp -a --reflink=always` of the data directory. Copy-on-write, seconds.
3. **ext4** (the most common VPS root filesystem, no copy-on-write):
   - Option A: a deduplicating, chunked backup store (content-defined chunking, for example `restic/chunker` or kopia's Go repo packages), local and optionally pushed to S3 or another server. Incremental, with a size that matches the real change.
   - Option B: keep each device's `/data` in a **sparse loop-mounted btrfs image file** on ext4 (needs `btrfs` and loop on the host; the provider already has root through docker.sock). This brings back instant snapshots, at the cost of complexity.
   - Recommend A first.

Rules for every engine:
- **Consistency:** freeze the container (`docker pause`) for the snapshot (milliseconds for CoW) or stop it for the dedup copy.
- **Disk guard:** a per-device and global quota; keep the last N snapshots plus daily and weekly retention; refuse a snapshot below X% free space and auto-prune the oldest.
- Show "exclusive bytes" per snapshot (`btrfs qgroup`, or the dedup store's own accounting).
- **Rollback:** stop the device, swap or restore the data directory, start it.
- **Off-host backup:** the dedup store to S3 or SFTP. `internal/storage` already does S3.
- The existing app-data saves (decisions #49, #144) are per-app tarballs, a different feature. Keep them for the developer edition.

Effort: **2–3 ew**.

## 7. Google apps, stores and integrity
- **Can't ship GApps.** GMS needs a Google MADA licence. MindTheGapps and OpenGApps zips are grey-zone redistributions. The product must be **bring-your-own and opt-in**:
  - the panel offers "Add Google services";
  - the user's own server downloads the official zip from its upstream site (the URL entered or confirmed by the user);
  - it builds a local image layer `FROM holtdroid-redroid:16` with the zip's contents (the approach upstream redroid documents in `android-builder-docker`);
  - it recreates the device with `/data` kept.
- Whether MindTheGapps has an Android 16 build for x86_64 and arm64 that works on redroid is **unverified**. Make it a 1-week spike before promising it.
- **Play Protect certification:** an uncertified device gets Play Store errors. The user registers the GSF ID at google.com/android/uncertified (about 100 IDs per account). The ID resets when `/data` is wiped, so **persistent `/data` makes one registration last**. A helper can read the GSF ID through the agent's adb (`gservices.db`) and show it with the link. Reports from Waydroid and GrapheneOS show registration sometimes doesn't take effect.
- **microG:** open source and needs no registration, and its GCM/FCM covers many apps' push. It needs **signature spoofing**, which AOSP 16 lacks. That means patching `frameworks/base` (we only layer shims onto upstream redroid images now, so this is a real AOSP build: +2–4 ew), or hooking through the agent's Frida (fragile, and Frida is a dev-edition feature). Defer microG and offer it as a later option.
- **Play Integrity:** hardware attestation has been required since May 2025, so basic integrity fails on every container device, with GApps or without. Banking, payments, many games, some DRM and social apps won't work. Widevine is L3 at best. Put this up front in the docs.
- **Alternative stores** (none preinstalled, for store moderation; one-tap install from the panel, downloaded from their official sources on the user's server):
  - F-Droid (FOSS);
  - Aurora Store (anonymous access to Play; apps that need GMS still fail);
  - Obtainium (GitHub releases);
  - Accrescent.
- Effort: GApps builder and registration helper **2–3 ew**; store picker **0.5 ew**.

## 8. A lighter consumer image
Starting point: the redroid image is about 1 GB to download and 2 GB unpacked; the session image about 300 MB.

Make a `holtdroid-redroid:16-lite` variant:
- 64-bit only;
- no Intel/AMD Mesa Vulkan on the VPS (guest rendering only; keep a GPU variant for homelabs);
- no `libndk_translation` (arm64 hosts; on x86_64 make it an opt-in that the user fetches, because of its licence);
- remove unused AOSP packages from the image instead of just hiding them from user 0;
- keep the camera, mic, GPS and Wi‑Fi shims;
- skip-dexopt and the boot speedups as they are.

Make the agent a lean build without the `frida` tag, frida-server or appium for the consumer edition. That saves most of the session image.

Target (estimate): about 600–700 MB compressed for redroid-lite and under 100 MB for the agent. Effort: **1.5–2 ew** (CI matrix in the holtdroid-redroid repo).

## 9. Security notes specific to a consumer VPS
- Root in redroid is root on the host (status.md gotchas; decisions #83, #173). That is acceptable for single-owner devices, but:
  - run it unprivileged as it is now;
  - keep `/proc/sys` read-only (#171 era fix);
  - never expose adb, the agent or the MCP port publicly; everything goes behind the panel's auth or the relay;
  - users installing random APKs means a malicious app with a kernel exploit owns the VPS. Say so in the docs and recommend a dedicated VPS.
- Kernel updates (unattended-upgrades) can leave modules-extra out of sync with the new kernel. The installer should install the `linux-modules-extra-virtual` or `-generic` metapackage (exact name per flavour, unverified) so it tracks kernel upgrades, and `doctor` should run at boot through a systemd unit.

## 10. Effort summary (this lane)
| Item | ew |
|---|---|
| `doctor` preflight, installer, docs | 1–1.5 |
| Debian legacy-binder mode (or decide Ubuntu-only) | 0–1 |
| Eternal devices in provider-docker | 1.5–2 |
| Power states (idle with display off, hibernate-lite, on-demand wake, scheduled wake) | 2 |
| Memory tuning spikes (zram, KSM, lmkd, heap) | 1–2 |
| Snapshot/backup engine with quotas and rollback | 2–3 |
| redroid-lite image and lean agent | 1.5–2 |
| GApps BYO builder, GSF helper, store picker | 2.5–3.5 |
| VPS test matrix (Hetzner x86 and CAX, DO, OVH, Oracle A1, AWS Graviton) | 1–2 |
| **Total** | **~13–19 ew** (microG with signature spoofing +2–4) |

## 11. Risks
1. **Play Integrity and app compatibility:** the user-visible failure most likely to drive bad reviews. Mitigate with the developer positioning and a clear compatibility page.
2. **Kernel drift on VPS:** modules-extra mismatches after upgrades, Debian's missing binderfs, provider custom kernels. Mitigate with `doctor` at boot and a pinned kernel metapackage.
3. **Software rendering cost on cheap vCPUs:** steal time ruins streams. Mitigate with dedicated-vCPU plan recommendations and adaptive resolution and fps.
4. **Licensing:** GApps and `libndk_translation` must never be in our images. Prefer arm64 hosts.
5. **Hibernate-lite and KSM are unproven on redroid.** Spike before promising them.
6. **Android major upgrades of eternal `/data` are untested on redroid.** Snapshot first; it may need a "migrate apps" flow.
7. **Notifications only reach running devices.** On-demand mode can't deliver pushes. Product copy has to say so.

## Sources
- redroid README (versions, kernel modules, GPU modes, GApps): https://raw.githubusercontent.com/remote-android/redroid-doc/master/README.md
- redroid-modules: https://github.com/remote-android/redroid-modules
- Ubuntu AWS binder/ashmem enabled: https://bugs.launchpad.net/bugs/1876165, https://lists.ubuntu.com/archives/kernel-team/2020-June/110862.html
- Missing arm64 aws modules-extra: https://bugs.launchpad.net/ubuntu/+source/linux-aws-5.15/+bug/2028275
- Debian kernel configs (bookworm/trixie/latest): https://salsa.debian.org/kernel-team/linux (debian/config/{config,amd64/config,arm64/config}); BINDERFS build issue: https://lists.debian.org/debian-kernel/2023/04/msg00065.html
- Play Integrity hardware-backed verdicts (May 2025): https://developer.android.com/google/play/integrity/improvements, https://android-developers.googleblog.com/2024/12/making-play-integrity-api-faster-resilient-private.html, https://www.androidauthority.com/google-play-integrity-hardware-attestation-3561592/
- Uncertified device registration and microG caveats: https://lineageos.org/Google-Play-Certification, https://deepwiki.com/casualsnek/waydroid_script/7-device-certification, https://discuss.grapheneos.org/d/1718-google-device-registration-for-play-protect-certification-for-custom-roms
- Docker pause keeps memory: https://last9.io/blog/pausing-docker-containers; Android cached-apps freezer and zram: https://source.android.com/docs/core/perf/cached-apps-freezer
- Repo: `docs/src/content/docs/start/requirements.mdx`, `design/decisions.md` (#144, #171, #173, #207, #208, #220–#227), `design/status.md` (gotchas), `internal/session/devices.go` (binderfs dependency), `internal/provider/docker/docker.go` (`/data` volume), `deploy/docker/lima-holtdroid.yaml`.

### LANE io
# Lane: client I/O fidelity — consumer edition

## 0. Summary

- **What exists today.** The agent already handles most guest-side I/O on redroid: scrcpy video, Opus audio, the clipboard, the UHID keyboard, the camera HAL (#155), the AudioPolicy microphone (#146), the GPS test provider (Geo.java, #98–#101), density and rotation, and vibration polling. Every one of these was built for a **browser tester**. They work through `adb shell`/`app_process` plus a socket, and they trade fidelity for simplicity.
- **What is missing for a consumer device.** There are five gaps:
  1. an IME bridge for real native-keyboard text;
  2. a live display resize driven by the client;
  3. sensors;
  4. intercepting the guest's pickers and share sheet;
  5. a transport that survives mobile networks (WebRTC).
- **Shared guest mechanism.** All five reuse one pattern: a small **guest component** (HAL or priv-app) talks over an abstract unix socket `@holtdroid-*` to the agent, and the agent multiplexes it onto the client channel. That is the same pattern as the camera HAL.
- **Recommendation.** Build these as **agent features in the existing codebase**, behind capabilities. Ship the guest parts in holtdroid-redroid as a system priv-app ("Bridge") plus HALs. Both the consumer edition and the tester portal benefit; tester-side IME composition is an open gap noted in #34.
- **Effort.** About 32–42 engineer-weeks for this lane. The native iOS and Android client UI around these features is counted separately, except for the client-side I/O glue listed below.

---

## 1. Native client keyboard (IME mirroring)

**Today** (`web/src/lib/scrcpy.ts` `#textKey`): printable keys go through `injectText(e.key)`, one character per keydown. Other keys go as keycodes, and there is an optional UHID keyboard (#36).

scrcpy text injection uses `KeyCharacterMap` events, so it only handles characters on the virtual keymap (roughly Latin). It has **no composition at all**: no CJK, no autocorrect, no swipe typing, no dictation. The guest also doesn't know the client keyboard is open, so `adjustResize` never fires and the focused field can sit under the keyboard.

**Options**

| Approach | Used by | Verdict |
|---|---|---|
| Keycode / text injection (today) | scrcpy, Parsec, Moonlight (Sunshine adds a UTF-8 "text" packet) | Fine for hardware keyboards. Useless for mobile soft keyboards. |
| UHID keyboard | scrcpy `--keyboard=uhid` | Needs layouts on the guest. Still no IME. Keep it for iPad and desktop hardware keyboards. |
| **Guest IME that mirrors the editor state** | ChromeOS ARC++ (`ArcInputMethodService` bridging the Chrome IME); Google TV Remote protocol v2 (`RemoteImeBatchEdit`, text-field status) | **Recommended.** The only way to get native autocorrect, composition, dictation, emoji and password autofill on the client. |

**Design**

- **Guest IME.** `HoltIME` is an `InputMethodService` in the Bridge priv-app and is set as the default IME. It has no visible input view: `onEvaluateInputViewShown` returns true, and the view is a transparent spacer.
  - On `onStartInput(EditorInfo)` it sends `{fieldId, inputType, imeOptions, hint, packageName, initialSurroundingText (API 30+), selStart/End}`.
  - It follows edits through `onUpdateSelection` and `getExtractedText(..., GET_EXTRACTED_TEXT_MONITOR)` → `onUpdateExtractedText`. For large fields it uses `getSurroundingText` windows rather than the whole text.
  - It applies client ops through `beginBatchEdit`, `setComposingText`, `setComposingRegion`, `commitText`, `deleteSurroundingTextInCodePoints`, `setSelection`, `performEditorAction` and `sendKeyEvent` (backspace on an empty field, arrows).
- **Versioning.** Each guest state message has a seq number. Client ops carry the base seq. The guest is authoritative: on a mismatch it drops the op and re-sends the state. This is the same idea as the batch-edit counters in the TV Remote protocol.
- **Keyboard visibility.** `onWindowShown` / `onFinishInputView` become `showKeyboard` / `hideKeyboard` messages to the client. The client sends its keyboard height back, and the IME sets the spacer height in `onComputeInsets`. The guest app then gets real IME insets: `adjustResize` works and the focused field scrolls into view. This approach to insets is unverified and needs a spike, but the API path is standard.
- **iOS client.** A hidden `UIView` adopting `UITextInput`:
  - `setMarkedText` → `setComposingText`, `insertText` → `commitText`, `deleteBackward` → delete, and `selectedTextRange` is kept in sync from guest state.
  - `inputType` maps to `keyboardType`, `autocapitalizationType`, `autocorrectionType`, `secureTextEntry` and `textContentType` (so passwords, OTP and email AutoFill work). `imeOptions` maps to `returnKeyType`.
  - The text model must be synced *before* the keyboard asks for context, or autocorrect misbehaves.
- **Android client.** A custom `View.onCreateInputConnection` returns a proxy `BaseInputConnection` (with the editable mirror) and the matching `EditorInfo`.
- **Web client.** Prefer the `EditContext` API (Chromium 121+). Otherwise use a hidden `<textarea>` with `beforeinput` and `compositionstart/update/end`. Safari on iOS needs a focused real input to raise its keyboard.
- **Privacy.** For password variants, mirror only the length and the commits, never the full text back.
- **Hardware keys.** Keyboards on iPad or desktop keep using keycodes or UHID. The IME bridge can stay active alongside, since keycodes still reach the focused view.

**Effort:** guest IME and protocol 3 wk; iOS `UITextInput` 2 wk; Android client 1 wk; web `EditContext`/textarea 1.5 wk; total **~7.5 wk**.

**Risks:** apps with custom editors (Flutter, games, WebView `contenteditable`) give poor `ExtractedText`. Fall back to commit-only mode. Some apps rely on soft-keyboard key events. The IME must be re-selected if a user installs Gboard and switches; make the Bridge IME the one the client is "attached" to, and show a hint if another IME is active.

---

## 2. Screen that follows the client (resolution, orientation, foldables, iPad split view)

**Today:** the screen is fixed at boot through redroid boot args (`redroid_width/height/dpi`, #84). `wm density` and rotation (`user_rotation`) work at runtime (`internal/agent/device.go`).

**Options**

- **A. `wm size WxH` + `wm density` override on the default display.** Cheap and live. Whether redroid's composer and scrcpy capture use the override size without letterboxing inside the boot-time physical framebuffer is **unverified**. Waydroid reportedly does not follow external size changes. Needs a 2–3 day spike.
- **B. Virtual display created by our helper and resized live.** Uses `DisplayManager.createVirtualDisplay` + `VirtualDisplay.resize(w,h,dpi)`. This is exactly scrcpy 4.0's "flex display", which resizes with the window; 4.1 refined its size constraints and 4.0 aligns the size for encoders.
  - Downsides: status bar and shade support on secondary displays is partial. The display dies with the owning process. The IME lands on the default display unless `display_ime_policy` is set (scrcpy 3.2).
  - Holtdroid is pinned to scrcpy 3.3.3 through Tango (#34). Whether Tango supports 4.x is **unverified**.
- **C. Restart redroid with new boot args.** 5–11 s, data is kept. Acceptable only when the *device class* changes (phone ↔ tablet), not on every resize.

**Recommendation:** use A as the primary path if the spike passes, with C as the "profile switch" fallback. Keep B as a research item; it is not stable enough for an eternal personal phone.

- **Orientation** follows the client through `user_rotation`, with `accelerometer_rotation=0` so a sensor HAL (section 5) doesn't rotate twice.
- **Resizes** (iPad Split View / Stage Manager, foldables, browser windows): debounce for 300–500 ms and quantize to multiples of 16 px. The client letterboxes in between.
- **Density:** `dpi = 160 × client_points_per_guest_px`, so 1 client pt ≈ 1 dp, plus a user scale slider.
- **Notch / Dynamic Island:** render inside the client's safe area. Optionally emulate the cutout with the existing overlays (#84) and a fabricated `config_mainBuiltInDisplayCutout`; whether fabricate accepts string resources is **unverified**.

**Effort:** spike 0.5 wk; resize, rotation and density pipeline in the agent and clients 2 wk; profile restart path 0.5 wk; total **~3 wk** (+2 wk if B is needed).

**Risks:** each resize is an Android configuration change, so apps without `configChanges` restart their activity. Users may lose screen state in badly written apps.

---

## 3. Multi-touch, gestures, stylus, pointer

The scrcpy control protocol `INJECT_TOUCH_EVENT` carries action, a 64-bit pointer id, x/y with screen size, pressure (u16), action button and buttons. `INJECT_SCROLL_EVENT` carries h/v scroll as fixed-point. The server tracks up to 10 pointers. Mouse uses the reserved pointer id −1 with hover support.

There is **no tool type (stylus), tilt, orientation or touch major/minor**. Everything is finger or mouse.

- **Fingers:** map `UITouch` / `MotionEvent` / `PointerEvent` ids one to one, and send pressure from `force` (iOS 3D Touch is gone, but Pencil force works). Batch moves per vsync and coalesce. Send down and up reliably and in order; moves may be thinned.
- **Edge gestures:** Android gesture nav is on by default (#110), which conflicts with iOS edge swipes and the home indicator. Use `preferredScreenEdgesDeferringSystemGestures = .all` and `prefersHomeIndicatorAutoHidden`, and offer a "back" pill as an alternative. On Android clients use `setSystemGestureExclusionRects`.
- **iPad pointer and trackpad:** `UIPointerInteraction`, hover → `HOVER_MOVE`, secondary click → button 2, `UIPanGestureRecognizer.allowedScrollTypesMask` → scroll events. Pinch on a trackpad should be translated to a two-finger pinch around the cursor.
- **Stylus (Apple Pencil / S Pen), later:** two options.
  - (a) A UHID HID digitizer with a pen descriptor (tip pressure, tilt, barrel, eraser) over scrcpy's `UHID_CREATE`/`UHID_INPUT`, which take arbitrary descriptors. This needs the node kernel's hid-generic/hid-multitouch handling; **unverified** on redroid hosts.
  - (b) A Bridge-side injector using `InputManager.injectInputEvent` with `TOOL_TYPE_STYLUS` and axes.
  - Pick (b): no kernel dependency.

**Effort:** native touch mapping (iOS and Android) 1.5 wk; pointer, trackpad and scroll 1 wk; stylus injector 1.5 wk (optional); total **~2.5–4 wk**.

---

## 4. Camera, microphone, audio out

**Today:**
- The camera HAL (#155) covers Android 13–16; 16 is confirmed in #171. It has **one back camera only**. It reads I420 frames from `@holtdroid-camera`. The browser source is **JPEG frames over a WS** at 15 fps and 3–7 Mbit/s.
- The microphone (#146) is an AudioPolicy loopback fed with PCM from `WS /microphone/browser` at about 100 KB/s.
- Audio out is scrcpy Opus over a WS.

**Changes for native clients**

- **Camera.**
  - The client encodes H.264 in hardware (VideoToolbox / MediaCodec), 720p30 at about 1–2 Mbit/s. The agent decodes with ffmpeg to I420 for the HAL, reusing the existing ffmpeg pipeline (`camera.go`). That is 3–5× less uplink than JPEG.
  - Add a **front camera** to the HAL. Advertise two `CameraDevice`s; on open, the HAL sends the `facing` to the agent and the agent asks the client to switch. The client takes `width/height/fps` from the HAL request (it already sends `<w> <h> <fps>`).
  - **Lazy start:** the HAL open is forwarded as an event to the client, and the client starts capture only then. iOS **cannot capture in the background**, so with the client closed the HAL shows bars (current behavior) or the user's chosen test card.
  - Rotation: the client sends device orientation with frames. The existing quarter-turn logic becomes orientation-dependent.
- **Microphone.** Opus from the client (32–64 kbit/s), decoded in the agent to S16 stereo 48 kHz for `Mic.java`. Starting on demand is harder: the AudioPolicy mix does not tell us when a recording starts. Options:
  - poll `dumpsys audio` recording configurations, or better, register an `AudioRecordingCallback` in the Bridge app or `Mic.java` and send "capture started/stopped" to the agent → client. This matters for privacy indicators and for the iOS mic permission prompt.
- **Audio out.** Keep scrcpy Opus, ideally moved into the WebRTC audio track (section 9) for A/V sync and jitter buffering. Use a 10 ms output buffer (scrcpy 4.0 default). Echo: when the guest plays audio during a call while the client mic is live, the client must run AEC. iOS `voiceProcessing` I/O and WebRTC's APM do this, which is one more argument for WebRTC.
- **Notification sounds** are heard only while audio is connected. Otherwise the client push (other lane) plays its own sound.

**Effort:** H.264/Opus uplink and agent decode 1.5 wk; front camera + facing + lazy-open signalling in the HAL 1.5 wk; recording-start detection 1 wk; client capture code (iOS and Android) 2 wk; total **~6 wk** (less if WebRTC carries the media; see section 9).

**Risks:** cameraserver behaves differently on Android 13/14 (lazy HAL crash, #155), so the facing switch must not reopen providers. CPU per open camera is about 0.4 core on a small VPS.

---

## 5. Sensors (accelerometer, gyroscope, magnetometer, light, proximity, pressure)

redroid has no sensors HAL and the agent has no sensor code (only the inventory reads node sensors).

**Design** (same pattern as the camera HAL): build an **AIDL `android.hardware.sensors` HAL** (AIDL sensors exist since Android 13; the version mapping is **unverified**). Start from AOSP's default/example implementation (`hardware/interfaces/sensors/aidl/default`, which already defines fake accelerometer, gyro and similar sensors) and replace its fake data source with reads from `@holtdroid-sensors`.

- Build it with the NDK against the image's libraries, like `hal.cpp`. It needs libfmq for the event and wakelock FMQs. libfmq is not NDK-stable, so link the image's copy, as done for the camera.
- Register it with a VINTF manifest fragment, the same path as the camera provider.
- For Android 11–12 a HIDL 2.x HAL would be needed. **Skip it**: the consumer edition ships only the latest Android.
- **Sensors to expose:**
  - accelerometer, gyroscope and magnetometer (uncalibrated + calibrated);
  - from these, Android's SensorFusion derives rotation vector, game rotation vector, gravity and linear acceleration in the framework;
  - plus light, proximity, pressure, and step detector/counter when the client has them.
- **Client:**
  - iOS uses CoreMotion `CMDeviceMotion` / raw at 50–100 Hz, `CMAltimeter`, and the proximity monitor (no lux API on iOS: derive "light" from camera exposure or skip it);
  - Android uses `SensorManager` one to one;
  - Web uses `DeviceMotionEvent` / `DeviceOrientationEvent` (permission prompt on iOS).
- **Transform:** convert the client axes into the guest display frame. If the guest is rotated differently from the client, rotate the vectors. Units: iOS reports g, so convert to m/s²; iOS gyro is rad/s, which matches.
- **Timing:** send batches every 20 ms with the client's monotonic timestamps. The HAL rebases them onto `elapsedRealtimeNanos` with a smoothed offset, so fusion doesn't see jitter.
- **Power:** start the client stream only on HAL `activate()`. The event goes to the client, as with the camera. When the client is closed, the HAL reports "at rest" values (gravity on z) so apps don't break.
- Keep `accelerometer_rotation=0`; orientation is driven explicitly (section 2).

**Effort:** HAL 2.5 wk; agent + protocol 0.5 wk; clients 1.5 wk; total **~4.5 wk**.

**Risks:** sensorservice on redroid may need properties or initialization to accept a late HAL (**unverified**). Latency adds RTT, so AR and motion games feel laggy over 60+ ms.

---

## 6. File and photo pickers (client-native), and the reverse

**Goal:** when a guest app asks for a file or photo, the **client's** `PHPickerViewController` / `UIDocumentPickerViewController` / Android photo picker opens. The result streams into the guest.

**Design.** Bridge is a priv-app in the image; we control the image, so it can be a system app.

- **Intercept.** Use high-priority intent filters for:
  - `ACTION_GET_CONTENT`, `ACTION_PICK`, `ACTION_OPEN_DOCUMENT`, `ACTION_OPEN_DOCUMENT_TREE` (folder: probably fall back to DocumentsUI);
  - `MediaStore.ACTION_PICK_IMAGES`;
  - `ACTION_IMAGE_CAPTURE` / `ACTION_VIDEO_CAPTURE` (opens the client's native camera UI and writes to `EXTRA_OUTPUT`);
  - `ACTION_CREATE_DOCUMENT` (the client's "Save to Files").
  - `ACTION_PICK_IMAGES` is served by MediaProvider's mainline photopicker. As root we may need to `pm disable` that activity, or set a preferred activity, so Bridge resolves. Behaviour across 13–16 is **unverified**; spike it.
- **Flow.** A transparent Bridge activity sends `{mime[], multiple, maxItems}` to the agent → client. The client shows its native picker and uploads the files (chunked, resumable) through the agent into Bridge's cache. Bridge returns `content://` URIs from its own FileProvider/DocumentsProvider with `FLAG_GRANT_READ_URI_PERMISSION` and `ClipData` for multiple items. A "Browse files on this device" button forwards to the original DocumentsUI or photopicker.
- **No client connected:** fall straight through to the system picker.
- **Later:** lazy streaming. `openDocument` returns a `createReliablePipe` filled from the client on demand, for large videos.
- **Optional extra:** register Bridge as a `CloudMediaProvider` (Android 13+, needs the `allowed_cloud_providers` device_config) so the client's recent photos also appear *inside* the system picker. This is **unverified** on AOSP without GMS.
- **Reverse direction:**
  - a Bridge share target "Send to my phone/computer" for `ACTION_SEND` and `SEND_MULTIPLE` → client `UIActivityViewController` / save;
  - `ACTION_CREATE_DOCUMENT` interception → client save panel;
  - `DownloadManager` completion → "open on client" offer;
  - drag and drop onto the stream (iPad, desktop web) → push into `Download/` + MediaStore scan.
- **Reuse:** the agent's existing file and upload plumbing (`/v1/install`, the media library from #146) covers the transfer side.

**Effort:** Bridge activities, providers and intercept rules 3 wk; transfer protocol in the agent (resumable, size caps) 1 wk; clients 2 wk; total **~6 wk**.

**Risks:**
- Apps that bypass intents with `MediaStore` queries simply see guest-local media; the CloudMediaProvider extra mitigates this.
- Storage: put received files in the persistent data volume with a quota.
- App store reviewers will see "send to device", which is fine for a developer tool.

---

## 7. Geolocation: real or fake

**Today:** the mock-location app-op for uid 0/2000 and the `Geo.java` test provider (#101), plus agent-driven routes (#98–#100) and the GPS map (#97).

- **Fake:** reuse the existing map and routes UI on the clients.
- **Real:** the client streams `CLLocation` / `FusedLocation` (lat, lon, alt, h/v accuracy, speed, bearing, time) at 1 Hz, and the agent feeds it to the same path.

**Problem:** test providers set `Location.isMock()` / `isFromMockProvider`. Banking, ride-hailing and games reject or flag them. For a consumer "my phone in the cloud" product this matters.

**Recommendation (phase 2):** an AIDL **GNSS HAL** reading positions from `@holtdroid-gnss`, as Cuttlefish feeds its GNSS HAL from the host (**unverified detail**). Locations then arrive as real `gps` fixes, not mocks. Keep test providers for the tester edition.

- **Privacy:** real location is opt-in per device, with a visible indicator, sent only while the client is foreground (or with "always" permission explicitly granted).
- **Consistency:** warn when the GPS country differs from the VPS egress IP country (the existing VPN feature can align them).

**Effort:** reuse for fake + real via the test provider 1 wk; GNSS HAL 2.5 wk; total **~3.5 wk**.

---

## 8. Haptics, clipboard, notification sound

- **Haptics.** Today the agent polls `dumpsys vibrator_manager` every 1 s (`vibration.go`). That is fine for a toast, but too late for haptics.
  - Replace it with a **vibrator AIDL HAL** that forwards `on(ms)`, amplitude, `perform(effect)` and `compose(primitives)` to the agent.
  - Clients map these to `UIImpactFeedbackGenerator` / Core Haptics patterns or `VibrationEffect`.
  - Touch-feedback haptics stay on the client side (native keyboard, local tap feedback), so the RTT doesn't matter there.
  - Effort **1.5 wk**.
- **Clipboard.** Keep scrcpy clipboard autosync (#36): text only, a 256 KiB cap, and `Clip.java` already suppresses the overlay.
  - Guest → client: write automatically.
  - Client → guest on iOS: avoid the paste-permission banner on every focus. Sync only on an explicit "paste" (`UIPasteControl`) or when the app becomes active with `detectPatterns` first.
  - Images and URIs: Bridge places `ClipData` with a content URI from its provider.
  - Effort **1 wk**.
- **Notification sound / alert while connected:** play the guest audio. While disconnected: the push lane.

---

## 9. Streaming transport

**Today:** H.264 over a WebSocket (TCP) through the api proxy. #221 shares encoders between viewers and drops to the next key frame when a 128-packet queue fills. There is no congestion control, and the encoder bitrate is fixed per server key.

**Problems on mobile:** TCP head-of-line blocking on lossy links, bufferbloat in LTE uplinks, no bitrate adaptation, and A/V sync by hand.

**Recommendation:** use **WebRTC as the primary transport, with the existing WS as the fallback**.

- **Server side:** `pion/webrtc` in the agent (Go, no cgo). Packetize scrcpy H.264 access units with `WriteSample` and send Opus as is.
- **Data channels:**
  - `input`: ordered and reliable; touch, keys, IME ops;
  - `sensors`: unordered, `maxRetransmits=0`;
  - `control`/files: reliable.
- **Uplink media** for camera and mic can use the same peer connection. That covers section 4, gives client-side AEC for free, and lets the agent decode with ffmpeg or a pion depacketizer.
- **NAT:** the user's VPS has a public IP, so the server is directly reachable. Use pion with `NAT1To1IPs` and a **single UDP port mux** (e.g. 443/udp or 8443/udp in docker-compose) plus ICE-TCP mux on the same port as a fallback. A **TURN server is not needed** in the common case (client behind CGNAT → public server works). Optionally embed `pion/turn` on 443/tcp for UDP-hostile networks; the WS fallback covers the rest.
- **Signalling** over the existing authenticated control WS.
- **Adaptive bitrate:** WebRTC's GCC / transport-cc gives an estimate, but scrcpy-server has no live bitrate control message (**unverified** for 4.x).
  - Option 1: fork or patch scrcpy-server to add `SET_BITRATE` → `MediaCodec.setParameters(PARAMETER_KEY_VIDEO_BITRATE)`. Whether Codec2 software AVC applies it live is **unverified**; spike it.
  - Option 2: restart the encoder at bitrate steps, about 0.3–0.5 s glitch, hysteresis-limited.
  - Also adapt resolution (`maxSize`) and fps (#88-style 30 Hz default), and request a key frame on PLI (map PLI → scrcpy `reset video`, as #221 already does).
- **Codecs:**
  - redroid encodes in **software** (Codec2 `c2.android.avc.encoder`). H.264 is the realistic choice.
  - HEVC software encoding costs several times more CPU on a small VPS.
  - AV1 realtime software encoding inside Android is impractical.
  - iOS decodes H.264 and HEVC in hardware everywhere; AV1 hardware decode only from A17 Pro / M3.
  - Safari WebRTC HEVC support is **unverified**.
  - Stay on H.264 Constrained Baseline/High with no B-frames, a 2 s GOP, and intra refresh if the encoder supports it.
- **Native decode path:**
  - iOS: VideoToolbox → `AVSampleBufferDisplayLayer` with real-time flags.
  - Android: `MediaCodec` to a `SurfaceView` with `KEY_LOW_LATENCY`.
  - With WebRTC, `libwebrtc` handles it (Google's WebRTC iOS/Android SDKs or LiveKit's builds).
- **Latency budget, 720p30 on a 4-vCPU VPS:** capture plus software encode 10–25 ms, network RTT, jitter buffer 10–30 ms, decode 3–5 ms. Expect about 60–120 ms glass-to-glass at 30 ms RTT. Software encode CPU is about 0.5–1 core at 720p30 (estimate).

**Effort:** pion integration (video, audio, datachannels, UDP mux, signalling) 4 wk; ABR (encoder control patch + controller) 2.5 wk; native client WebRTC wiring 2 wk (per platform 1 wk); total **~8.5 wk**.

**Risks:**
- Maintaining a scrcpy-server patch alongside the Tango version pin (#34).
- Two transports to test.
- Some cloud providers block or rate-limit UDP.

---

## 10. What fits into the current codebase

| Feature | Where | Shared with the tester portal? |
|---|---|---|
| IME bridge | Bridge priv-app (holtdroid-redroid) + `internal/agent/ime.go` + contract msgs | Yes; fixes the #34 gap and CJK/iOS Safari input |
| Display resize | `internal/agent/device.go` (wm size path), client | Yes (responsive device testing) |
| Sensors HAL, vibrator HAL, GNSS HAL | holtdroid-redroid `build/*`, like camera | Yes (sensor and haptics testing is a tester feature) |
| Picker/share interception | Bridge app + agent transfer | Yes, as "files from my machine" |
| WebRTC | `internal/agent/webrtc.go`, client | Yes, with the WS kept |
| Camera front + H.264 uplink, Opus mic | `camera.go`, `microphone.go`, HAL | Yes |

Everything is an agent capability; nothing here argues for a separate product codebase. The consumer edition is a packaging, auth and lifecycle question (other lanes).

**Positioning fit.** Every feature above has a "developer testing" story: sensor injection, IME and keyboard testing, real-device camera/mic/GPS passthrough, file-picker testing. That helps app-store review. Never label anything "Android" in client UI strings; call it a "remote test device".

## 11. Effort roll-up (engineer-weeks)

| Item | Weeks |
|---|---|
| IME mirroring (guest, iOS, Android, web) | 7.5 |
| Display resize/orientation (+ spike) | 3 (+2 if a virtual display is needed) |
| Multi-touch/pointer (+ stylus) | 2.5 (+1.5) |
| Camera/mic native uplink, front camera, start-on-use | 6 (−2 if WebRTC media) |
| Sensors HAL + clients | 4.5 |
| Pickers / share / drag-drop | 6 |
| Geolocation (real; GNSS HAL) | 3.5 |
| Haptics HAL, rich clipboard | 2.5 |
| WebRTC transport + ABR | 8.5 |
| **Total** | **~42 (≈32 core if stylus, GNSS HAL, cloud-media and virtual display are deferred)** |

**Suggested order:**
1. WebRTC + native touch.
2. The IME bridge (the biggest "feels native" gain).
3. Display resize.
4. Pickers.
5. Sensors.
6. Camera/mic uplink.
7. Haptics/clipboard.
8. GNSS HAL.

## 12. Main risks and unknowns

1. Live display resize on redroid's main display (A vs B), **unverified**. Spike first; it decides section 2.
2. scrcpy-server pinned by Tango 3.3.3. Flex display (scrcpy 4.0) and a bitrate control need either a Tango upgrade (support **unverified**) or our own client and server fork. For native clients, Tango isn't needed: the native client parses the protocol itself, or WebRTC removes the scrcpy wire protocol from the client entirely.
3. Intercepting `ACTION_PICK_IMAGES` from mainline MediaProvider, **unverified**.
4. The sensors AIDL HAL with FMQ built against image libraries; sensorservice behaviour on redroid is **unverified**.
5. Mock-location detection, if the GNSS HAL is deferred.
6. Software encoding CPU on cheap VPSes. A 2-vCPU box gets about 720p30 for one viewer.
7. Background limits on iOS: no camera, mic or sensors from a backgrounded client. The HALs must degrade gracefully, which the camera HAL already does.

Sources: [scrcpy releases](https://github.com/Genymobile/scrcpy/releases), [Tango scrcpy versions](https://docs.tangoapp.dev/scrcpy/versions), [Waydroid resize issue #1053](https://github.com/waydroid/waydroid/issues/1053), [scrcpy PR #4469 (resolution changes)](https://github.com/Genymobile/scrcpy/pull/4469). Repository: design/decisions.md (#34, #36, #84, #101, #110, #146, #155, #171, #218, #221), web/src/lib/scrcpy.ts, internal/agent/{camera,microphone,vibration,device,clipboard,scrcpy}.go, images/session/{Geo,Mic,Clip}.java.

### LANE notify
# Lane: notifications, widgets, shortcuts

## 0. Summary of recommendations

| Topic | Recommendation | Effort (eng-weeks) |
|---|---|---|
| Capturing guest notifications | A root `app_process` helper `Notif.java` registers an `INotificationListener` directly with `NotificationManagerService`. This is the same pattern as `Geo.java`/`Mic.java` (decision #59), so no APK and no image change. A companion APK is the fallback if the binder route fails on Android 15/16. | 2–3 |
| Agent and API plumbing | New Agent contract: `GET /v1/notifications` (SSE), `POST /v1/notifications/{key}/{action,reply,dismiss}`. The api or consumer server persists a bounded inbox and fans it out to push targets. | 1.5 |
| Web | Standard Web Push (VAPID + RFC 8291). This is already end-to-end, so no relay is needed. The PWA service worker handles show, close-by-tag and reply. | 1.5–2 |
| Native iOS/Android | A maintainer-run **blind relay** that holds only `routeId → APNs/FCM token`. The payload is end-to-end encrypted to the client's key in the **same RFC 8291 `aes128gcm` format** as Web Push, so the server has one encoder. iOS decrypts in a Notification Service Extension. Android uses an FCM data message and decrypts in the app. | relay 2, crypto 1, iOS 2, Android 1.5 |
| On-demand mode | No notifications while stopped (state this plainly in the UI). Add an **"Always-on eco"** mode (CPU-throttled, screen off) as the recommended middle ground, and optional **wake windows** for on-demand. | 1 |
| Widgets | Phase 1: a **status widget** (online, unread per app, last notification) and a **launch grid** of guest app icons. Phase 3 (optional): a mirrored guest widget rendered to a bitmap. | 2–3 (+4–6 optional) |
| Shortcuts | One deep-link scheme. iOS App Intents (Shortcuts, Spotlight, Siri, Action button, Control Center), Android dynamic and pinned shortcuts, and a web URL plus the PWA manifest `shortcuts`. | 1.5–2 |
| Docs, privacy policy, tests | — | 1 |

**Core total: about 16–20 eng-weeks. With mirrored widgets: about 21–26.**

The most important caveat: **without Google Play Services in the guest, most third-party apps receive no push at all** (they rely on FCM). In that case the listener has nothing to forward except apps that keep their own socket. Notifications are only as good as the GApps/microG story, which is another lane.

---

## 1. What exists in the repo today

- The agent has device actions over the scrcpy control socket and `cmd statusbar expand-notifications` (`internal/agent/device.go:960`). There is **no** notification reading, store or push anywhere (grep of `design/` and `internal/agent` for notification listener, webpush, vapid and widget found nothing relevant).
- Device-side Java helpers already run as dex through `app_process`: `images/session/{Geo,Mic,Clip,Locales}.java`, compiled with D8 in `images/session.Dockerfile:58-74` into `/opt/holtdroid/tools.dex`. `Mic` runs as root (`design/architecture.md:1009`). This is the natural home for a notification helper: no APK, nothing visible in the guest's launcher, and it ships in the session image, not the redroid image.
- `internal/agent/launcher.go` already launches packages. Shortcuts can reuse it.
- The rules still apply (AGENTS.md): every call goes through `internal/contract`; the api stays stateless (subscriptions and inbox in the DB, so the consumer edition needs `database.type: sqlite`); secrets are referenced (the VAPID private key as `file:`/`env:`).

## 2. (a) Capturing notifications in the guest

### Options

| Option | How | Pros | Cons |
|---|---|---|---|
| **A. Root `app_process` listener (recommended)** | `Notif.java` gets `INotificationManager` from `ServiceManager`, implements a `INotificationListener.Stub` and calls `registerListener(listener, ComponentName, userId)`. It streams JSON lines over `localabstract:holtdroid_notif`, the way Mic does with `adb forward`. | No APK, no image change, invisible to the user, same pattern as #59. Real-time posted and removed events with the full `StatusBarNotification` (extras, actions, `RemoteInput`, channel, group, `when`, key). | Hidden-API reflection that differs between Android 11 and 16. **Unverified**: AOSP history shows `isCallerSystem()` accepting `uid == 0`, and `registerListener` ACLs were "system or SysUI" in later versions. Root still passing that check on 15/16 needs a spike (1–2 days). Dies with the process, so the agent supervises and restarts it. |
| B. Companion APK as a NotificationListenerService | A small APK installed by the agent at device creation, granted with `cmd notification allow_listener <pkg>/<svc>`. Hidden from the launcher (no LAUNCHER activity). | Public, stable API. `PendingIntent.send` and `RemoteInput.addResultsToIntent` work normally. The same APK can host widgets (section 4c). | Visible in Settings → Apps, and the user can uninstall or revoke it. Adds an APK build (Gradle) to the repo. |
| C. Poll `dumpsys notification --noredact` | The agent polls and parses. | Trivial. | Polling, a fragile format, no reply or actions, and you can't see removals reliably. Prototype only. |
| D. A priv-app in the image | `/system/priv-app` in holtdroid-redroid. | Cannot be uninstalled. | Couples to the redroid image release cycle. Only worth it if B is chosen and tampering becomes a problem. |

**Decision:** try A first. Fall back to B if the binder ACL rejects root on some version. B is also the place widget hosting lands if that is ever built.

### Event model (contract)

`NotificationEvent { key, package, appLabel, postedAt, channelId, category, groupKey, isOngoing, isGroupSummary, title, text, bigText, subText, conversationTitle, messages[] (MessagingStyle: sender, text, ts), actions[] {index, title, hasRemoteInput, semantic}, iconHash, largeIconHash, pictureHash, removed(reason) }`

- Filter at the source: `FLAG_ONGOING_EVENT` and foreground-service notifications, group summaries (keep them only for count), and per-app mute rules in the server DB.
- Icons go into a content-addressed blob store keyed by hash. The client caches them and they are never put in the push payload (section 3 size budget).
- Replies: the listener holds the `Notification.Action.actionIntent` and `RemoteInput`. `reply(key, actionIdx, text)` fills a `Bundle` through `RemoteInput.addResultsToIntent` and sends the `PendingIntent` with a fill-in intent. With A this is done through `IActivityManager.sendIntentSender` or with a `Context` from `ActivityThread.systemMain()` (unverified; part of the spike). With B it is the normal API.
- Dismiss sync: phone → guest goes through `cancelNotificationFromListener(key)`. Guest → phone sends a "remove" push (see 3.4).
- MCP: add `notifications.list` to `holtdroid_inspect` and `notifications.act` (reply/dismiss/open) to `holtdroid_act`. This is cheap and useful for the developer-tool positioning (0.5 week, included in plumbing).

## 3. (b) Delivery when no client is connected

### 3.1 Web: no relay needed

- The browser gives a `PushSubscription {endpoint, p256dh, auth}`. The server encrypts with RFC 8291 (`aes128gcm`, ECDH P-256 + auth secret) and signs with VAPID (RFC 8292). The push service (Mozilla, Google, Apple) sees only ciphertext. Go library candidate: `SherClockHolmes/webpush-go`; run `evaluate_dependency` first. Alternatively, a ~200-line implementation on the standard library's `crypto/ecdh` + `hkdf`.
- **iOS Safari:** Web Push works only for a web app **added to the Home Screen** (iOS 16.4+), and permission must be requested from a user gesture. Document this in the pairing flow.
- The service worker uses `tag = notification key`. A remove push calls `registration.getNotifications({tag})` and closes them. Reply has no inline text input on most platforms, so `notificationclick` opens the PWA at the reply sheet.

### 3.2 Native apps: blind relay operated by the maintainer

APNs and FCM need the **app publisher's** credentials (APNs `.p8` key with team and bundle ID; FCM service account of the Firebase project). Self-hosted servers cannot hold those, so the maintainer runs a relay.

**Pairing and registration flow:**
1. On install, the app gets its APNs or FCM token and calls `POST relay/v1/routes {platform, token}`. The relay returns `{routeId (random 128-bit), routeSecret}`. The app stores both in the Keychain or Keystore (iOS app group, shared with the NSE).
2. The app generates a **P-256 key pair plus a 16-byte auth secret** (the RFC 8291 shape). Optionally it generates one per server to limit blast radius. The private key goes in the Keychain (access group shared with the NSE, `kSecAttrAccessibleAfterFirstUnlock`, so it can be decrypted while the phone is locked) or Android Keystore. On Android the ECDH would be done in the app process with the key wrapped by Keystore, because raw ECDH with a Keystore key is API 31+ only.
3. During pairing (QR or link, other lane), the app sends the server `{routeId, routeSecret, relayURL, p256dh, auth}`. To the server this is just **another push subscription**, of type `relay` instead of `webpush`. One table, one encoder.
4. The server sends to `POST relay/v1/push` with `Authorization: HMAC(routeSecret, ts|body)` and `{routeId, ciphertext (base64url), collapseId, kind: alert|remove|widget, priority}`.
5. The relay looks up the token and sends.
   - **APNs:** `{"aps":{"alert":{"title":"New notification","body":"…"},"mutable-content":1,"thread-id":<opaque>},"c":<ciphertext>}`. The fallback alert text is generic and shown only if the NSE fails.
   - **FCM:** a data-only message `{c: ciphertext}`, priority high for alerts.
6. **iOS NSE:** decrypts, builds the content (title, body, `threadIdentifier = server/device/package`, `categoryIdentifier`, `userInfo` with key and route), optionally downloads the large picture from the user's server with a short-lived token (the NSE has about 30 s and a small memory limit, so the picture is best-effort and skipped on timeout), and calls `contentHandler`.
7. **Android:** `FirebaseMessagingService.onMessageReceived` decrypts and posts a `NotificationCompat`. Use MessagingStyle for conversations, one channel per guest app (created lazily), a group per device, and `RemoteInput` reply.

**What the relay sees:** `routeId`, platform token, timestamp, size, source IP of the server, and kind. No content, no server identity, no user account. A relay database leak exposes push tokens, which attackers can't use without the APNs/FCM credentials.

### 3.3 Size limits

- APNs: 4096 bytes for the whole JSON payload. FCM: 4096 bytes for data. Web Push: about 4 KB, with record size 4096.
- Overhead: RFC 8291 header (86 bytes) + 16-byte tag, base64url ×4/3, and the `aps` JSON (~150 bytes). That leaves **about 2.7–2.8 KB of plaintext**.
- The server builds a compact payload (short keys, CBOR or minified JSON) in priority order: ids → title → text truncated to fit → last 3 MessagingStyle messages → action titles. No images; only hashes, which the client resolves from its cache or the server.
- Use `collapseId` / `apns-collapse-id` = notification key so updates replace rather than stack.

### 3.4 Actions, reply and dismiss on the phone

- **iOS:**
  - Actions require registered categories. Static categories cover `reply`, `open` and `dismiss` (`UNTextInputNotificationAction` for reply).
  - Arbitrary guest action titles ("Mark as read", "Archive") need the known workaround: the NSE calls `setNotificationCategories` with a dynamic category before returning. Its reliability is **unverified**; treat it as best-effort.
  - Phone-side dismiss is observed only with `.customDismissAction` on the category. The app is then woken briefly in `didReceive response` and POSTs to the server. This needs the server reachable from the phone, with credentials in the shared keychain.
  - Guest-side dismiss → phone needs a **background push** (`content-available`, `apns-push-type: background`, priority 5). It is throttled by iOS and best-effort only. Removing delivered notifications on next app open is the fallback.
- **Android:** reply and actions call the server from a `BroadcastReceiver` with `goAsync()` or WorkManager. A remove data message causes `NotificationManager.cancel`.
- **Web:** see 3.1.

### 3.5 Relay authentication, abuse and rate limits

- The capability is per route, not per server. Only someone holding `routeSecret` can push, and only to one phone. The worst case of a leak is spam to one's own device. The app can rotate or delete a route (`DELETE /v1/routes/{id}`), and unpairing a server rotates the route.
- Rate limits are a token bucket per route: for example 30/min burst and 2,000/day for alerts, plus caps per source IP and globally.
  - **FCM** deprioritizes high-priority messages that don't result in a visible notification (Android 14+ policy; exact thresholds unverified). Send remove and widget kinds as normal priority.
  - FCM also has per-device rate caps (about 240/min and 5,000/hour per device, from memory and **unverified**).
  - APNs throttles silent pushes heavily.
- The relay stamps app-attest style integrity on `POST /routes` (iOS App Attest, Play Integrity) to stop people farming routes. This is optional, phase 2.
- Payload must be ≤ 4 KB and opaque, so the relay can't be used for content abuse beyond one's own phone.
- Ops: a stateless Go service plus a small DB (SQLite/Litestream is enough). Drop tokens on `410 Unregistered` from APNs and `UNREGISTERED` from FCM. Export Prometheus metrics. It can live in this repo as `holtdroid relay`, reusing `internal/telemetry`.

### 3.6 Privacy-policy and store implications

- The relay processes **device push tokens, route ids, IP addresses and timestamps**. That is personal data under GDPR, so the app needs:
  - a privacy policy saying content is end-to-end encrypted and the relay can't read it;
  - log retention (for example 7 days);
  - deletion when a route is deleted or the app uninstalled;
  - App Store privacy label "Identifiers → Device ID (not linked to identity)" (likely; confirm with the App Store Connect questionnaire);
  - the Play Data safety form, same content.
- Content from guest apps (for example messenger texts) never touches the relay in clear. That is the strongest moderation and privacy argument. Put it in the review notes.
- Avoid the Communication Notifications capability and the Time-Sensitive entitlement at first. They invite "what kind of app is this" review questions that don't fit a developer-tool pitch. Communication Notifications can be added later for avatars.
- Notification text naming guest app names is fine. The client's own UI never says "Android" (positioning lane). Fallback alert strings should be "New notification on <device name>".

### 3.7 Self-hosters and forks

- The relay is open source, but only the maintainer's build can reach the store app's APNs and FCM, so self-hosting it only helps forks with their own app IDs.
- For de-Googled Android clients, support **UnifiedPush** as a third subscription type. Its endpoints accept RFC 8291 Web Push encryption, so the server encoder is the same and no relay is needed. About 0.5 week.

## 4. Start-on-demand mode and notifications

While the guest is stopped, no process runs, so **there are no notifications. This is a hard tradeoff, not a bug.** The options to offer:

| Mode | RAM | CPU | Notifications | Notes |
|---|---|---|---|---|
| Always-on | full | full | real-time | — |
| **Always-on eco (recommend as default)** | full | throttled (cgroup `cpu.max`, for example 0.25 core) when no client is connected; screen off | near-real-time | This mostly saves CPU and the VPS's noisy-neighbour complaints. RAM (about 1–2 GB) is the real cost. Implement through the Docker API `ContainerUpdate` in provider-docker. |
| On-demand + wake windows | 0 between windows | spikes | delayed by up to the interval | Start every N minutes (15/30/60) for M minutes (2–3). Boot is 5–11 s (measured for redroid in status.md). FCM-backed apps (with GApps) receive queued messages on reconnect, since FCM keeps them until TTL. Apps that rely on their own sockets or WorkManager may not catch up in a short window. Battery and Doze are not an issue in redroid. |
| On-demand, no windows | 0 | 0 | none | The UI says "Notifications are off while the device is stopped". |
| Paused (`docker pause`, cgroup freezer) | full | 0 | none | Instant resume, but not worth it over eco. |

The reaper already exists (idle sessions). Wake windows are a scheduler in the consumer server (1 week including UI).

## 5. (c) Phone home-screen widgets

| Option | Data path | Refresh | Effort | Value |
|---|---|---|---|---|
| **Status widget** (device online/stopped, unread per app with icons, last notification line) | Each decrypted push (NSE on iOS, FCM service on Android) writes to the app-group store and reloads the widget. The timeline provider can also fetch `GET /devices/{id}/summary` from the server. | iOS: WidgetKit uses a **dynamic 24-hour budget** (no published number; the often-quoted "40–70/day" is **unverified**). Reloads triggered while the app is in the foreground or from widget App Intents don't count. WidgetKit push updates (`apns-push-type: widgets`) have their **own** budget, separate from silent pushes (Apple forum answer). Whether NSE-triggered `reloadTimelines` draws on the shared budget is undocumented. Android Glance: `updatePeriodMillis` has a 30-minute minimum, but FCM-driven `GlanceAppWidget.update()` works at any time. | 1–1.5 | High |
| **Launch grid** (2×2 or 4×2 of guest apps, or "device" tiles with power state) | Static. The icon cache is filled when the app connects. Tapping opens a deep link (section 6). | Practically none needed. | 1 | High; cheap |
| Power toggle (iOS 17 App Intent button / Android Glance action) | The intent calls the server's start/stop. | Doesn't count against the budget. | 0.5 | Medium |
| **Mirrored guest widget** | Inside the guest, an `AppWidgetHost` in the companion APK (option B, granted with `appwidget grantbind --package <pkg>`) binds a provider, inflates `RemoteViews` off-screen and draws a bitmap (PNG ~10–60 KB). The server stores it and the phone widget fetches the image over the network. | Within the budget. Images can't ride the 4 KB push; send a "changed" ping, then fetch. | 4–6 | Medium. Collection widgets (`RemoteViewsService` lists) and animated or `Chronometer` views render poorly, and taps can only open the full device. Being a picture of another OS's UI is a moderation risk on iOS, and visual proximity to "screen recording" is a privacy risk. **Defer.** |
| Screen thumbnail widget | Periodic screenshot. | — | 0.5 | Rejected: conflicts with the "no screen recording" requirement. |

Native renderers to use: iOS WidgetKit (SwiftUI; App Intents for configuration such as choosing which device and app), Android Jetpack Glance. Web has no widgets. Windows/macOS desktop widgets are out of scope.

## 6. (d) Shortcuts to guest apps

- **Deep link format:** `<scheme>://open?s=<serverId>&d=<deviceId>&p=<package>`, plus a universal link / App Link variant on the maintainer's domain for web fallback. Ids are local pairing ids, never hostnames; that keeps the user's server addresses out of URLs and is also the repo rule.
- **On the server:** `POST /devices/{id}/launch {package}`. If the device is stopped (on-demand), start it first, show the boot splash (5–11 s), then call `internal/agent/launcher.go`. The client opens the stream when the launch completes.
- **iOS:** an `AppEntity` "Remote app" (query = the cached app list per device) and an `OpenRemoteAppIntent` (`openAppWhenRun`). This gives:
  - Shortcuts, Spotlight, Siri, the Action button, and Control Center controls (iOS 18 `ControlWidget`);
  - "Add to Home Screen" through the Shortcuts app. Whether that still launches via Shortcuts first is **unverified** for iOS 26, and custom icons are limited.
  - iOS doesn't allow true third-party home-screen icons, so the launch-grid widget is the better "icons on the home screen" answer.
- **Android:**
  - `ShortcutManagerCompat.pushDynamicShortcut` for recently used guest apps (long-press the client icon);
  - `requestPinShortcut` with the guest app's icon as an adaptive icon, giving real home-screen icons;
  - optionally Android 15+ app widgets previews.
- **Web/PWA:**
  - manifest `shortcuts` (static, built at manifest time; the server can render the manifest per owner, but browsers cache it);
  - the URL `/open?d=…&p=…` works as a bookmark.
  - Advanced, optional: serve a separate scope and manifest per guest app (`/a/<device>/<pkg>/`) so each installs as its own home-screen web app with its own icon. On iOS each installed web app has **its own** Web Push subscription, which can confuse users, so keep it optional (+1 week).

## 7. Plan (fits into the overall roadmap)

1. **Spike (1 week):** `Notif.java` root listener on Android 11, 14 and 16 redroid. Confirm `registerListener` as uid 0, the reply `PendingIntent` route, and `cancelNotificationFromListener`. Decide between A and B.
2. **Guest → server (2.5 weeks):**
   - helper, agent SSE stream, Agent contract (`design/contracts.md`), goose migration for `notifications` and `push_subscriptions` (bounded: for example the last 500 per device, oldest dropped first);
   - an inbox UI in the web panel;
   - MCP `notifications.*`.
3. **Web Push (1.5–2 weeks):** VAPID key as a secret ref, service worker, subscription UI, remove and close handling, the iOS home-screen hint.
4. **Relay plus E2E (3 weeks):** `holtdroid relay` subcommand (APNs token auth, FCM HTTP v1, routes, HMAC, rate limits, metrics) and a shared RFC 8291 encoder for both subscription types. Write a decision entry for the relay scheme.
5. **Native clients (3.5 weeks):** iOS NSE, categories, reply and dismiss; Android FCM service, MessagingStyle and reply.
6. **Modes (1 week):** eco throttling through provider-docker `ContainerUpdate`, wake-window scheduler.
7. **Widgets and shortcuts (3.5–5 weeks):** status widget, launch grid and power toggle on both platforms; App Intents, Control, pinned and dynamic shortcuts; launch-on-connect.
8. **Optional:** mirrored guest widgets (4–6), UnifiedPush (0.5), per-app PWAs (1).

**How much fits into the current codebase:** steps 1–3 and 6 are holtdroid-native and useful for the team edition too (notification inbox and MCP for testing push flows is a real QA feature). Build them in the existing agent, contract and api, not a fork. The relay is a new subcommand of the same binary, deployed separately by the maintainer. Native-client work lives in the client repositories.

## 8. Risks

- **Hidden-API drift (A):** the listener registration can break on a new Android release. Mitigations: contract tests on each redroid version in CI (golden events) and the B fallback.
- **No GApps, no pushes:** see section 0. Without Play Services or microG, most consumer apps never post the notification in the first place.
- **iOS background limits:** dismiss sync and widget refresh are best-effort. Silent pushes are throttled, the widget budget is undocumented, and the NSE has a ~30 s / small-memory limit (images are best-effort).
- **Relay is a single point of failure and a running cost** for the maintainer. It is cheap (KB-sized messages), but it needs uptime, APNs key rotation and abuse monitoring. If it is down, web push still works and native notifications are lost (APNs stores only the last message per collapse id while the device is offline).
- **Store review:** relaying another device's notifications plus mirrored widgets can read as "a phone inside a phone". Keep the copy developer-oriented ("remote test device notifications"), avoid Communication Notifications at first, and keep mirrored widgets out of v1.
- **Key loss:** reinstalling the app means new keys and routes, so the server has to drop stale subscriptions when the relay returns 410/404.

Sources:
- [Apple: Keeping a widget up to date](https://developer.apple.com/documentation/widgetkit/keeping-a-widget-up-to-date)
- [Apple: Updating widgets with WidgetKit push notifications](https://developer.apple.com/documentation/widgetkit/updating-widgets-with-widgetkit-push-notifications)
- [Apple forums: WidgetKit APNs pushes vs NSE reloads (iOS 26)](https://developer.apple.com/forums/thread/839182)
- [Apple forums: Push notifications for widgets](https://developer.apple.com/forums/thread/787892)
- [AOSP mirror: NotificationManagerService caller checks](https://gitlab.e.foundation/e/os/android_frameworks_base/-/commit/910aff5f6b5ba9611db17b493f0a5fdb9c6d746e)
- [AOSP: Fix isSystemUi ManagedServiceInfo bool](https://gerrit.omnirom.org/plugins/gitiles/android_frameworks_base/+/8275516c92f40139ccb0e1e2c29d1d6b761561b3%5E1..8275516c92f40139ccb0e1e2c29d1d6b761561b3)
- [Android: NotificationListenerService](https://developer.android.com/reference/android/service/notification/NotificationListenerService)

Repo files referenced:
- `images/session/Geo.java`
- `images/session.Dockerfile`
- `internal/agent/device.go`
- `internal/agent/launcher.go`
- `design/architecture.md`
- `design/decisions.md`

Facts stated from memory and not checked against sources this session: the APNs and FCM 4 KB limits, the iOS 16.4 home-screen requirement for Web Push, the ~30 s NSE limit, and the FCM per-device rates.

### LANE stores
# Lane report: App Store / Google Play moderation and positioning for a personal edition of Holtdroid

Research date: 2026-12-03. Apple guideline text was quoted from the live developer.apple.com page. App Store presence was checked through the public iTunes Search/Lookup API (US storefront). Anything I could not confirm against a primary source is marked **[unverified]**.

## 1. Bottom line

1. **On the App Store this can be published as a generic remote-device client, not as an emulator.** Apple removed **Andarium** (an Android emulator that ran locally on the iPhone and installed APKs) on **2026-11-20**, roughly 32 hours after it went live. Reports say Apple cited 2.5.2 and 1.1 and told the developer that "Android emulators are banned". Russian press framed the story around running delisted Russian bank apps (T-Bank, RuStore) on iPhone.
   - The iOS client must never execute guest code locally. It only shows a video stream and sends input to a server.
   - Never ship an offline or local mode.
2. **Remote "cloud phone" clients are tolerated today.** All of these are live in the US store as of 2026-12:
   - Redfinger (Utilities, 17+, updated 2026-11-10)
   - DuoPlus Cloud Phone
   - AFKPal – Cloud Phones (openly sells "AFK farming")
   - CloudMoon
   - LDPlayer: Cloud Phone
   - Phones-Cloud
   - FoxPhone

   **None of their US descriptions contains the word "Android".** UGPhone (id6445941300) now returns 404 in the us/gb/ca/jm/sa/bj storefronts, which suggests it was removed; the reason is **[unverified]**.
3. **The rule that actually applies is 4.2.7 (Remote Desktop Clients).** Its strict sub-rules (a)–(e), including **"(e) Thin clients for cloud-based apps are not appropriate for the App Store"**, apply only when the app "acts as a mirror of specific software or services rather than a generic mirror of the host device".
   - The client must therefore look and behave like a **generic remote display of a machine the user owns or rents**, like Jump Desktop, Screens, RealVNC, Windows App Mobile or UTM Remote.
   - It must not look like a portal to particular apps. Home-screen widgets and shortcuts to apps inside the device are where this framing is most at risk (section 5).
4. **"Developer tool" positioning is credible only because Holtdroid really has developer features**: WebView DevTools, logcat, MITM, MCP, UI tree and selectors.
   - Consumer features (always-on device, notification forwarding, app shortcuts, camera passthrough) should be described as properties of a long-running remote test device.
   - Do not hide the consumer use, but do not advertise it either. A reviewer who sees "keep WhatsApp running 24/7" will apply 4.2.7(e), 4.7 or 2.3.10.
5. **Do not ship the consumer client under the "Holtdroid" name.**
   - "droid" reads as Android, which is a 2.3.10 risk ("names, icons, or imagery of other mobile platforms").
   - **DROID is a registered Lucasfilm trademark, licensed to Verizon/Motorola for phones.** That is a 5.2.1 risk and a real trademark risk in the phone category.
   - The open-source server can keep the Holtdroid name on GitHub and the web. The store client needs a neutral name.

## 2. Guidelines that matter (Apple, current text)

| Guideline | What it says (short) | Impact on us |
|---|---|---|
| **2.5.2** | No downloading or executing code that changes the app's features, "including other apps". | The cause of Andarium's removal. Our client decodes video only; keep all guest execution on the server. Do not run an install-APK UI inside the iOS app as a feature (see the wording section). |
| **2.3.10** | No "names, icons, or imagery of other mobile platforms or alternative app marketplaces in your app or metadata, unless there is specific, approved interactive functionality". | No "Android" in name, subtitle, keywords, description, screenshots, purpose strings or the app's own UI. The streamed guest picture is the risky part of screenshots (see the demo strategy). Counter-example: "Remote · scrcpy" (live, 2026-11) says "Android" 9 times because it controls a physical phone the user owns. That fits "approved interactive functionality", but it is not a safe precedent for us. |
| **4.2.7** | Generic mirror: allowed. Specific-software mirror: LAN only, PC or console only, no store-like UI, "(e) thin clients for cloud-based apps are not appropriate". | The core rule. Frame it as a generic remote screen of the user's own server or device. No app catalog in the client, and no purchases of software. |
| **4.7 / 4.7.2 / 4.7.3** | Streaming games and mini apps: you answer for the content; "may not extend or expose native platform APIs … without prior permission"; consent "in each instance" before sharing data or permissions. | Not formally our category. But forwarding the camera, microphone, accelerometer, location and pickers looks like "exposing native APIs to software". Mitigation: each passthrough is user-initiated, toggled per session and per device, covered by a system permission prompt, and shown with an on-screen indicator. |
| **2.1 / Before You Submit** | Provide a demo account and keep the "back-end service" on during review. | A hosted demo server is mandatory (section 6). |
| **3.1.1 / 3.1.3(f)** | Unlocking features requires IAP; free companions to paid web hosting are exempt if there is no purchase and no call to action. | The free open-source client with a self-hosted server has no issue. If we ever sell hosted devices or a paid relay tier, either use IAP or keep the app completely free with no link to buy. |
| **4.5.4** | Push "must not be required … should not be used to send sensitive personal or confidential information". | Forwarded notifications from guest apps (messages, OTPs) count as sensitive. Use end-to-end encryption: the APNs payload is ciphertext, decrypted in a Notification Service Extension with a key held on the phone. Make it opt-in, per device and per app, and the app must work without it. |
| **5.1.1 / 5.1.5** | Privacy policy, clear purpose strings, consent before transmitting location. | Purpose strings in developer-tool language. Location only "When In Use"; never request Always. |
| **5.2.1** | No third-party trademarks without permission. | Name (DROID, Android), the robot logo, the Google Play logo and app icons in screenshots. |
| **4.4** | Widgets and extensions must be disclosed in the description; no ads in them. | Describe the widgets and their purpose. |
| **Age rating** | Answer honestly. | The guest has a full browser, which means unrestricted web access. Expect the top band (17+ / 18+ under Apple's 2025 age-rating update **[exact label unverified]**). Redfinger and Phones-Cloud are 17+. |

## 3. Google Play

- **Brand:** "Android" may be used as a descriptor ("test devices running Android apps"), never as the product name. Write "for Android" style only in descriptive text, and add "Android is a trademark of Google LLC" where it is used. Mentioning Android on Play is low risk, unlike on Apple.
- **Device and Network Abuse:** forbids unauthorized interference with devices, networks or services and bypassing FLAG_SECURE. "On-device Android container" apps must honor `REQUIRE_SECURE_ENV`. Our client is not on-device, so this does not apply.
  - Still, never add anything that defeats FLAG_SECURE in the guest. That fits "no screen recording".
- A search snippet attributed to Play policy reads: "apps that give access to other apps or software without installation must ensure that all the content they provide access to adheres to all Google Play policies". I could not locate the exact page **[unverified]**.
  - Mitigation: we provide no catalog; the user runs their own device.
- **Permissions and declarations to plan for:**
  - Android 14+ foreground-service types `camera`, `microphone` and `location` need Play Console declarations with video proof if passthrough continues in the background. Recommendation: passthrough only while in the foreground.
  - Do not request `ACCESS_BACKGROUND_LOCATION`.
  - Avoid `VpnService`: tunnel over TLS/QUIC/WebSocket instead. `VpnService` triggers the VPN policy declaration.
  - Do not use the Accessibility API.
  - `QUERY_ALL_PACKAGES` is not needed.
- **Data safety form:** declare the relay push token as a device identifier used for app functionality. Content that the user's server streams to the user's phone is not collected by us.
- **New personal developer accounts** must run a closed test with 12 testers for 14 days before production **[from memory, verify in the Console]**. Use an organization account, or budget 2–3 calendar weeks.
- **Android developer verification for apps installed outside Play** is rolling out from 2026 in some countries **[unverified scope]**.
  - Matters if the Android client is also distributed as an APK or through F-Droid.
  - Does not affect apps users install inside the guest: the guest is an uncertified device **[inference]**.

## 4. Positioning, naming, wording

**Recommended positioning:** "Self-hosted remote test devices. Run persistent mobile test devices on your own server and use them from your phone, tablet or browser, with a native keyboard, real sensors, camera, files and notifications, plus debugging tools and an MCP endpoint for AI agents."

- Store category: **Developer Tools** as primary (Apple has it; it signals intent and it is where reviewers who know adb-style tools sit), **Utilities** as secondary.
- Make the client a **generic remote-device client**. It should also connect to a **physical phone** through provider-physical or plain adb-over-network.
  - This is the strongest 4.2.7 argument: "a generic mirror of a host device you own".
  - It also justifies the developer framing.

**Naming.** Pick a neutral word with no "droid", "andro", "bot" or "robot" and no Google green. The candidates below need a USPTO/EUIPO and App Store name-uniqueness check; none has been checked **[unverified availability]**:
- Holt Remote
- Holtbench
- Holt Devices
- Holt Console
- Tether-/Relay-style coined names

The existing "Holt" prefix keeps a link to the open-source project without the trademark problem. The server and web panel can stay "Holtdroid" because the web is not under App Store rules. Even so, the web panel should follow Google's brand rules and should not use the robot logo (decision #127 already avoids Google artwork).

**Wording do / don't (Apple metadata, the client UI, purpose strings):**

| Do | Don't |
|---|---|
| "remote test device", "your device", "device on your server" | "Android", "APK", "Google Play", "emulator", "virtual phone on iPhone" |
| "connect to devices you host", "self-hosted" | "cloud phone", "run any app on iPhone", "apps that aren't on the App Store" |
| "install builds for testing", "upload files to the device" | "install APKs", "app store", "download apps", any catalog or grid of app icons |
| "debug WebViews, inspect network, read logs, automate with AI agents (MCP)" | "24/7 farming", "multi-account", "bypass region", "use bank apps" |
| "simulate location for testing" | "fake GPS", "change your location to …" |
| "get notified about events on your device" (E2E encrypted, opt-in) | "receive WhatsApp/Telegram messages from your cloud phone" |
| Purpose strings: "Lets the remote test device you're controlling use this camera while you test." | Vague strings, or ones that name the guest OS |

Guest OS neutralization helps screenshots and the review video but is not needed for compliance at runtime:
- a neutral boot animation;
- the existing Launcher3 home-screen edits (decision #126) with a neutral wallpaper;
- the client never prints `ro.build.version.*` as "Android 16"; it shows a "Device image 16" style label or a model name.

Settings screens inside the stream will still say Android. That is acceptable at runtime but should not appear in store screenshots.

## 5. Feature-by-feature review risk (iOS)

| Feature | Risk | Mitigation |
|---|---|---|
| Video stream plus multi-touch, native keyboard, adaptive resolution | Low | Standard remote-desktop features (Jump Desktop, Screens). |
| Camera / microphone passthrough | Medium (4.7.2, 5.1.1) | Per-session toggle, system prompt, on-screen recording-style indicator, purpose strings. |
| Accelerometer / gyro | Low | No permission needed; still a per-session toggle. |
| Real location passthrough | Medium | When In Use only, toggle, indicator. |
| Fake location | Medium | Call it "location simulation for testing" (Xcode and Android Studio offer the same). Show a visible "simulated" badge. |
| Native photo/file pickers sending files to the device | Low | PHPicker needs no library permission. Never label it "install app". |
| E2E-encrypted push relay | Medium (4.5.4) | Opt-in per device and per app; Notification Service Extension decryption; app works without it; privacy policy describes the relay (stores only push token + routing id + ciphertext in transit). |
| Home-screen widgets / shortcuts that open a specific app inside the device | **High (4.2.7 specific-software mirror, 4.2.7(d) store-like, 5.2.1 third-party icons)** | Ship v1 with device-level widgets (status, wake, open device) and App Intents "open device X". Add per-app shortcuts later, show only user-assigned labels and icons fetched at runtime from the user's server, and keep them out of screenshots and metadata. |
| Upload a build or APK from the iOS Files app | Medium (2.5.2 optics) | Generic "Send file to device"; installation happens in the stream or through the server's API. |
| MCP endpoint | Low | Server-side; the client only shows a toggle or the URL. |
| Always-on vs start-on-demand | Low | Server feature. |
| GApps or an alternative store inside the guest | High if visible | Never in screenshots or metadata; never preinstalled in images we publish (see section 8). |

## 6. Review-demo strategy

1. **Hosted demo server** on a small VPS (or the maintainer's cluster with a placeholder hostname in tracked files), running exactly the Docker product.
   - One shared "Review device", reset nightly from a snapshot.
   - Egress limited (no Play Store or GApps image; apps preinstalled: the holtdroid-webview test browser plus a sample app with a WebView and logs).
   - A neutral launcher.
   - Rate limits, plus alerts when the device stops or is used.
2. **Demo credentials** in the App Review notes: server URL plus a password, or a pairing QR code (Apple explicitly allows "a sample QR code"). Use a password, not a passkey, for review because passkeys cannot be handed over. Rotate the password after approval.
3. **Optional built-in "Try demo device" button** that connects to the demo server read-only or time-limited (10 minutes). This lowers 2.1 and 4.2 "requires external setup" friction. Apple calls a demo mode instead of an account an exception needing prior approval; a demo server account is the normal path.
4. **Review notes:**
   - A 60–90 s screen video: `docker run` on a VPS → pair → debug a WebView → logcat → simulated location.
   - State explicitly: "Generic remote display of a device the user hosts; no code executes on the iPhone; comparable to Jump Desktop / UTM Remote".
5. **Screenshots:** the client chrome, the device list, the DevTools/log/network panels and a neutral sample app. No guest settings, no Play logo, no third-party app icons, no Google-style navigation bar where avoidable.
6. **Keep the demo server alive permanently.** Every update is re-reviewed, and Apple re-checks after complaints.

## 7. How open source and self-hosting affect review

- Self-hosted with no paid tier in the app is the cleanest IAP position (3.1.3(f)-like; no purchase calls to action).
- Requiring the user's own server is normal (Jump Desktop, Screens, Moonlight, UTM Remote), but it makes the demo server mandatory.
- **Licenses:**
  - Apache-2.0 (Holtdroid, scrcpy) and MIT (Tango) are App Store-compatible.
  - Avoid GPL code in the iOS client (the VLC precedent); decode with VideoToolbox / MediaCodec, not FFmpeg.
- Open source cuts both ways. Anyone can fork the client with "gray" features (anti-detect, integrity spoofing) under another name, and reviewers and press may tie forks to our listing. Keep the store build curated: features that exist only to evade detection do not go into the main repo.
- An Andarium-style backlash is driven by publicity. Our own docs, README and community channels count as "marketing" to a reviewer who searches. Keep them developer-focused.

## 8. Gray-area use: honest note

**Expected real-world uses of a persistent, self-hosted device with a native mobile client:**
- running region-locked or delisted apps (Russian bank apps on iPhone were exactly the Andarium story);
- multi-accounting and "antidetect" farms (the GeeLark/DuoPlus market);
- AFK game farming (AFKPal says so openly);
- geo-restriction bypass with simulated location plus VPN;
- SMS or verification farming.

**Technical reality limits much of this, which helps the honest positioning:**
- Since May 2025 Play Integrity's MEETS_BASIC_INTEGRITY requires platform key attestation on Android 13+ (Google docs, Dec 2024 post). A redroid container has no hardware-backed attestation, so it fails device integrity and most likely basic integrity as well **[inference, not tested]**.
- Banking, wallet, many games and DRM apps will refuse to run or degrade (Widevine L3 only **[unverified for redroid images]**).
- The fix that circulates in the community (PlayIntegrityFix-style leaked keyboxes and fingerprint spoofing) violates Google's terms and turns the project into an evasion tool. **Do not ship it, script it or document it.**

**GApps:**
- Google Mobile Services are not licensed for redistribution on uncertified builds. Never publish images with GApps.
- Users may add MindTheGapps or OpenGApps themselves and register the GSF id at Google's uncertified-device registration page **[per-account limits unverified]**.
- Offer **microG** (Apache-2.0) and **F-Droid / Aurora Store** as documented optional add-ons, installed by the user and opt-in, never in store metadata.

**Device identity:** do not add IMEI, Android ID or fingerprint randomization or other "antidetect" features to the personal edition. That is the line between a test device and a fraud tool, and it keeps store and legal risk low.

**How the developer-tool framing interacts with this:** it is defensible because the developer features are real. It does not protect the listing if the project or community is publicly known for one of the uses above. Apple judges actual use and press; Andarium came down within about 32 hours of coverage.

Concretely:
- no sanctioned-bank or "geo-unlock" content in our docs, issues or channels;
- simulated location is labeled and visibly badged;
- notification forwarding is E2E and opt-in;
- the relay ToS forbids abuse, and we can revoke relay tokens.

## 9. Landscape (for positioning, not competition)

- **Consumer cloud phones** (Redfinger, LDPlayer Cloud, DuoPlus, AFKPal, CloudMoon, UgPhone, VMOS Cloud, GeeLark): hosted and paid, marketed for gaming, farming and multi-accounting, Utilities/Entertainment categories, no "Android" in iOS copy.
  - Our differentiator: **self-hosted, private, open source, persistent, developer tooling plus MCP**.
  - No self-hosted competitor has native iOS/Android clients with sensor, camera and picker passthrough **[based on searches; no such project found]**.
- **Self-hosted building blocks** (redroid with ws-scrcpy, the experimental Kasm redroid image over KasmVNC, Waydroid on desktop Linux, BlissOS / Android-x86): no polished multi-device client, no backups, no push. The usual setup is `docker run` plus scrcpy on a desktop.
- **Developer SaaS:**
  - Genymotion SaaS: $0.06/min per device or about $149–186/month per device unlimited; PaaS $0.50/h.
  - Anbox Cloud (Canonical): enterprise, usage-based on AWS Marketplace, 5-day trial, releases in March/June/November, aimed at cloud gaming and automated testing.
  - A self-hosted personal edition on a $10–20 VPS is a strong price story against both.
- **Remote-desktop precedents on iOS:** Jump Desktop, Screens 5, RealVNC, AnyDesk, Windows App Mobile, Moonlight / Steam Link (LAN game streaming), Shadow PC (cloud PC, back after its 2020 removal), UTM Remote (VMs on your Mac). Cloud PCs being allowed (Shadow, Windows App Mobile) is the closest analogue to our framing.

## 10. Recommendations and effort (this lane only)

| # | Work | Engineer-weeks | Calendar |
|---|---|---|---|
| 1 | Name, trademark search (USPTO/EUIPO/App Store), icon, neutral brand kit | 0.5–1 (+ optional trademark counsel) | 1–2 wk |
| 2 | Neutral guest presentation: boot animation, launcher/wallpaper, version labels in the client, screenshot device | 1–1.5 | — |
| 3 | Hosted review demo server: Docker product, nightly snapshot reset, egress limits, monitoring, demo credentials | 1–1.5 | — |
| 4 | Store metadata for both stores: copy, screenshots, review video, privacy policy, Apple nutrition labels, Play Data safety, FGS/location declarations | 1–1.5 | — |
| 5 | Compliance hooks in the client: per-session passthrough toggles and indicators, When-In-Use location, simulated-location badge, opt-in E2E push with Notification Service Extension decryption, in-app privacy link | 1 (on top of feature work) | — |
| 6 | Docs and positioning for the GApps/microG optional add-on, an acceptable-use page, the relay ToS | 0.5 | — |
| 7 | Review iterations plus Play closed testing (12 testers / 14 days if a personal account) | 0.5–1 | 3–6 wk |
| | **Total** | **≈5.5–8** | **≈6–10 wk** to both stores |

**Sequencing:**
1. Ship the **web panel and Web Push first** (no store risk).
2. Then the **Android client on Play**, where the risk is lower and "Android" is allowed descriptively.
3. Then **iOS with device-level widgets only**.
4. Add per-app shortcuts and camera/microphone passthrough in a later iOS update, once the listing is established.

That way each feature that carries review risk can be rejected on its own without losing the listing.

**Top risks, ranked:**
1. Apple reclassifies the app under 4.2.7(e), or as an "Android emulator", after press or complaints (Andarium precedent; UGPhone apparently gone).
2. "droid" or "Android" in branding (2.3.10 / 5.2.1).
3. The gray-use reputation reaching reviewers.
4. Passthrough read as exposing native APIs (4.7.2).
5. Sensitive content in push (4.5.4).
6. The demo server down during review (2.1).
7. Play foreground-service and location declarations.
8. GMS licensing if images with GApps are ever published.

Sources:
- [Apple App Review Guidelines (live)](https://developer.apple.com/app-store/review/guidelines/)
- [Notebookcheck: Apple removes Andarium](https://notebookcheck.net/Apple-removes-Android-emulator-for-iPhone-shortly-after-App-Store-debut.1455244.0.html)
- [iPhones.ru on Andarium and bank apps](https://www.iphones.ru/iNotes/apple-udalila-emulyator-android-iz-app-store-on-pozvolyal-zapuskat-prilozheniya-rossiyskih-bankov-na-iphone)
- [GSMGoTech on the Andarium removal](https://www.gsmgotech.com/2026/11/apple-removes-andarium-android-17.html)
- [Google Play Device and Network Abuse](https://support.google.com/googleplay/android-developer/answer/9888379?hl=en)
- [Android brand guidelines](https://developer.android.com/distribute/tools/promote/brand)
- [Play Integrity improved verdicts](https://developer.android.com/google/play/integrity/improvements)
- [Android Developers blog, Dec 2024](https://android-developers.googleblog.com/2024/12/making-play-integrity-api-faster-resilient-private.html)
- [Android Authority on hardware attestation](https://www.androidauthority.com/google-play-integrity-hardware-attestation-3561592/)
- [Anbox Cloud](https://canonical.com/anbox-cloud)
- [Anbox Cloud on AWS Marketplace](https://aws.amazon.com/marketplace/pp/prodview-aqmdt52vqs5qk)
- [Genymotion SaaS pricing docs](https://docs.genymotion.com/usage/saas/pricing/)
- [redroid docs](https://github.com/remote-android/redroid-doc)
- [Kasm redroid image](https://hub.docker.com/r/kasmweb/redroid)
- [Phones-Cloud on the App Store](https://apps.apple.com/app/id6547850564)
- iTunes Search API, US storefront (queried 2026-12-03)
- Repository: `design/decisions.md` (#127 on Google artwork, #126 launcher, #207 provider-docker)

### LANE arch
# Lane report: system architecture, auth, multi-server, storage

## 0. Summary

- **Build it into the current repo, binary and images. Ship it as a separate *edition*, not a separate product codebase.** It would be `holtdroid personal`, with its own compose file and a trimmed UI. About 70% of what it needs already exists:
  - `provider-docker` (#207/#208)
  - `internal/session`
  - the agent (scrcpy, camera, mic, GPS, clipboard)
  - the passkeys, recovery links and access tokens in `internal/users`
  - MCP (#205)
  - the SSH/yamux tunnels and the CA of `sshgateway`
  - sqlite + Litestream (#102)
- **The real gap is that the system has no notion of a persistent device.** Today a session is an ephemeral container plus a per-session volume (`holtdroid-data-<id>` in `internal/provider/docker/docker.go:851`), and both are removed on stop. The edition needs a first-class **Device**: persistent `/data`, a mode, a pinned image tag and snapshots. A **Run** is then a container instance of a Device. This should be a contract extension, and it also helps the team edition (persistent test phones).
- **Storage default:** one sparse btrfs image file per device, loop-mounted *inside the Android container* by `/holtdroid-redroid-init`. That gives instant CoW snapshots, a hard per-device quota, zstd compression and discard back to the host. It works on a stock ext4 VPS with no reformat and no host mounts. If btrfs isn't available, the fallback is a plain volume with stop-and-copy backups (tar.zst).
- **Auth default:** the existing `users` mode locked to one owner. Browser: passkey first, password fallback (argon2id). Native apps: pair once (QR code, or a sign-in page in ASWebAuthenticationSession / a Custom Tab), then hold a hardware-backed device key that gets short-lived tokens bound to that key. Recovery: a CLI on the host.
- **Server-side effort:** about **20–26 engineer-weeks**, not counting the native clients (another lane). That includes about 4 for the relay.

## 1. Component diagram

```
                         ┌──────────── maintainer relay (separate service/repo) ─────────────┐
                         │ relay-push: APNs/FCM sender, opaque E2E blobs, per-server quota   │
                         │ relay-tunnel (opt): <id>.relay.example, SNI passthrough over yamux│
                         │ relay-account (opt): encrypted server list sync for native apps   │
                         └───────▲──────────────────────▲───────────────────────▲────────────┘
                     HPKE blob + │ push handle          │ TLS passthrough (NAT)  │ E2E list blob
                                 │                      │                        │
 Browser (PWA, Web Push) ─HTTPS──┤                      │        Native app (iOS/Android; N servers)
 Native app ── HTTPS/WSS, key-bound token ──────────────┤                        │
                                                        ▼                        │
┌──────────────────────────── VPS: docker compose ───────────────────────────────┴──────────────┐
│ holtdroid (api, internet-facing, NO docker.sock)                                              │
│   TLS: built-in ACME (autocert) | file | off (behind own proxy)                               │
│   auth: owner (passkey + password + paired-device keys + scoped tokens), rate limits          │
│   devices registry/UI, snapshots API, wake/sleep scheduler, Web Push (VAPID), relay client,   │
│   MCP /api/v1/mcp, sqlite file (+ optional Litestream replica)                                │
│        │ Provider contract (HTTP, shared secret, internal network only)                       │
│ provider-docker (docker.sock; not exposed)                                                    │
│   Device lifecycle: create/start/stop/hibernate, image pull, storage helper runs,             │
│   restart reconcile, snapshot/restore/export via exec in android or storage-helper container  │
│        │ Docker Engine API                                                                    │
│  per device:  [vpn sing-box (opt)] ← android (holtdroid-redroid:<tag>)  ← agent (session img) │
│                                     /data = btrfs subvol from /vol/device.img (named volume)  │
│                                     companion system app: notification listener, DocumentsProvider,│
│                                     sensor/location bridge                                    │
└───────────────────────────────────────────────────────────────────────────────────────────────┘
```

**Keep api and provider as two containers.** In a single process the internet-facing code would hold `docker.sock`, which means host root. The existing contract split is the security boundary. A docker-socket-proxy cannot meaningfully limit "create a container with SYS_ADMIN", so it doesn't add much.

The `holtdroid dev`-style all-in-one process is fine for local use only.

**No new Docker image is required:**
- `holtdroid`, `holtdroid-session` (agent; Frida off by default) and `holtdroid-redroid` are reused.
- The redroid image gains a `personal` flavour or flag: the companion system app, btrfs mount logic in init and a static `btrfs` helper (or Go ioctls via `github.com/containerd/btrfs`, unverified fit).

## 2. Auth for a single-owner panel

### Facts that drive the design
- A WebAuthn RP ID must be a registrable domain that the page is served from. An IP address won't work, so the edition **needs a domain**. That can be the owner's own domain or a relay-issued subdomain (§3).
- Native passkey APIs do not work for arbitrary self-hosted domains:
  - iOS `ASAuthorizationPlatformPublicKeyCredentialProvider` requires `webcredentials:<rp>` in the app's Associated Domains plus an AASA file on that domain.
  - Android Credential Manager requires Digital Asset Links on the RP domain naming the app's signing cert.
  - A published app can't list every user's domain.
- What does work: the web page running WebAuthn for its own origin inside **ASWebAuthenticationSession** (iOS) or a **Chrome Custom Tab** (Android). This is a browser context, so platform passkeys and synced keychains work. Treat it as likely, but **verify in a spike** on iOS 18/19 and Android 15/16.

### Recommended design: `auth.mode: owner`
This is thin sugar over `users`; most code is reused.

**Directory:** `internal/users` with one implicit admin.
- Invites, signup, roles, limits and the approval queue are disabled.
- The first-admin link stays: it is logged on first start (exists today, #103), and `holtdroid owner link` re-prints it.

**Browser sign-in:**
- Passkeys (existing go-webauthn code).
- An optional password, stored as an **argon2id** hash (`golang.org/x/crypto/argon2`) in the DB and set via `holtdroid owner set-password` or from the account page. The current `password` mode compares a referenced secret in constant time; keep that for compatibility, but owner mode should hash.
- Optional TOTP is not recommended. Passkey + password is enough, and TOTP adds UX debt.

**Native app pairing.** Two entry points, the same result:
1. **QR / code from a signed-in browser.**
   - The panel shows a QR code containing `holt://pair?u=<url>&c=<one-time code>&pin=<SPKI sha256 of the server cert or the ACME account key>`.
   - The code is 10 chars of base32, valid for 5 minutes, single use, with 5 attempts. Only its SHA-256 is stored (as invites are stored today).
   - The app generates a P-256 key in the Secure Enclave or Android Keystore (StrongBox if available) and sends `POST /api/v1/pair {code, publicKey(JWK), deviceName, platform, pushHandle?}`.
2. **"Sign in to server" from the app.**
   - The app opens `https://host/pair/app?pk=<jkt>&cb=holt://...` in ASWebAuthenticationSession or a Custom Tab.
   - The owner authenticates with a passkey or password and confirms. The page redirects to the custom scheme with a one-time code, and the app finishes `POST /pair`.

**Requests after pairing:**
- The app signs a server nonce with its key and receives a **15-minute access JWT bound to the key thumbprint** (`cnf.jkt`, DPoP-style, RFC 9449 semantics).
- Every request carries a DPoP proof. WebSocket/scrcpy upgrades carry the token plus a proof in the first message or a subprotocol header.
- No refresh token: re-sign a challenge instead, so stealing a token is useless after 15 minutes.
- **mTLS is not recommended.** Reverse proxies (Caddy, Cloudflare) terminate TLS. iOS client identities from Secure Enclave keys are awkward. Browsers can't do it well.

**Paired devices** live in a new `paired_clients` table: id, name, platform, jwk, created, last_seen, push handle, and a scope (`full` | `view` | per-device list). Revoking a client takes effect immediately because tokens are short-lived and the key is looked up on each refresh.

**MCP and automation tokens:** the existing `hd_` access tokens (`internal/users/tokens.go`, scopes `api|webdriver|mcp`), plus a **device allow-list** and a capability set (`adb`, `snapshots`, `install`) per token. Defaults: MCP tokens get no snapshot restore or delete, and no access to the owner's other servers.

**Rate limiting:**
- `golang.org/x/time/rate`, keyed per IP and globally: `/auth/*`, `/pair`, password login and the pairing-code check.
- Exponential back-off per IP after 5 failures, plus a global password-lockout window. The owner keeps passkey and CLI access.
- Optional `trustedProxies` for `X-Forwarded-For`.
- Audit events (the existing `internal/audit`) for sign-in, pair, revoke and restore.

**Recovery:**
- `docker compose exec holtdroid holtdroid owner recover` prints a single-use recovery link (existing users recovery code) and can reset the password.
- Shell on the host equals owner. Document that.

**Effort:** owner mode, password and rate limits 1.5 ew; pairing and key-bound tokens 2 ew; token device scopes 0.5 ew. **About 4 ew.**

## 3. TLS and reachability

| Setup | How | Default? |
|---|---|---|
| VPS with public IP plus the owner's domain | Built-in ACME via `golang.org/x/crypto/acme/autocert` (TLS-ALPN-01 on :443, or HTTP-01). Certs cached in the data volume. | **Yes**: one container, no Caddy needed |
| Already behind Caddy, Traefik or Cloudflare | `tls.mode: off`, `trustedProxies` | documented |
| Public IP, no domain | Relay subdomain `<random>.<relay-domain>`; DNS A record managed by the relay; ACME on the server itself | optional |
| Behind NAT or CGNAT | Relay tunnel: the server dials out (yamux over TLS, reusing the `sshgateway`/connect tunnel code); the relay routes by **SNI and passes TLS through**; the server gets its cert via TLS-ALPN-01 through the passthrough | optional, later |

Notes:
- With passthrough the relay never sees plaintext or passkeys, and the passkey RP ID is the relay subdomain.
- The relay domain should be on the Public Suffix List. This isolates cookies and passkeys between users and lifts Let's Encrypt per-domain rate limits. Without PSL, Let's Encrypt allows 50 certs per registered domain per week (unverified current limit; check).
- sslip.io/nip.io-style names were considered, but their PSL and rate-limit status is unverified. Don't depend on them.

**Effort:** autocert and config 1 ew. Relay tunnel and DNS 2–3 ew (relay side, later phase).

## 4. Multi-server in one client

- **The client is the source of truth.** It keeps a list of `{serverId, url, certPin?, clientKeyRef, name, devices cache}`. Each server is paired independently, with no shared account and no server-to-server trust. A per-server key means losing one server compromises nothing else.
- `GET /api/v1/server` returns a stable `serverId` (a random UUID generated at first start, stored in the DB), a name, the version and capabilities. The client de-duplicates servers by this id when the URL changes.
- **Optional relay account (opt-in):**
  - Native passkeys *do* work against the publisher's own relay domain, since the app can declare it in Associated Domains and assetlinks. Sign in with Apple or Google is the alternative.
  - The relay stores an **encrypted server list blob**. The key lives in iCloud Keychain or Android Block Store, so the relay can't read URLs.
  - New phones restore the list but still need per-server pairing. Alternatively, an already-paired phone can delegate: it signs an "add client" request, and the server accepts a client key countersigned by an existing paired client (a phase-2 nicety).
  - Servers that use relay push or tunnel register with a server keypair. Discovery is just "servers this account registered".
- **Widgets and shortcuts** need stable deep links `holt://s/<serverId>/d/<deviceId>[/app/<pkg>]`, plus:
  - `GET /api/v1/devices/{id}/apps` (icons via the existing `internal/apk` icon rendering, or `pm`/`dumpsys` from the agent)
  - `GET /api/v1/devices/{id}/summary` (state, unread notification count, thumbnail; widget-friendly, cacheable)
  - Launching a shortcut means waking the device if needed, then `am start` via the agent. Widgets refresh from a background fetch using the paired key; push can trigger a refresh.
- **Device migration between servers** reuses snapshot export/import (§6).

**Effort:** server API 1 ew; relay account and sync 1.5 ew.

## 5. Device model and contract changes

New resource, alongside `Session`. Sessions keep their meaning for the team edition.

```
Device { id, name, imageTag (pinned), mode: always-on|on-demand|scheduled, schedule?, idleSleep,
         screen (w,h,dpi adaptive), quotaBytes, state: stopped|starting|running|sleeping|updating|restoring|error,
         storage: {backend: btrfs|plain, usedBytes, snapshots[]}, createdAt }
```

**Provider contract additions:**
- `PUT/GET/DELETE /v1/devices/{id}`, plus `POST .../start|stop|snapshot|restore|export|import|update`.
- The provider is the source of truth: container and volume labels, plus the existing `stateFile`. This keeps the api stateless per AGENTS.md.
- The api also caches devices in sqlite for UI and history. Losing that cache loses nothing, because `memory` must still work.

**provider-docker changes:**
- The data volume outlives runs.
- On provider start, reconcile: always-on devices whose containers are gone are started again.
- Containers are not reaped by the session TTL.
- No `--restart` policy is used: the provider owns restarts, so health and update rollback logic stays in one place.

**Screen adapts to the client:** `wm size` / `wm density` (or a virtual display via scrcpy `--new-display`) set per viewer on attach and restored on detach. The existing screens code is in `internal/session/screens.go`. Several viewers with different sizes means the last attached wins (a decision to record).

**Recording disabled:** `recordings.enabled: false` is forced by the edition, and the UI hides recordings.

**Effort:** contract, provider and api devices 3–4 ew.

## 6. Persistent storage, snapshots, backups

### Options compared

| Technique | Snapshot speed | Works on stock ext4 VPS | Quota | Notes |
|---|---|---|---|---|
| Host btrfs or ZFS subvolumes | instant CoW | no (needs reformat or extra disk) | qgroups / zfs quota | best, rarely available |
| XFS `cp --reflink` | fast | no (root is usually ext4) | prjquota | Fedora/RHEL/Amazon Linux only |
| overlayfs layers | instant (new upper) | yes | none | layer chains grow; restore and merge are messy; Android writes everywhere |
| qcow2 / loop image with external snapshots | instant | needs qemu-nbd/dm-snapshot | file size | needs nbd/dm in container; complex |
| restic/kopia dedup to local or S3 | incremental, seconds to minutes | yes | none | great offsite; restore = full copy; repo itself needs space |
| **Sparse btrfs image per device, loop-mounted** | **instant CoW** | **yes** (btrfs module in Ubuntu/Debian kernels) | **image size = hard cap** | **chosen** |

### Default: btrfs image per device
**Layout:**
- `holtdroid-dev-<id>` is a Docker named volume containing `device.img`, sparse, created with `truncate` at the quota size (default 32 GiB).
- Inside it: subvolume `data` (live) and `snaps/<ts>-<label>` (read-only).
- Mount options: `compress=zstd:1,discard=async,noatime`.

**Mounting:**
- `/holtdroid-redroid-init` already creates `/dev/loop*` (#208), and the Android container already has `SYS_ADMIN` plus the loop device cgroup rules (`internal/session/devices.go`).
- On start it runs `losetup` + `mount -o subvol=data` on `/data`, then execs Android init.
- No host mount, no mount propagation and no privileged helper.
- When the container stops, the loop device is released.

**Operations:**
- **Snapshot while running:** guest `sync` (agent `adb shell sync`), then a btrfs read-only snapshot via `docker exec` in the Android container. That is atomic and crash-consistent; app SQLite DBs are WAL-safe.
- **"Consistent" option:** additionally `docker pause` (cgroup freezer) around the snapshot. That freezes for under 1 s, which is acceptable.
- **Snapshot or restore while stopped:** the provider runs a short-lived **storage-helper** container (same caps, `holtdroid` image, `holtdroid storage …`) that mounts the image.
- **Restore** (device must be stopped): rename `data` to `trash-<ts>`, then `subvolume snapshot snaps/X → data`, then start, then delete the trash asynchronously.
  - Instant, and undoable until the trash is gone.
  - Semantics: whole device. No per-app restore; the existing per-app saves (#144) stay a separate feature.
- **Discard:** with `discard=async` on the loop device, deleted data is hole-punched in the host file, so freed snapshot space returns to the host.

**Fallback when btrfs is missing:**
- Detection runs in `holtdroid doctor` and the provider's capabilities: kernel module missing, or `mount` returns ENODEV.
- `/data` becomes a plain volume.
- A snapshot means stopping the device (or pausing it with `docker pause`), then writing a tar.zst with PAX xattrs (Android needs ownership, file caps and `security.selinux` xattrs preserved). This is slow and uses the full size, so the UI says so.
- If the host directory supports reflink (XFS/btrfs), use `FICLONE` instead.

### Disk budget policy
- **Per-device quota** = image size. It can be grown online (`truncate` + `btrfs filesystem resize max`); shrinking is not supported.
- **Overcommit guard.** Sparse images can promise more than the disk has, and ENOSPC on the loop file makes btrfs go read-only. To prevent that:
  - The provider watches `statfs` of the Docker volume root.
  - Below `storage.reserve` (default max(5 GiB, 10%)): refuse new snapshots, imports and updates, and warn.
  - Below `storage.critical` (default 2 GiB): first delete the oldest automatic snapshots, then gracefully stop devices that are writing (`sync`, then stop), and alert via push.
  - Optional `storage.preallocate: true` uses `fallocate` instead of sparse files, for people who prefer no overcommit.
- **Usage shown per device:** live data, and the exclusive bytes of each snapshot ("deleting frees X").
  - btrfs **simple quotas** (`squota`, kernel 6.7+, unverified on common VPS kernels) are cheap.
  - Otherwise use a periodic `btrfs filesystem du -s` (cached; can be slow on large trees).
  - Full qgroups are avoided because of their performance cost.
- **Retention:** automatic snapshots daily (configurable), keeping 7 daily and 4 weekly. Manual and pre-update snapshots are pinned and never auto-pruned. Pre-update snapshots expire 14 days after a successful update.

### Export, import and offsite
- **Export** = a read-only snapshot streamed as tar.zst (portable across backends; zstd via `klauspost/compress`), encrypted with `filippo.io/age` to a passphrase or recipient key. It can be downloaded or pushed to `storage` (filesystem or S3; the existing `internal/storage`).
- Incremental `btrfs send -p` streams are a phase-2 optimisation for scheduled offsite backup.
- **Import** creates a new device from an export. This also covers migrating a device to another server.
- Offsite via restic or kopia is not built in. Document running them against an exported or mounted read-only snapshot if users want deduplicated history.

**Effort:** btrfs image, init and helper 1.5 ew; snapshot, restore and retention 1.5 ew; budget guard and usage UI 1 ew; export/import 1 ew; plain fallback 0.5 ew. **About 5.5 ew.**

## 7. Always-on, on-demand and scheduled modes

| Mode | Running | Notifications | Cost |
|---|---|---|---|
| always-on | Container always up. With no viewer the screen is off (`input keyevent SLEEP`), no scrcpy encoder runs and Doze applies. | yes, real time | ~1.5–2.5 GiB RAM, low idle CPU (measure in the spike; current numbers are for busy sessions, #227) |
| on-demand | Stopped; `/data` persists | **none while stopped** | 0 RAM/CPU, disk only |
| scheduled | cron windows (e.g. 08:00–23:00 up), on-demand outside | only in windows | between |

- **Wake:** `POST /devices/{id}/start` happens implicitly when any client attaches, an MCP call targets the device, or a shortcut fires. The client shows "waking" with boot progress; boot is 5–11 s after init (#218), about 15 s to ready.
- **Auto-sleep after idle** (on-demand and scheduled): no viewer, no MCP or API call and no ADB connection for `idleSleep` (default 30 min), then `sync`, then stop. The existing activity and reaper code is reused, but sleep means stop-and-keep rather than delete.
- **Honest constraint for the product pitch:** "notifications while off" is only possible when the guest runs. "Off" must mean *the client app is closed*, not *the device is stopped*. The mode picker should state this.
- `docker pause` as a "light sleep" saves CPU but not RAM, and delivers nothing either. It is not offered as a mode.

**Effort:** 1.5 ew.

## 8. Notifications (server-side data flow)

```
app in guest → NotificationListenerService (companion system app, privileged, preinstalled in personal redroid flavour)
  → agent (local socket / adb forward) → api /internal events
  → (a) Web Push: VAPID, payload encrypted per RFC 8291 (lib: SherClockHolmes/webpush-go, unverified maintenance) → browser push service
  → (b) native: per paired client, HPKE-seal {device, app, title, body, icon hash} to the client's push key
        (separate X25519 key; Go stdlib crypto/hpke — believed added in Go 1.26, verify) →
        POST relay /v1/push {pushHandle, ciphertext ≤ 3.5 KB, collapseKey, priority} signed by the server key
        → relay → APNs (mutable-content=1; Notification Service Extension decrypts) / FCM data message (app decrypts)
```

- The relay sees only ciphertext, timing, size and a handle (not raw APNs/FCM tokens: the client registers its token with the relay, and the relay returns an opaque handle).
- The relay needs per-server rate limits and quota, abuse controls, and server registration with a keypair.
- Notification actions (reply, open) deep-link into the device. Tapping opens the stream and runs `am start` on the notification's content intent, via the agent and the listener's `PendingIntent.send()`.
- The server keeps no notification history beyond an unread counter.

**Effort:** companion listener plus agent bridge 1.5 ew (shared with other lanes); Web Push 0.5 ew; relay service 2–3 ew.

## 9. Guest image updates without losing `/data`

- **What's immutable and what persists:** the system image is immutable (the `holtdroid-redroid:<tag>` layers). `/data` is the persistent btrfs subvolume. "OTA" means switching to a new image tag.
- **Each device pins a tag.** The edition tracks one channel ("latest": currently 16). The provider polls the registry digest daily and the UI offers "Update available".
- **Update flow:**
  1. Automatic pre-update snapshot (pinned).
  2. Stop, then start with the new tag.
  3. Android upgrades `/data` on boot (package rescan, dexopt per `redroid.dexopt`).
  4. Health gate: `sys.boot_completed` within 180 s and the agent ready. On failure, restore the snapshot plus the old tag automatically and mark the update failed.
- **Never downgrade a tag on existing `/data`.** Android does not support SDK downgrade of data. Rolling back is only possible by restoring the pre-update snapshot.
- **Old images:** garbage-collect tags no device references.
- **Unverified:** how often upstream redroid publishes security-patch rebuilds. The holtdroid-redroid CI may need to rebuild monthly to have anything to offer.
- **GApps / other app stores:** user-selectable image *flavour* (variant tag), built by the user or a script, never redistributed by us (licensing). The device is uncertified, so Play Integrity attestation will fail (a known limitation). F-Droid, Aurora Store and other alternative stores are plain APK installs. Switching flavour is an update with the same flow.

**Effort:** 1 ew. Flavour docs and build script 0.5 ew.

## 10. MCP

- Reuse `/api/v1/mcp` (#205) unchanged in shape.
- Add device scoping on tokens: an `mcp` token with a device allow-list. `sessions.launch` maps to "wake device".
- Disable `sessions.stop` semantics that would delete data. In the personal edition "stop" means sleep.
- Snapshot and restore actions are exposed only with an explicit `snapshots` capability.
- Watch links (`/watch/<token>`) stay, scoped per device and short-lived.

**Effort:** 0.5–1 ew.

## 11. Packaging, defaults and positioning

- **One `deploy/personal/compose.yaml`:**
  - `holtdroid` (api; ports 80/443; volume `holtdroid-state` with sqlite, ACME certs and VAPID keys)
  - `provider` (`holtdroid provider-docker`; docker.sock; internal network)
  - Images pulled on demand.
- **Config defaults:**
  - `edition: personal`, `auth.mode: owner`, `database.type: sqlite`
  - `recordings.enabled: false`, `mcp.enabled: true`, `frida: off`, `telemetry: off` (no metrics endpoint exposed publicly, no tracing exporter, no update ping)
  - The update check reads the registry, which reveals only an IP. Make it opt-out-able.
- **`holtdroid doctor` preflight:** binder/binderfs, btrfs module, loop, cgroup v2, arch (arm64: no 32-bit, #208), free disk, ports, and DNS resolving to this host.
- **Edition flag in the UI:** hides sources, recordings, inventory, users, audit and the Pixel-perfect/Figma tools. Shows Devices, Snapshots, Paired clients, Tokens, Storage.
- **Positioning:** "Holtdroid Personal: your own always-on remote test devices", the same OSS project and docs. The store-facing brand and wording belong to another lane. Architecturally the API never needs the word "Android" in client-visible strings, so the native client can be brand-neutral.

**Effort:** packaging, doctor, UI trimming and docs **2–2.5 ew**.

## 12. Plan and estimates (server side)

| Phase | Content | ew |
|---|---|---|
| P0 spike | binder on Hetzner/DO/OVH/AWS/Oracle-ARM stock kernels; btrfs loop inside the redroid container; passkeys in ASWebAuthenticationSession and Custom Tabs on a self-hosted domain; 2-week soak of an always-on device (RAM drift, logcat/tombstone growth, disk); idle RAM/CPU per device | 1.5 |
| P1 | Device resource: contract, provider-docker persistence and reconcile, api, adaptive screen | 3.5 |
| P2 | Owner auth, rate limits, CLI recovery, autocert | 2.5 |
| P3 | Pairing plus key-bound tokens, paired-clients UI, scoped MCP tokens | 2.5 |
| P4 | Storage: btrfs image, snapshots, restore, retention, budget guard, usage, export/import, fallback | 5.5 |
| P5 | Modes: always-on, on-demand, scheduled; wake; idle sleep | 1.5 |
| P6 | Guest updates with health-gated rollback; flavours | 1.5 |
| P7 | Notifications: companion listener bridge, Web Push, relay push service | 4 |
| P8 | Multi-server API, relay account/list sync, deep-link and widget endpoints | 2 |
| P9 | Packaging, doctor, edition UI, docs, decisions entries | 2 |
| **Total** | without native clients and without the NAT tunnel | **~26** (≈20 if relay account and push come later) |
| later | Relay NAT tunnel (SNI passthrough) | 2–3 |

**Order:** P0, then P1, P2, P4 (MVP: a browser-only personal panel with persistent devices and snapshots, about 13 ew), then P3, P5, P6, then P7, P8, P9.

## 13. Risks

1. **Host security.**
   - The provider holds docker.sock (host root).
   - The Android container has SYS_ADMIN on the host kernel, and the user installs arbitrary apps. A guest-root plus container-escape chain would mean VPS root. The memory note says "redroid root is node root" for privileged mode; unprivileged mode narrows that but doesn't remove it.
   - Mitigation: a dedicated VPS, api/provider separation, no `su` in default images, and documentation. Gvisor/Kata are not compatible with binder (unverified, likely).
2. **Kernel availability.** Many cloud kernels lack binder (e.g. Ubuntu cloud kernels may need `linux-modules-extra`; some providers use custom kernels; unverified per provider). A "runs on any VPS" claim is false without `doctor` and a supported-hosts list.
3. **btrfs on loop on overcommitted ext4.** ENOSPC means a read-only filesystem and a scary recovery, so the budget guard is mandatory. btrfs-in-container mounting depends on the host loading the module via request_module (unverified on all hosts).
4. **No GPU on VPS.** Software (`guest`) rendering is CPU-heavy, and CPU cost per active viewer is high (~1+ core encode, #220–#227). Size VPS plans honestly.
5. **Passkey UX on native** depends on the browser-context ceremony. If Apple or Google change their rules, pairing falls back to QR from a browser.
6. **Notifications need the guest running.** The "even when off" expectation must be reframed.
7. **Upstream redroid cadence** for security patches (unverified); the guest may lag behind on patches.
8. **Relay costs, abuse and privacy obligations**, and APNs/FCM credentials, belong to the maintainer. The relay must stay optional, and the panel must be fully usable with Web Push only.
9. **Divergence between editions.** Mitigate with one binary and the edition affecting only defaults and UI. Device persistence lives in shared code and is useful to both editions.

## 14. Unverified items, to check in P0
- Passkeys inside ASWebAuthenticationSession and Custom Tabs on arbitrary domains.
- Go stdlib `crypto/hpke` availability.
- Let's Encrypt limits and PSL status for a relay domain.
- Binder and btrfs modules on specific VPS kernels.
- btrfs squota on those kernels.
- Maintenance status of webpush-go.
- `containerd/btrfs` fitness.
- redroid upstream patch cadence.
- Idle RAM/CPU of an always-on screen-off device.
- GApps behaviour on current redroid 16.

Relevant files read:
- `design/decisions.md` (#102, #103, #144, #207, #208)
- `design/docker-compose.md`
- `design/status.md`
- `internal/auth/auth.go`
- `internal/users/`
- `internal/provider/docker/docker.go` (per-session data volume at line ~851, removed with the session)
- `internal/session/devices.go` (Android caps include SYS_ADMIN)