import { Link } from "@tanstack/react-router"
import {
  BookOpenIcon,
  ChevronRightIcon,
  CopyIcon,
  FileJsonIcon,
  FingerprintIcon,
  KeyRoundIcon,
  PlusIcon,
} from "lucide-react"
import { toast } from "sonner"
import { useId, useState, type ReactNode } from "react"
import type {
  McpCapability,
  McpPreset,
  McpTokenOptions,
  Settings,
  Variable,
  VariableKind,
  VariableRequest,
} from "@/api/types"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { api } from "@/api"
import { addPasskey, passkeysSupported } from "@/api/passkeys"
import {
  keys,
  useCreateMcpToken,
  useDeleteVariable,
  useDevices,
  useDismissMcpTokensReview,
  useMcpTokenOptions,
  useMcpTokens,
  useMe,
  usePutVariable,
  useRevokeAllMcpTokens,
  useRevokeMcpToken,
  useSettings,
  useVariables,
} from "@/api/queries"
import { AIPanels } from "@/components/ai-settings"
import { BuiltinAgentPanel } from "@/components/builtin-agent-panel"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import {
  ImportLogins,
  LoginDetails,
  LoginForm,
  loginMeta,
  type LoginPreset,
  VariableRequests,
} from "@/components/logins"
import { icon, Muted, PageHeader, Panel, Pill, QueryView, tap } from "@/components/kit"
import { PushSettings } from "@/components/push-settings"
import { CapabilityPicker, DeviceScopePicker, TokenAccessForm } from "@/components/token-access"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { ThemeSwitch, useThemeChoice } from "@/components/theme-switch"
import { slotsLine } from "@/lib/device"
import { errorMessage } from "@/lib/errors"
import { formatDate } from "@/lib/format"
import { mcpClientConfigs, tokenPlaceholder } from "@/lib/mcp"
import { defaultPasskeyName } from "@/lib/passkey-name"
import { passwordProblem } from "@/lib/password"
import { builtinToken, deviceScope, expiryChoices, expiryNote, presetFor, presetInfo } from "@/lib/tokens"
import { sortVariables, variableKey, variableProblem } from "@/lib/variables"

const sections = [
  { id: "server", label: "Server" },
  { id: "mcp", label: "Your agents (MCP)" },
  { id: "agent", label: "Built-in agent" },
  { id: "ai", label: "AI providers" },
  { id: "variables", label: "Variables" },
  { id: "notifications", label: "Notifications" },
  { id: "signin", label: "Sign-in" },
  { id: "appearance", label: "Appearance" },
]

