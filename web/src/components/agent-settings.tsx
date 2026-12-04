import { CopyIcon, ExternalLinkIcon, PlusIcon, TriangleAlertIcon, XIcon } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import type { AgentBackend, AgentBackendName, AgentSettings, AgentStatus } from "@/api/types"
import { HostList } from "@/components/agent-task"
import { icon, Muted, Panel, Pill, tap } from "@/components/kit"
import { Collapse } from "@/components/motion"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import {
  agentCapabilities,
  backendInfo,
  backendLabel,
  backendOf,
  containerView,
  hostProblem,
  limitsText,
  normalizeHost,
  parseCount,
  parseUsd,
  pendingSignIn,
  riskyCapabilities,
  signInState,
  untilText,
  withHost,
  type BackendAction,
} from "@/lib/agent"
import { formatDateTime } from "@/lib/format"
import { capabilityInfo, toggle } from "@/lib/tokens"
import { cn } from "@/lib/utils"

const field = "h-11 rounded-xl bg-card"

function Field({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  )
}

function Toggle({
  title,
  hint,
  checked,
  disabled,
  onChange,
}: {
  title: string
  hint: ReactNode
  checked: boolean
  disabled?: boolean
  onChange: (v: boolean) => void
}) {
  const id = useId()
  return (
    <div className="flex items-center justify-between gap-4 py-1">
      <div className="flex min-w-0 flex-col gap-0.5">
        <span id={id} className="font-medium">
          {title}
        </span>
        <span className="text-[13px] text-muted-foreground">{hint}</span>
      </div>
      <Switch aria-labelledby={id} checked={checked} disabled={disabled} onCheckedChange={onChange} />
    </div>
  )
}

function copy(text: string) {
  void navigator.clipboard?.writeText(text)
}

