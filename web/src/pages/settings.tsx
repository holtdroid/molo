import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, FingerprintIcon, KeyRoundIcon, PlusIcon } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import type { McpPreset, Settings } from "@/api/types"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { api } from "@/api"
import { addPasskey, passkeysSupported } from "@/api/passkeys"
import {
  keys,
  useCreateMcpToken,
  useIntegrations,
  useDismissMcpTokensReview,
  useMcpTokens,
  useMe,
  useRevokeAllMcpTokens,
  useRevokeMcpToken,
  useSettings,
} from "@/api/queries"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { icon, Muted, PageHeader, Panel, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { formatDate } from "@/lib/format"
import { defaultPasskeyName } from "@/lib/passkey-name"
import { passwordProblem } from "@/lib/password"

const sections = [
  { id: "mcp", label: "MCP access" },
  { id: "approvals", label: "Approvals" },
  { id: "notifications", label: "Notifications" },
  { id: "storage", label: "Storage" },
  { id: "signin", label: "Sign-in" },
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

const clientConfigs = (url: string) => ({
  "claude-desktop": JSON.stringify(
    { mcpServers: { molo: { url, headers: { Authorization: "Bearer ${MOLO_TOKEN}" } } } },
    null,
    2,
  ),
  "claude-code": `claude mcp add --transport http molo ${url} \\\n  --header "Authorization: Bearer $MOLO_TOKEN"`,
  other: `URL:    ${url}\nHeader: Authorization: Bearer <token>\nTransport: streamable HTTP`,
})

const presets: { value: McpPreset; label: string; hint: string }[] = [
  { value: "assistant", label: "Assistant", hint: "sees screens and acts: taps, types, launches apps" },
  { value: "viewer", label: "Viewer", hint: "sees screens only" },
]

function NewToken({ onDone }: { onDone: () => void }) {
  const create = useCreateMcpToken()
  const [name, setName] = useState("")
  const [preset, setPreset] = useState<McpPreset>("assistant")
  const secret = create.data?.secret
  if (secret) {
    return (
      <div className="flex flex-col gap-2 rounded-xl bg-surface-2 p-4">
        <span className="font-semibold">Copy the token now: it is shown only once.</span>
        <Input readOnly value={secret} aria-label="New token" className="h-11 rounded-xl font-mono" />
        <div className="flex gap-2">
          <Button className={tap} onClick={() => void navigator.clipboard.writeText(secret)}>
            Copy
          </Button>
          <Button variant="outline" className={tap} onClick={onDone}>
            Done
          </Button>
        </div>
      </div>
    )
  }
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate({ name, preset })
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
        <Select value={preset} onValueChange={(v) => setPreset(v as McpPreset)}>
          <SelectTrigger id="token-preset" className="h-11 w-full rounded-xl">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {presets.map((p) => (
              <SelectItem key={p.value} value={p.value}>
                {p.label} · {p.hint}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {create.error &&
        (needsRecentSignIn(create.error) ? (
          <ConfirmItsYou purpose="create a token" onConfirmed={() => create.mutate({ name, preset })} />
        ) : (
          <Muted className="text-destructive">{create.error.message}</Muted>
        ))}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={create.isPending}>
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
          <Muted className="text-destructive">{revokeAll.error.message}</Muted>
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

function TokensPanel() {
  const review = useMe().data?.tokensReview
  const tokens = useMcpTokens()
  const revoke = useRevokeMcpToken()
  const [creating, setCreating] = useState(false)
  return (
    <Panel className="flex flex-col gap-1 p-4">
      <div className="flex items-center justify-between">
        <span className="font-semibold">Tokens</span>
        {!creating && (
          <Button variant="outline" className={tap} onClick={() => setCreating(true)}>
            <PlusIcon {...icon} />
            New token
          </Button>
        )}
      </div>
      {review && <TokensReview since={review} />}
      {creating && <NewToken onDone={() => setCreating(false)} />}
      <QueryView query={tokens}>
        {(list) =>
          list.length === 0 ? (
            <Muted className="py-3">No tokens yet. Agents need one to connect.</Muted>
          ) : (
            <>
              {list.map((t) => (
                <div key={t.id} className="flex flex-col gap-2 border-b border-border py-3 last:border-0">
                  <Row
                    title={t.name}
                    meta={
                      <>
                        <span className="font-mono">{t.hint}</span> · Last used{" "}
                        {t.lastUsedAt ? formatDate(t.lastUsedAt) : "never"}
                      </>
                    }
                    actions={
                      <Button
                        variant="destructive"
                        className="h-11 rounded-xl"
                        disabled={revoke.isPending}
                        onClick={() => revoke.mutate(t.id)}
                      >
                        Revoke
                      </Button>
                    }
                  />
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
        Tokens are stored hashed and work on every device. Revoking one cuts its agent off at the next call.
      </Muted>
    </Panel>
  )
}

function McpSection({ s }: { s: Settings }) {
  const [copied, setCopied] = useState(false)
  const configs = clientConfigs(s.mcpUrl)
  return (
    <Section
      id="mcp"
      title="MCP access"
      intro="Let AI agents see screens, tap by selector or gesture, drive in-app browsers and run their own skills. Every action an agent takes shows up live with its note."
    >
      {s.agentActive && (
        <Pill tone="agent" dot className="self-start">
          Agent active now
        </Pill>
      )}
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="mcp-url">Endpoint</Label>
        <div className="flex gap-2">
          <Input id="mcp-url" readOnly value={s.mcpUrl} className="h-11 rounded-xl font-mono" />
          <Button
            variant="outline"
            className={tap}
            onClick={() => {
              void navigator.clipboard.writeText(s.mcpUrl).then(() => setCopied(true))
            }}
          >
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
      </div>
      <TokensPanel />
      <div className="flex flex-col gap-2">
        <span className="font-semibold">Client setup</span>
        <Tabs defaultValue="claude-desktop">
          <TabsList aria-label="Client">
            <TabsTrigger value="claude-desktop">Claude Desktop</TabsTrigger>
            <TabsTrigger value="claude-code">Claude Code</TabsTrigger>
            <TabsTrigger value="other">Other</TabsTrigger>
          </TabsList>
          {Object.entries(configs).map(([key, text]) => (
            <TabsContent key={key} value={key}>
              <pre className="m-0 overflow-x-auto rounded-xl bg-stage p-4 font-mono text-[13px] text-stage-foreground">
                {text}
              </pre>
            </TabsContent>
          ))}
        </Tabs>
        <Muted>
          Tools: molo_look, molo_do, molo_help. Each call takes an optional note shown to you while the agent works;
          pause or stop it from the device&apos;s Agent tab.
        </Muted>
      </div>
    </Section>
  )
}

function SettingsView({ s }: { s: Settings }) {
  const integrations = useIntegrations().data
  const [approvals, setApprovals] = useState(s.approvals)
  const relayOff = integrations !== undefined && (!integrations.enabled || !integrations.relay)
  return (
    <div className="flex flex-col gap-10">
      <McpSection s={s} />
      <Section
        id="approvals"
        title="Approvals"
        intro="The agent pauses and waits for a tap on your phone before these actions. Unanswered requests expire after 5 minutes."
      >
        <Panel className="py-1">
          <SwitchRow
            title="Ask on my phone before payments"
            hint="Checkout buttons, card forms and in-app purchases"
            checked={approvals.payments}
            onChange={(v) => setApprovals({ ...approvals, payments: v })}
          />
          <SwitchRow
            title="Ask before sending messages"
            hint="Chatterly, email and anything with a Send button"
            checked={approvals.messages}
            onChange={(v) => setApprovals({ ...approvals, messages: v })}
          />
          <SwitchRow
            title="Ask before installing apps"
            hint="New builds and updates pushed by an agent or a skill"
            checked={approvals.installs}
            onChange={(v) => setApprovals({ ...approvals, installs: v })}
          />
        </Panel>
      </Section>
      <Section
        id="notifications"
        title="Notifications"
        intro="Device notifications and approval requests go to these paired phones and browsers."
      >
        <Panel className="py-1">
          {s.notifications.map((n) => (
            <Row
              key={n.id}
              title={n.name}
              meta={n.channel}
              actions={
                <Button variant="ghost" className="h-11 rounded-xl">
                  Remove
                </Button>
              }
            />
          ))}
        </Panel>
        {relayOff ? (
          <Muted>Instant push to the Molo apps needs Molo Relay. Web Push and UnifiedPush still work.</Muted>
        ) : (
          s.relay && (
            <Muted>
              Relay: <span className="font-mono">{s.relay}</span> · payloads are end-to-end encrypted
            </Muted>
          )
        )}
      </Section>
      <Section
        id="storage"
        title="Storage"
        intro="Snapshot retention for every device. Pinned snapshots are never removed."
      >
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(180px,100%),1fr))] gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ret-daily">Keep daily</Label>
            <Input id="ret-daily" type="number" defaultValue={s.retention.daily} className="h-11 rounded-xl" />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ret-weekly">Keep weekly</Label>
            <Input id="ret-weekly" type="number" defaultValue={s.retention.weekly} className="h-11 rounded-xl" />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="reserve">Reserve, GB</Label>
            <Input id="reserve" type="number" defaultValue={s.retention.reserveGb} className="h-11 rounded-xl" />
          </div>
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="backup">External backup (S3 bucket)</Label>
          <Input id="backup" defaultValue={s.retention.backup} className="h-11 rounded-xl font-mono" />
          {s.retention.lastUpload && <Muted>Last upload {s.retention.lastUpload}</Muted>}
        </div>
      </Section>
    </div>
  )
}

export function SettingsPage() {
  const settings = useSettings()
  return (
    <>
      <PageHeader
        title="Settings"
        subtitle={
          settings.data &&
          `Server ${settings.data.server} · ${settings.data.devices} devices · Molo ${settings.data.version}`
        }
      />
      <div className="flex flex-wrap items-start gap-8">
        <nav aria-label="Settings sections" className="sticky top-8 flex flex-[1_1_200px] flex-col gap-1">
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
            <QueryView query={settings}>{(s) => <SettingsView s={s} />}</QueryView>
            <SignInSection />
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
          {save.error.message}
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
                  {error.message}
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