function Section({ id, title, intro, children }: { id: string; title: string; intro: string; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-h`} className="flex scroll-mt-8 flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h2 id={`${id}-h`} className="m-0 text-lg font-semibold">
          {title}
        </h2>
        <Muted className="max-w-[64ch] text-[15px]">{intro}</Muted>
      </div>
      {children}
    </section>
  )
}

export function SwitchRow({
  title,
  hint,
  checked,
  disabled,
  onChange,
}: {
  title: string
  hint: string
  checked: boolean
  disabled?: boolean
  onChange?: (value: boolean) => void
}) {
  const id = useId()
  return (
    <div className="flex items-center justify-between gap-4 py-3">
      <div className="flex flex-col gap-0.5">
        <span id={id} className="font-medium">
          {title}
        </span>
        <span className="text-[13px] text-muted-foreground">{hint}</span>
      </div>
      <Switch aria-labelledby={id} checked={checked} disabled={disabled} onCheckedChange={onChange} />
    </div>
  )
}

function Row({ title, meta, actions }: { title: ReactNode; meta: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border py-3 last:border-0">
      <div className="flex min-w-0 flex-col gap-0.5">
        <span className="font-medium">{title}</span>
        <span className="text-[13px] text-muted-foreground">{meta}</span>
      </div>
      {actions && <div className="flex gap-2">{actions}</div>}
    </div>
  )
}

function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <Button
      type="button"
      variant="outline"
      className={tap}
      onClick={() => {
        navigator.clipboard.writeText(text).then(
          () => setCopied(true),
          () => toast.error("The browser blocked the clipboard. Select the text and copy it."),
        )
      }}
    >
      <CopyIcon {...icon} />
      {copied ? "Copied" : label}
    </Button>
  )
}

function ClientSetup({ url }: { url: string }) {
  const configs = mcpClientConfigs(url)
  return (
    <Tabs defaultValue={configs[0]?.id}>
      <TabsList aria-label="Client" className="flex h-auto w-full flex-wrap justify-start">
        {configs.map((c) => (
          <TabsTrigger key={c.id} value={c.id} className="min-h-9 flex-none px-3">
            {c.label}
          </TabsTrigger>
        ))}
      </TabsList>
      {configs.map((c) => (
        <TabsContent key={c.id} value={c.id} className="flex flex-col gap-2">
          {c.file && (
            <Muted>
              In <span className="font-mono [overflow-wrap:anywhere]">{c.file}</span>
            </Muted>
          )}
          <pre className="m-0 overflow-x-auto rounded-xl bg-stage p-4 font-mono text-[13px] text-stage-foreground">
            {c.text}
          </pre>
          <div className="flex flex-wrap items-center gap-2">
            <CopyButton text={c.text} />
            <Muted>
              Replace <span className="font-mono">{tokenPlaceholder}</span> with your token.
            </Muted>
          </div>
          {c.note && <Muted className="[overflow-wrap:anywhere]">{c.note}</Muted>}
        </TabsContent>
      ))}
    </Tabs>
  )
}

function NewToken({ url, options, onDone }: { url: string; options: McpTokenOptions; onDone: () => void }) {
  const create = useCreateMcpToken()
  const [name, setName] = useState("")
  const [caps, setCaps] = useState<McpCapability[]>(options.presets[0]?.capabilities ?? [])
  const [devices, setDevices] = useState<string[]>([])
  const [expires, setExpires] = useState(0)
  const pick = (p: McpPreset) => {
    const info = options.presets.find((x) => x.name === p)
    if (info) {
      setCaps(info.capabilities)
      setExpires(info.expiresInDays)
    }
  }
  const submit = () =>
    create.mutate({
      name,
      preset: presetFor(caps, options),
      capabilities: caps,
      devices,
      expiresInDays: expires,
    })
  const secret = create.data?.secret
  if (secret) {
    return (
      <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
        <span className="font-semibold">Copy the token now: it is shown only once.</span>
        <div className="flex flex-wrap gap-2">
          <Input readOnly value={secret} aria-label="New token" className="h-11 min-w-0 flex-1 rounded-xl font-mono" />
          <CopyButton text={secret} label="Copy token" />
        </div>
        <span className="font-semibold">Add it to your client</span>
        <ClientSetup url={url} />
        <Button className={`${tap} self-start`} onClick={onDone}>
          Done
        </Button>
      </div>
    )
  }
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="token-name">Name</Label>
        <Input
          id="token-name"
          required
          maxLength={64}
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Claude Code · laptop"
          className="h-11 rounded-xl"
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="token-preset">Access</Label>
        <Select value={presetFor(caps, options)} onValueChange={(v) => pick(v as McpPreset)}>
          <SelectTrigger id="token-preset" className="h-11 w-full rounded-xl">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {[...options.presets.map((p) => p.name), "custom" as const].map((p) => (
              <SelectItem key={p} value={p} disabled={p === "custom"}>
                {presetInfo[p].label} · {presetInfo[p].hint}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <CapabilityPicker options={options} value={caps} onChange={setCaps} />
      <DeviceScopePicker value={devices} onChange={setDevices} />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="token-expiry">Expires</Label>
        <Select value={String(expires)} onValueChange={(v) => setExpires(Number(v))}>
          <SelectTrigger id="token-expiry" className="h-11 w-full rounded-xl">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {expiryChoices.map((c) => (
              <SelectItem key={c.days} value={String(c.days)}>
                {c.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {create.error &&
        (needsRecentSignIn(create.error) ? (
          <ConfirmItsYou purpose="create a token" onConfirmed={submit} />
        ) : (
          <Muted className="text-destructive">{errorMessage(create.error)}</Muted>
        ))}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={create.isPending || caps.length === 0}>
          Create token
        </Button>
        <Button type="button" variant="outline" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function TokensReview({ since }: { since: string }) {
  const revokeAll = useRevokeAllMcpTokens()
  const dismiss = useDismissMcpTokensReview()
  return (
    <div role="alert" className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-semibold">Review your MCP tokens</span>
      <Muted>
        Your sign-in was replaced on {formatDate(since)}. Tokens made before that keep working: revoke any you don't
        recognise, or all of them.
      </Muted>
      {revokeAll.error &&
        (needsRecentSignIn(revokeAll.error) ? (
          <ConfirmItsYou purpose="revoke every token" onConfirmed={() => revokeAll.mutate()} />
        ) : (
          <Muted className="text-danger">{errorMessage(revokeAll.error)}</Muted>
        ))}
      <div className="flex flex-wrap gap-2">
        <Button variant="destructive" className={tap} disabled={revokeAll.isPending} onClick={() => revokeAll.mutate()}>
          Revoke all
        </Button>
        <Button variant="outline" className={tap} disabled={dismiss.isPending} onClick={() => dismiss.mutate()}>
          Keep them
        </Button>
      </div>
    </div>
  )
}

function TokensPanel({ url }: { url: string }) {
  const review = useMe().data?.tokensReview
  const tokens = useMcpTokens()
  const options = useMcpTokenOptions().data
  const names = Object.fromEntries((useDevices().data ?? []).map((d) => [d.id, d.name]))
  const revoke = useRevokeMcpToken()
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  return (
    <Panel className="flex flex-col gap-1 p-4">
      <div className="flex items-center justify-between">
        <span className="font-semibold">Tokens</span>
        {!creating && options && (
          <Button variant="outline" className={tap} onClick={() => setCreating(true)}>
            <PlusIcon {...icon} />
            New token
          </Button>
        )}
      </div>
      {review && <TokensReview since={review} />}
      {creating && options && <NewToken url={url} options={options} onDone={() => setCreating(false)} />}
      <QueryView query={tokens}>
        {(list) =>
          list.length === 0 ? (
            <Muted className="py-3">No tokens yet. Agents need one to connect.</Muted>
          ) : (
            <>
              {list.map((t) => (
                <div key={t.id} className="flex flex-col gap-2 border-b border-border py-3 last:border-0">
                  <Row
                    title={
                      builtinToken(t) ? (
                        <span className="flex min-w-0 flex-wrap items-center gap-2">
                          <span className="min-w-0 truncate" title={t.name}>
                            {t.name}
                          </span>
                          <Pill tone="agent">read-only</Pill>
                        </span>
                      ) : (
                        t.name
                      )
                    }
                    meta={
                      <>
                        {t.kind === "oauth" ? (
                          "Connector (OAuth)"
                        ) : builtinToken(t) ? (
                          <>
                            Built-in agent task{" "}
                            {t.task && (
                              <Link to="/agent/tasks/$taskId" params={{ taskId: t.task }} className="font-mono">
                                {t.task}
                              </Link>
                            )}
                          </>
                        ) : (
                          <span className="font-mono">{t.hint}</span>
                        )}{" "}
                        · {presetInfo[t.preset].label} · Last used {t.lastUsedAt ? formatDate(t.lastUsedAt) : "never"}
                        {expiryNote(t) ? ` · ${expiryNote(t)}` : ""}
                        <br />
                        {deviceScope(t, names)}
                      </>
                    }
                    actions={
                      <div className="flex gap-2">
                        {options && editing !== t.id && !builtinToken(t) && (
                          <Button variant="outline" className="h-11 rounded-xl" onClick={() => setEditing(t.id)}>
                            Edit access
                          </Button>
                        )}
                        <Button
                          variant="destructive"
                          className="h-11 rounded-xl"
                          disabled={revoke.isPending}
                          onClick={() => revoke.mutate(t.id)}
                        >
                          Revoke
                        </Button>
                      </div>
                    }
                  />
                  {options && editing === t.id && (
                    <TokenAccessForm token={t} options={options} onDone={() => setEditing(null)} />
                  )}
                  <div className="flex flex-wrap gap-1.5">
                    {t.capabilities.map((c) => (
                      <Pill key={c} tone="accent" className="font-mono">
                        {c}
                      </Pill>
                    ))}
                  </div>
                </div>
              ))}
            </>
          )
        }
      </QueryView>
      <Muted>
        Tokens are stored hashed. Connectors added by URL in claude.ai or ChatGPT sign in through OAuth and show up here
        too; their access stays within the preset you approved. A token works on every device unless you pick some.
        Revoking one cuts its agent off at the next call.
      </Muted>
    </Panel>
  )
}

function McpSection({ s }: { s: Settings }) {
  return (
    <Section
      id="mcp"
      title="Your agents (MCP)"
      intro="Let AI agents see the screen of a device and tap, type and open apps on it. Every action an agent takes shows up live on the device's Agent tab."
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="mcp-url">Endpoint</Label>
        <div className="flex flex-wrap gap-2">
          <Input id="mcp-url" readOnly value={s.mcpUrl} className="h-11 min-w-0 flex-1 rounded-xl font-mono" />
          <CopyButton text={s.mcpUrl} />
        </div>
      </div>
      <TokensPanel url={s.mcpUrl} />
      <div className="flex flex-col gap-2">
        <span className="font-semibold">Client setup</span>
        <ClientSetup url={s.mcpUrl} />
        <Muted>
          claude.ai, Claude Desktop and ChatGPT: add a custom connector with the endpoint above and leave authentication
          on OAuth; Molo asks you to sign in and choose what it may do. Tools: molo_look, molo_do, molo_help. Each call
          takes an optional note shown to you while the agent works; pause or stop it from the device&apos;s Agent tab.
        </Muted>
      </div>
    </Section>
  )
}

type PlainKind = Exclude<VariableKind, "login">

const kinds: { value: PlainKind; label: string }[] = [
  { value: "var", label: "Variable · readable by agents and scripts" },
  { value: "secret", label: "Secret · write-only, masked as *** in every output" },
]

function VariableForm({
  editing,
  preset,
  onDone,
}: {
  editing?: Variable
  preset?: { name: string; kind: PlainKind; script?: string }
  onDone: () => void
}) {
  const save = usePutVariable()
  const [name, setName] = useState(editing?.name ?? preset?.name ?? "")
  const [kind, setKind] = useState<PlainKind>(editing?.kind === "secret" ? "secret" : (preset?.kind ?? "var"))
  const [value, setValue] = useState(editing?.kind === "var" ? (editing.value ?? "") : "")
  const [script, setScript] = useState(editing?.script ?? preset?.script ?? "")
  const input = { name, kind, value, ...(script ? { script } : {}) }
  const problem = variableProblem(input)
  const submit = () => save.mutate(input, { onSuccess: onDone })
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!problem) submit()
      }}
    >
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="var-name">Name</Label>
          <Input
            id="var-name"
            required
            readOnly={editing !== undefined}
            maxLength={64}
            value={name}
            onChange={(e) => setName(e.target.value.toUpperCase())}
            placeholder="STORE_ID"
            autoComplete="off"
            spellCheck={false}
            className="h-11 rounded-xl bg-card font-mono"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="var-script">Script</Label>
          <Input
            id="var-script"
            readOnly={editing !== undefined}
            maxLength={64}
            value={script}
            onChange={(e) => setScript(e.target.value)}
            placeholder="Every script"
            autoComplete="off"
            spellCheck={false}
            className="h-11 rounded-xl bg-card font-mono"
          />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="var-kind">Kind</Label>
        <Select value={kind} onValueChange={(v) => setKind(v as PlainKind)}>
          <SelectTrigger id="var-kind" className="h-11 w-full rounded-xl bg-card">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {kinds.map((k) => (
              <SelectItem key={k.value} value={k.value}>
                {k.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="var-value">{editing?.kind === "secret" ? "New value" : "Value"}</Label>
        <Input
          id="var-value"
          type={kind === "secret" ? "password" : "text"}
          autoComplete={kind === "secret" ? "new-password" : "off"}
          spellCheck={false}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          className="h-11 rounded-xl bg-card font-mono"
        />
      </div>
      {name !== "" && problem && !(kind === "secret" && value === "") && <Muted>{problem}</Muted>}
      {save.error &&
        (needsRecentSignIn(save.error) ? (
          <ConfirmItsYou purpose="change a secret" onConfirmed={submit} />
        ) : (
          <Muted role="alert" className="text-danger">
            {errorMessage(save.error)}
          </Muted>
        ))}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={problem !== null || save.isPending}>
          Save
        </Button>
        <Button type="button" variant="outline" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function variableMeta(v: Variable) {
  const updated = `updated ${formatDate(v.updatedAt)}`
  if (v.unreadable) return `Sealed with another session key: set it again · ${updated}`
  if (v.kind === "login") return loginMeta(v)
  if (v.kind === "secret")
    return (
      <>
        <span className="font-mono">••••••••</span> · {updated}
      </>
    )
  return (
    <>
      <span className="font-mono break-all">{v.value || "(empty)"}</span> · {updated}
    </>
  )
}

type Editing =
  | { kind: "new-var"; preset?: { name: string; kind: PlainKind; script?: string } }
  | { kind: "new-login"; preset?: LoginPreset }
  | { kind: "import" }
  | { kind: "var"; v: Variable }
  | { kind: "login"; v: Variable }

function VariablesSection({ s }: { s: Settings }) {
  const variables = useVariables()
  const remove = useDeleteVariable()
  const [editing, setEditing] = useState<Editing | null>(null)
  const [removing, setRemoving] = useState<Variable | null>(null)
  const done = () => setEditing(null)
  const removeIt = (v: Variable) => {
    setRemoving(v)
    remove.mutate({ name: v.name, script: v.script })
  }
  const fill = (r: VariableRequest) =>
    setEditing(
      r.kind === "login"
        ? { kind: "new-login", preset: { name: r.name, script: r.script, apps: r.apps, sites: r.sites } }
        : { kind: "new-var", preset: { name: r.name, kind: r.kind, script: r.script } },
    )
  const open = (v: Variable) =>
    editing !== null &&
    (editing.kind === "var" || editing.kind === "login") &&
    variableKey(editing.v) === variableKey(v)
  return (
    <Section
      id="variables"
      title="Variables"
      intro="Values your scripts read. Variables are visible to agents. Secrets and logins are write-only for agents: they see names, titles and usernames, scripts type the values on the device, and the values are replaced with *** in agent output and the activity feed (not in screenshots)."
    >
      <Panel className="flex flex-col gap-1 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="font-semibold">Variables, secrets and logins</span>
          {editing === null && (
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" className={tap} onClick={() => setEditing({ kind: "new-var" })}>
                <PlusIcon {...icon} />
                New variable
              </Button>
              <Button variant="outline" className={tap} onClick={() => setEditing({ kind: "new-login" })}>
                <KeyRoundIcon {...icon} />
                New login
              </Button>
              <Button variant="outline" className={tap} onClick={() => setEditing({ kind: "import" })}>
                Import CSV
              </Button>
            </div>
          )}
        </div>
        {editing === null && <VariableRequests onFill={fill} />}
        {editing?.kind === "new-var" && <VariableForm preset={editing.preset} onDone={done} />}
        {editing?.kind === "new-login" && <LoginForm preset={editing.preset} onDone={done} />}
        {editing?.kind === "import" && <ImportLogins onDone={done} />}
        <QueryView query={variables}>
          {(list) =>
            list.length === 0 ? (
              <Muted className="py-3">No variables yet.</Muted>
            ) : (
              <>
                {sortVariables(list).map((v) =>
                  open(v) ? (
                    v.kind === "login" ? (
                      <LoginDetails key={variableKey(v)} v={v} onClose={done} />
                    ) : (
                      <VariableForm key={variableKey(v)} editing={v} onDone={done} />
                    )
                  ) : (
                    <Row
                      key={variableKey(v)}
                      title={
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="font-mono">{v.name}</span>
                          {v.kind !== "var" && <Pill tone="ink">{v.kind}</Pill>}
                          {v.script && (
                            <Pill tone="accent" className="font-mono">
                              {v.script}
                            </Pill>
                          )}
                        </span>
                      }
                      meta={variableMeta(v)}
                      actions={
                        <>
                          <Button
                            variant="ghost"
                            className="h-11 rounded-xl"
                            onClick={() => setEditing(v.kind === "login" ? { kind: "login", v } : { kind: "var", v })}
                          >
                            {v.kind === "login" ? "Open" : "Edit"}
                          </Button>
                          <Button
                            variant="ghost"
                            className="h-11 rounded-xl text-danger"
                            disabled={remove.isPending}
                            onClick={() => removeIt(v)}
                          >
                            Delete
                          </Button>
                        </>
                      }
                    />
                  ),
                )}
              </>
            )
          }
        </QueryView>
        {remove.error &&
          removing &&
          (needsRecentSignIn(remove.error) ? (
            <ConfirmItsYou purpose={`delete ${removing.name}`} onConfirmed={() => removeIt(removing)} />
          ) : (
            <Muted role="alert" className="text-danger">
              {errorMessage(remove.error)}
            </Muted>
          ))}
        <Muted>
          {s.database === "memory"
            ? "In memory: variables, secrets and logins are gone after a restart. Set MOLO_DATABASE__TYPE=sqlite to keep them."
            : "Stored encrypted with a key derived from the server's session key."}{" "}
          A value set for a script overrides the server-wide one. Changing a secret or a login, showing a password and
          importing need a recent sign-in.
        </Muted>
      </Panel>
    </Section>
  )
}

function ServerSection({ s }: { s: Settings }) {
  const info = s.devices
  return (
    <Section id="server" title="Server" intro="What this server runs and how much room it has for devices.">
      <Panel className="flex flex-col gap-1 p-4">
        <Row title="Version" meta={s.version} />
        <Row title="Address" meta={s.publicUrl} />
        <Row
          title="Device slots"
          meta={
            info
              ? `${slotsLine(info)} · raise MOLO_SLOTS to run more devices at once`
              : s.devicesError === "unsupported"
                ? "The device provider can't keep devices"
                : "The device provider doesn't answer right now"
          }
        />
        {info && info.versions.length > 0 && <Row title="System versions" meta={info.versions.join(", ")} />}
        <Row
          title="Database"
          meta={
            s.database === "memory"
              ? "In memory: sign-in, tokens and settings are gone after a restart. Set MOLO_DATABASE__TYPE=sqlite to keep them."
              : "SQLite on disk"
          }
        />
        <div className="flex flex-wrap gap-2 pt-3">
          <Button asChild variant="outline" className={tap}>
            <a href="/api/docs" target="_blank" rel="noreferrer">
              <BookOpenIcon {...icon} />
              API reference
            </a>
          </Button>
          <Button asChild variant="outline" className={tap}>
            <a href="/api/openapi.json" target="_blank" rel="noreferrer">
              <FileJsonIcon {...icon} />
              OpenAPI
            </a>
          </Button>
        </div>
      </Panel>
    </Section>
  )
}

export function SettingsPage() {
  const settings = useSettings()
  return (
    <>
      <PageHeader
        title="Settings"
        subtitle={settings.data && `Molo ${settings.data.version} · ${settings.data.publicUrl}`}
      />
      <div className="flex flex-wrap items-start gap-8">
        <nav aria-label="Settings sections" className="flex flex-[1_1_200px] flex-col gap-1 md:sticky md:top-8">
          {sections.map((s) => (
            <a
              key={s.id}
              href={`#${s.id}`}
              className="flex min-h-11 items-center rounded-xl px-3 font-medium text-foreground no-underline hover:bg-surface-2 hover:text-foreground"
            >
              {s.label}
            </a>
          ))}
          <Link
            to="/settings/identity"
            className="flex min-h-11 items-center justify-between rounded-xl px-3 font-medium text-foreground no-underline hover:bg-surface-2 hover:text-foreground"
          >
            Molo ID & integrations
            <ChevronRightIcon className="size-4" {...icon} />
          </Link>
        </nav>
        <div className="min-w-0 flex-[999_1_560px]">
          <div className="flex flex-col gap-10">
            <QueryView query={settings}>
              {(s) => (
                <>
                  <ServerSection s={s} />
                  <McpSection s={s} />
                  <Section
                    id="agent"
                    title="Built-in agent"
                    intro="An agent that lives on this server for your questions, scripts and schedules. It runs Claude Code, Codex CLI or the Antigravity CLI in a container of its own and reaches devices through MCP like any other agent."
                  >
                    <BuiltinAgentPanel />
                    <Muted>
                      Watch what it does, ask it something or stop it on the <Link to="/agent">Built-in agent</Link>{" "}
                      page.
                    </Muted>
                  </Section>
                  <Section
                    id="ai"
                    title="AI providers"
                    intro="API providers your scripts call through ai.summarize, ai.translate, ai.classify and ai.extract, with monthly budgets, unless the built-in agent takes those calls. Agents never get a key and never call a model through Molo themselves."
                  >
                    <AIPanels database={s.database} />
                  </Section>
                  <VariablesSection s={s} />
                </>
              )}
            </QueryView>
            <Section
              id="notifications"
              title="Notifications"
              intro="Web Push straight from this server to your browsers: no Molo service in between."
            >
              <PushSettings />
            </Section>
            <SignInSection />
            <AppearanceSection />
          </div>
        </div>
      </div>
    </>
  )
}