export function SignInFlow({
  backend,
  busy,
  now,
  onCode,
  onCancel,
}: {
  backend: AgentBackend
  busy?: boolean
  now: number
  onCode: (code: string) => void
  onCancel: () => void
}) {
  const [code, setCode] = useState("")
  const login = backend.login
  if (!login) return null
  const codeId = `${backend.name}-code`
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-semibold">Sign in to {backendLabel(backend.name)}</span>
      <ol className="m-0 flex flex-col gap-3 pl-5">
        <li className="flex flex-col gap-1.5">
          <span>Open the vendor's sign-in page in a new tab and sign in there.</span>
          <a
            href={login.url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex max-w-full items-center gap-1.5 font-mono text-[13px] [overflow-wrap:anywhere]"
          >
            <ExternalLinkIcon className="size-4 flex-none" {...icon} />
            <span className="min-w-0">{login.url}</span>
          </a>
        </li>
        {login.userCode && (
          <li className="flex flex-col gap-1.5">
            <span>Type this code on that page:</span>
            <span className="flex flex-wrap items-center gap-2">
              <span className="rounded-xl bg-card px-3 py-2 font-mono text-[20px] font-semibold tracking-[0.12em] select-all">
                {login.userCode}
              </span>
              <Button
                type="button"
                variant="outline"
                className="h-11 rounded-xl"
                onClick={() => copy(login.userCode ?? "")}
              >
                <CopyIcon {...icon} />
                Copy
              </Button>
            </span>
          </li>
        )}
        {login.needsCode && (
          <li className="flex flex-col gap-1.5">
            <Label htmlFor={codeId} className="font-normal">
              Paste the code the page shows you. It goes straight to the CLI and is never stored.
            </Label>
            <form
              className="flex flex-wrap gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                if (code.trim()) {
                  onCode(code.trim())
                  setCode("")
                }
              }}
            >
              <Input
                id={codeId}
                value={code}
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => setCode(e.target.value)}
                className={`${field} min-w-0 flex-[1_1_220px] font-mono`}
              />
              <Button type="submit" className={tap} disabled={busy || code.trim() === ""}>
                Finish sign-in
              </Button>
            </form>
          </li>
        )}
        {!login.needsCode && <li>Molo notices when you're done; this page updates by itself.</li>}
      </ol>
      {login.error && (
        <Muted role="alert" className="[overflow-wrap:anywhere] text-danger">
          {login.error}
        </Muted>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" className={tap} disabled={busy} onClick={onCancel}>
          Cancel sign-in
        </Button>
        <Muted>The sign-in {untilText(login.expiresAt, now) ?? "expires soon"}.</Muted>
      </div>
    </div>
  )
}

export function BackendRow({
  name,
  backend,
  selected,
  daemon,
  busy,
  error,
  now,
  onSelect,
  onAction,
}: {
  name: AgentBackendName
  backend?: AgentBackend
  selected: boolean
  daemon: boolean
  busy?: boolean
  error?: string
  now: number
  onSelect?: () => void
  onAction: (action: BackendAction, code?: string) => void
}) {
  const sign = signInState(backend, now)
  const experimental = backend?.experimental ?? name === "agy"
  const installing = backend?.installing === true
  const pending = pendingSignIn(backend)
  const details = [
    backend?.account,
    backend?.method,
    backend?.loggedIn ? untilText(backend.expiresAt, now) : undefined,
  ].filter(Boolean)
  return (
    <div
      className={cn(
        "flex flex-col gap-3 rounded-xl border p-3 sm:p-4",
        selected ? "border-primary/50 bg-primary-soft/40" : "border-border",
      )}
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-[1_1_220px] flex-col gap-1">
          <span className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{backendLabel(name)}</span>
            {experimental && <Pill tone="warn">experimental</Pill>}
            {selected && <Pill tone="accent">used for tasks</Pill>}
          </span>
          <span className="text-[13px] text-muted-foreground">
            {backendInfo[name]?.runs ?? name}
            {backend?.installed ? ` · version ${backend.version ?? "unknown"}` : ""}
          </span>
        </div>
        {daemon && (
          <span className="flex flex-wrap items-center gap-1.5">
            {installing ? <Pill tone="accent">Installing…</Pill> : <Pill tone={sign.tone}>{sign.label}</Pill>}
          </span>
        )}
      </div>
      {details.length > 0 && <Muted className="[overflow-wrap:anywhere]">{details.join(" · ")}</Muted>}
      {(backend?.error || error) && (
        <Muted role="alert" className="[overflow-wrap:anywhere] text-danger">
          {error ?? backend?.error}
        </Muted>
      )}
      {daemon && backend && pending && (
        <SignInFlow
          backend={backend}
          busy={busy}
          now={now}
          onCode={(code) => onAction("code", code)}
          onCancel={() => onAction("logout")}
        />
      )}
      <div className="flex flex-wrap gap-2">
        {onSelect && !selected && (
          <Button variant="outline" className={tap} disabled={busy} onClick={onSelect}>
            Use for tasks
          </Button>
        )}
        {daemon && (
          <>
            <Button variant="outline" className={tap} disabled={busy || installing} onClick={() => onAction("install")}>
              {backend?.installed ? "Update" : "Install"}
            </Button>
            {backend?.installed && !pending && !backend.loggedIn && (
              <Button className={tap} disabled={busy} onClick={() => onAction("login")}>
                Sign in
              </Button>
            )}
            {backend?.installed && !pending && backend.loggedIn && (
              <Button
                variant="ghost"
                className={`${tap} text-danger`}
                disabled={busy}
                onClick={() => onAction("logout")}
              >
                Sign out
              </Button>
            )}
          </>
        )}
      </div>
      {backend?.checkedAt && daemon && <Muted>Checked {formatDateTime(backend.checkedAt)}</Muted>}
    </div>
  )
}

function Chips({ items, onRemove, empty }: { items: string[]; onRemove?: (item: string) => void; empty: string }) {
  if (items.length === 0) return <Muted>{empty}</Muted>
  return (
    <div className="flex flex-wrap gap-1.5">
      {items.map((h) => (
        <span
          key={h}
          className="inline-flex max-w-full min-w-0 items-center gap-1 rounded-full bg-surface-2 py-0.5 pr-1 pl-2.5 font-mono text-[13px]"
        >
          <span className="min-w-0 truncate" title={h}>
            {h}
          </span>
          {onRemove ? (
            <button
              type="button"
              aria-label={`Remove ${h}`}
              onClick={() => onRemove(h)}
              className="flex size-7 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-card hover:text-foreground"
            >
              <XIcon className="size-3.5" {...icon} />
            </button>
          ) : (
            <span className="w-1.5" />
          )}
        </span>
      ))}
    </div>
  )
}

const str = (n: number) => (n ? String(n) : "")

export function AgentAccessForm({
  settings,
  devices,
  saving,
  onSave,
}: {
  settings: AgentSettings
  devices: { id: string; name: string }[]
  saving?: boolean
  onSave: (settings: AgentSettings) => void
}) {
  const [caps, setCaps] = useState<string[]>(settings.capabilities)
  const [allowed, setAllowed] = useState<string[]>(settings.devices)
  const [egress, setEgress] = useState<string[]>(settings.egress)
  const [host, setHost] = useState("")
  const [turns, setTurns] = useState(String(settings.maxTurns))
  const [timeout, setTimeoutSec] = useState(String(settings.timeoutSec))
  const [b, setB] = useState({
    serverTasks: str(settings.budget.server.tasks),
    serverMinutes: str(settings.budget.server.minutes),
    serverUsd: str(settings.budget.server.usd),
    scriptTasks: str(settings.budget.script.tasks),
    scriptMinutes: str(settings.budget.script.minutes),
    scriptUsd: str(settings.budget.script.usd),
  })
  const [secret, setSecret] = useState(settings.apiKeySecret ?? "")
  const maxTurns = parseCount(turns, 1, 200)
  const timeoutSec = parseCount(timeout, 10, 1800)
  const server = {
    tasks: parseCount(b.serverTasks),
    minutes: parseCount(b.serverMinutes),
    usd: parseUsd(b.serverUsd),
  }
  const script = {
    tasks: parseCount(b.scriptTasks),
    minutes: parseCount(b.scriptMinutes),
    usd: parseUsd(b.scriptUsd),
  }
  const hostError = hostProblem(host, egress)
  const secretOk = secret === "" || /^[A-Z][A-Z0-9_]{0,63}$/.test(secret)
  const problem =
    caps.length === 0
      ? "Pick at least one capability."
      : maxTurns === null
        ? "Turns are a whole number from 1 to 200."
        : timeoutSec === null
          ? "The timeout is 10 to 1800 seconds."
          : Object.values(server).includes(null) || Object.values(script).includes(null)
            ? "Budgets are whole numbers of tasks and minutes and a dollar amount."
            : !secretOk
              ? "A secret name is upper case letters, digits and _."
              : null
  const risky = caps.filter((c) => riskyCapabilities.includes(c))
  const addHost = () => {
    const h = normalizeHost(host)
    if (h && !hostError) {
      setEgress([...egress, h])
      setHost("")
    }
  }
  const submit = () => {
    if (problem) return
    onSave({
      ...settings,
      capabilities: caps,
      devices: allowed,
      egress,
      maxTurns: maxTurns ?? settings.maxTurns,
      timeoutSec: timeoutSec ?? settings.timeoutSec,
      budget: {
        server: { tasks: server.tasks ?? 0, minutes: server.minutes ?? 0, usd: server.usd ?? 0 },
        script: { tasks: script.tasks ?? 0, minutes: script.minutes ?? 0, usd: script.usd ?? 0 },
      },
      apiKeySecret: secret || undefined,
    })
  }
  const budgetField = (key: keyof typeof b, label: string, placeholder = "No limit") => (
    <Field id={`agent-${key}`} label={label}>
      <Input
        id={`agent-${key}`}
        inputMode={key.endsWith("Usd") ? "decimal" : "numeric"}
        value={b[key]}
        placeholder={placeholder}
        onChange={(e) => setB({ ...b, [key]: e.target.value })}
        className={field}
      />
    </Field>
  )
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <fieldset className="m-0 flex flex-col gap-1 border-0 p-0">
        <legend className="mb-1 p-0 font-semibold">What a task may do</legend>
        <Muted>A script's task gets at most these, and never more than the script's own needs.</Muted>
        {agentCapabilities.map((c) => (
          <Label key={c} className="flex min-h-11 items-start gap-2.5 py-1 font-normal">
            <Checkbox
              className="mt-1"
              checked={caps.includes(c)}
              onCheckedChange={(v) => setCaps(agentCapabilities.filter((x) => toggle(caps, c, v === true).includes(x)))}
            />
            <span className="flex min-w-0 flex-col">
              <span className="flex flex-wrap items-center gap-1.5 text-[15px] font-semibold">
                {capabilityInfo[c].label} <span className="font-mono text-[13px] text-muted-foreground">{c}</span>
                {riskyCapabilities.includes(c) && <Pill tone="warn">risky</Pill>}
              </span>
              <span className="text-[13px] text-muted-foreground">{capabilityInfo[c].hint}</span>
            </span>
          </Label>
        ))}
        <Collapse open={risky.length > 0}>
          <p className="m-0 flex items-start gap-2 rounded-xl bg-warn-soft p-3 text-[13px] text-warn">
            <TriangleAlertIcon className="mt-0.5 size-4 flex-none" {...icon} />
            <span>
              {risky.join(", ")}: the agent can change saved scripts, start them or run JavaScript in pages. Text it
              reads on screens can steer it, so give these only when you watch what it does.
            </span>
          </p>
        </Collapse>
      </fieldset>

      <fieldset className="m-0 flex flex-col gap-1 border-0 p-0">
        <legend className="mb-1 p-0 font-semibold">Devices</legend>
        <Label className="flex min-h-11 items-center gap-2.5 font-normal">
          <Checkbox checked={allowed.length === 0} onCheckedChange={(v) => v === true && setAllowed([])} />
          Every device, including new ones
        </Label>
        {devices.map((d) => (
          <Label key={d.id} className="flex min-h-11 items-center gap-2.5 font-normal">
            <Checkbox
              checked={allowed.includes(d.id)}
              onCheckedChange={(v) => setAllowed(toggle(allowed, d.id, v === true))}
            />
            <span className="min-w-0 truncate" title={d.name}>
              {d.name}
            </span>
          </Label>
        ))}
      </fieldset>

      <div className="flex flex-col gap-2">
        <span className="font-semibold">Extra hosts it may reach</span>
        <Muted>Besides its backend's own. example.dev covers its subdomains; *.example.dev only the subdomains.</Muted>
        <Chips items={egress} onRemove={(h) => setEgress(egress.filter((x) => x !== h))} empty="No extra hosts." />
        <div className="flex flex-wrap gap-2">
          <Input
            aria-label="Host"
            value={host}
            placeholder="api.example.dev"
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setHost(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault()
                addHost()
              }
            }}
            className={`${field} min-w-0 flex-[1_1_220px] font-mono`}
          />
          <Button
            type="button"
            variant="outline"
            className={tap}
            disabled={!host.trim() || hostError !== null}
            onClick={addHost}
          >
            <PlusIcon {...icon} />
            Add host
          </Button>
        </div>
        {hostError && <Muted className="text-danger">{hostError}</Muted>}
      </div>

      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(180px,100%),1fr))] gap-3">
        <Field id="agent-turns" label="Turns a task">
          <Input
            id="agent-turns"
            inputMode="numeric"
            value={turns}
            onChange={(e) => setTurns(e.target.value)}
            className={field}
          />
        </Field>
        <Field id="agent-timeout" label="Timeout, seconds">
          <Input
            id="agent-timeout"
            inputMode="numeric"
            value={timeout}
            onChange={(e) => setTimeoutSec(e.target.value)}
            className={field}
          />
        </Field>
      </div>

      <div className="flex flex-col gap-3">
        <span className="font-semibold">Monthly budgets</span>
        <Muted>
          A task that would go over is refused before it starts. Empty or 0 is no limit. Dollars count what the CLI
          reports.
        </Muted>
        <span className="font-medium">Whole server, your own questions included</span>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(150px,100%),1fr))] gap-3">
          {budgetField("serverTasks", "Tasks")}
          {budgetField("serverMinutes", "Minutes")}
          {budgetField("serverUsd", "Dollars")}
        </div>
        <span className="font-medium">Each script</span>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(150px,100%),1fr))] gap-3">
          {budgetField("scriptTasks", "Tasks")}
          {budgetField("scriptMinutes", "Minutes")}
          {budgetField("scriptUsd", "Dollars")}
        </div>
      </div>

      <Field id="agent-secret" label="API key secret (optional)">
        <Input
          id="agent-secret"
          value={secret}
          maxLength={64}
          placeholder="AGENT_API_KEY"
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setSecret(e.target.value.toUpperCase())}
          className={`${field} font-mono`}
        />
      </Field>
      <Muted className="-mt-3">
        The name of a secret in Variables holding the vendor's API key. With it, tasks use API billing instead of the
        CLI's sign-in: the documented path for automation.
      </Muted>

      {problem && <Muted className="text-danger">{problem}</Muted>}
      <div>
        <Button type="submit" className={tap} disabled={problem !== null || saving}>
          Save access and limits
        </Button>
      </div>
    </form>
  )
}

export function BuiltinAgentSettings({
  status,
  devices,
  now,
  saving = false,
  error,
  reauth,
  backendBusy,
  backendError,
  onToggle,
  onSave,
  onBackend,
}: {
  status: AgentStatus
  devices: { id: string; name: string }[]
  now: number
  saving?: boolean
  error?: string
  reauth?: ReactNode
  backendBusy?: string
  backendError?: { backend: string; message: string }
  onToggle: (enabled: boolean) => void
  onSave: (settings: AgentSettings) => void
  onBackend: (backend: AgentBackendName, action: BackendAction, code?: string) => void
}) {
  const s = status.settings
  const c = containerView(status)
  const daemon = Boolean(status.daemon)
  const names = status.backends.filter((b): b is AgentBackendName => b in backendInfo)
  return (
    <div className="flex flex-col gap-4">
      <Panel className="flex flex-col gap-3">
        <Toggle
          title="Built-in agent"
          hint={
            status.mode === "none"
              ? "This server can't run the agent container. Run Molo with molo provider, or start the compose profile agent."
              : status.mode === "manual"
                ? "The compose profile agent runs the container (docker compose --profile agent up -d). The switch lets tasks run; it doesn't start or stop the container."
                : "Starts a separate container that runs the vendor's CLI. Off stops it and every task."
          }
          checked={s.enabled}
          disabled={status.mode === "none" || saving}
          onChange={onToggle}
        />
        <div className="flex flex-wrap items-center gap-2">
          <Pill tone={c.tone}>{c.label}</Pill>
          {status.daemon && <Muted>agent {status.daemon.version}</Muted>}
          {status.container?.memoryMb ? <Muted>{status.container.memoryMb} MB</Muted> : null}
          <Pill tone={status.proxy ? "ok" : "neutral"}>{status.proxy ? "egress proxy on" : "egress proxy off"}</Pill>
        </div>
        {c.detail && c.tone !== "ok" && (
          <Muted role="alert" className="[overflow-wrap:anywhere] text-danger">
            {c.detail}
          </Muted>
        )}
        {reauth}
        {error && (
          <Muted role="alert" className="[overflow-wrap:anywhere] text-danger">
            {error}
          </Muted>
        )}
        <Muted>
          Sign in with your own subscription or give it an API key. A subscription is for your personal use: heavy
          automation may hit its limits or the vendor's terms, and you're responsible for staying within your plan. An
          API key secret is the documented path for automation.
        </Muted>
      </Panel>

      <Panel className="flex flex-col gap-3">
        <span className="font-semibold">Backend</span>
        {!daemon && <Muted>Switch the agent on to install backends and sign in.</Muted>}
        {names.map((name) => (
          <BackendRow
            key={name}
            name={name}
            backend={backendOf(status, name)}
            selected={s.backend === name}
            daemon={daemon}
            now={now}
            busy={backendBusy === name || saving}
            error={backendError?.backend === name ? backendError.message : undefined}
            onSelect={() => onSave({ ...s, backend: name })}
            onAction={(action, code) => onBackend(name, action, code)}
          />
        ))}
      </Panel>

      <Panel className="flex flex-col gap-2">
        <Toggle
          title="Scripts' ai.* on the built-in agent"
          hint={
            s.scriptsAi === "agent"
              ? "ai.summarize, ai.translate, ai.classify and ai.extract run as agent tasks, within the agent's budgets."
              : "ai.* calls go to the API providers below, within their budgets."
          }
          checked={s.scriptsAi === "agent"}
          disabled={saving}
          onChange={(v) => onSave({ ...s, scriptsAi: v ? "agent" : "provider" })}
        />
        <Muted>
          Server: {limitsText(s.budget.server)}. Each script: {limitsText(s.budget.script)}.
        </Muted>
      </Panel>

      <Panel>
        <AgentAccessForm key={JSON.stringify(s)} settings={s} devices={devices} saving={saving} onSave={onSave} />
      </Panel>

      <Panel className="flex flex-col gap-3">
        <span className="font-semibold">Where it may connect</span>
        <Muted>Every connection goes through Molo's egress proxy; anything not on this list is refused.</Muted>
        <Chips items={status.allowlist} empty="Nothing: the agent can't reach the network." />
        <span className="pt-2 font-medium">Recently asked for</span>
        <HostList
          hosts={status.hosts}
          allowing={saving}
          onAllow={(h) => onSave(withHost(s, h))}
          empty="No connections yet."
        />
      </Panel>
    </div>
  )
}