function PasswordForm({ onDone }: { onDone: () => void }) {
  const qc = useQueryClient()
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const save = useMutation({
    mutationFn: () => api.setPassword(password),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.me })
      onDone()
    },
  })
  const problem = passwordProblem(password, confirm)
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!problem) save.mutate()
      }}
    >
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="pw-new">New password</Label>
          <Input
            id="pw-new"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className="h-11 rounded-xl bg-card"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="pw-confirm">Repeat it</Label>
          <Input
            id="pw-confirm"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            className="h-11 rounded-xl bg-card"
          />
        </div>
      </div>
      {password !== "" && problem && <Muted>{problem}</Muted>}
      {save.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(save.error)}
        </Muted>
      )}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={problem !== null || save.isPending}>
          Save password
        </Button>
        <Button type="button" variant="ghost" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function AppearanceSection() {
  const [theme, setTheme] = useThemeChoice()
  return (
    <Section
      id="appearance"
      title="Appearance"
      intro="Follows this device's setting unless you pick one. Saved in this browser."
    >
      <ThemeSwitch value={theme} onChange={setTheme} className="w-full max-w-[420px]" />
    </Section>
  )
}

function SignInSection() {
  const me = useMe()
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.me })
    void qc.invalidateQueries({ queryKey: keys.auth })
  }
  const add = useMutation({ mutationFn: () => addPasskey(defaultPasskeyName()), onSuccess: refresh })
  const remove = useMutation({ mutationFn: (id: string) => api.deletePasskey(id), onSuccess: refresh })
  const error = add.error ?? remove.error
  return (
    <Section id="signin" title="Sign-in" intro="Passkeys first. The password stays as a fallback for new browsers.">
      <QueryView query={me}>
        {(m) => {
          const passkeys = m.passkeys ?? []
          return (
            <Panel className="flex flex-col gap-1 p-4">
              {passkeysSupported() && (
                <Button
                  variant="outline"
                  className={`${tap} self-start`}
                  disabled={add.isPending}
                  onClick={() => add.mutate()}
                >
                  <FingerprintIcon {...icon} />
                  Add passkey
                </Button>
              )}
              {passkeys.map((k) => (
                <Row
                  key={k.id}
                  title={k.name}
                  meta={`Added ${formatDate(k.createdAt)}${k.lastUsedAt ? ` · used ${formatDate(k.lastUsedAt)}` : ""}${k.synced ? " · synced" : ""}`}
                  actions={
                    <Button
                      variant="ghost"
                      className="h-11 rounded-xl"
                      disabled={remove.isPending || (passkeys.length === 1 && !m.passwordSet)}
                      onClick={() => remove.mutate(k.id)}
                    >
                      Remove
                    </Button>
                  }
                />
              ))}
              <Row
                title={
                  <span className="flex items-center gap-2">
                    <KeyRoundIcon className="size-4" {...icon} />
                    Password fallback
                  </span>
                }
                meta={m.passwordSet ? "Set" : "Not set"}
                actions={
                  !editing && (
                    <Button variant="ghost" className="h-11 rounded-xl" onClick={() => setEditing(true)}>
                      {m.passwordSet ? "Change" : "Set a password"}
                    </Button>
                  )
                }
              />
              {editing && <PasswordForm onDone={() => setEditing(false)} />}
              {error && (
                <Muted role="alert" className="text-danger">
                  {errorMessage(error)}
                </Muted>
              )}
              <Muted>Changing sign-in needs a sign-in within the last few minutes.</Muted>
            </Panel>
          )
        }}
      </QueryView>
    </Section>
  )
}
