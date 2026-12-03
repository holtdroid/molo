import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { CopyIcon, EyeIcon, EyeOffIcon, FingerprintIcon, TriangleAlertIcon } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { api, ApiError } from "@/api"
import { passkeysSupported, signInWithPasskey } from "@/api/passkeys"
import type { IdentityStatus, Integrations } from "@/api/types"
import { keys, useAuth, useIdentity, useIntegrations, useUpdateIntegrations } from "@/api/queries"
import { EnvLock, icon, Muted, Panel, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Textarea } from "@/components/ui/textarea"
import { SwitchRow } from "@/pages/settings"

function CardSection({
  id,
  title,
  intro,
  children,
}: {
  id: string
  title: string
  intro?: string
  children: ReactNode
}) {
  return (
    <Panel aria-labelledby={id} role="region" className="flex flex-col gap-4 p-6">
      <div className="flex flex-col gap-1">
        <h2 id={id} className="m-0 text-lg font-semibold">
          {title}
        </h2>
        {intro && <Muted className="text-[15px]">{intro}</Muted>}
      </div>
      {children}
    </Panel>
  )
}

const needsRecentSignIn = (error: Error) => error instanceof ApiError && (error.status === 401 || error.status === 403)

function ConfirmItsYou({ onConfirmed }: { onConfirmed: () => void }) {
  const auth = useAuth().data
  const [password, setPassword] = useState("")
  const passkey = useMutation({ mutationFn: signInWithPasskey, onSuccess: onConfirmed })
  const byPassword = useMutation({ mutationFn: () => api.signInPassword(password), onSuccess: onConfirmed })
  const error = passkey.error ?? byPassword.error
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-medium">Confirm it's you to see the phrase</span>
      <div className="flex flex-wrap items-end gap-2">
        {auth?.passkeys && passkeysSupported() && (
          <Button className={tap} disabled={passkey.isPending} onClick={() => passkey.mutate()}>
            <FingerprintIcon {...icon} />
            Use a passkey
          </Button>
        )}
        {auth?.passwordSet && (
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              byPassword.mutate()
            }}
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="confirm-pw">Password</Label>
              <Input
                id="confirm-pw"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="h-11 w-56 rounded-xl bg-card"
              />
            </div>
            <Button type="submit" variant="outline" className={tap} disabled={password === "" || byPassword.isPending}>
              Confirm
            </Button>
          </form>
        )}
      </div>
      {error && (
        <Muted role="alert" className="text-danger">
          {error.message}
        </Muted>
      )}
    </div>
  )
}

function PublicId({ identity }: { identity: IdentityStatus }) {
  const [copied, setCopied] = useState(false)
  const id = identity.id
  if (!id) return null
  return (
    <CardSection id="id-h" title="Your Molo ID" intro="Safe to share. It is all Molo Hub knows about you.">
      <div className="flex flex-wrap items-center gap-3">
        <Pill tone="ok">Active</Pill>
        {identity.locked && <EnvLock />}
      </div>
      <div className="flex flex-col gap-1.5">
        <span className="text-[13px] text-muted-foreground">Public ID</span>
        <div className="flex flex-wrap items-center gap-2">
          <code className="rounded-xl bg-surface-2 px-3 py-2.5 font-mono text-[14px] break-all">{id}</code>
          <Button
            variant="outline"
            className={tap}
            onClick={() => {
              void navigator.clipboard.writeText(id).then(() => setCopied(true))
            }}
          >
            <CopyIcon {...icon} />
            {copied ? "Copied" : "Copy"}
          </Button>
        </div>
      </div>
      <Muted className="text-[15px]">
        Progress lives with this ID: <Link to="/achievements">open achievements</Link>.
      </Muted>
    </CardSection>
  )
}

function Words({ words }: { words: string[] }) {
  return (
    <ol
      aria-label="Recovery phrase words"
      className="m-0 grid grid-cols-[repeat(auto-fill,minmax(140px,1fr))] gap-2 p-0"
    >
      {words.map((w, i) => (
        <li key={`${i + 1}-${w}`} className="flex items-center gap-2 rounded-xl border border-border px-3 py-2">
          <span className="w-5 text-right font-mono text-[12px] text-muted-foreground">{i + 1}</span>
          <span className="font-mono text-[14px] font-medium">{w}</span>
        </li>
      ))}
    </ol>
  )
}

const walletWarning =
  "Anyone with these words can act as your Molo ID. Write them down somewhere offline. Looks like a wallet phrase, isn't one. Don't reuse a real wallet's phrase here."

function RecoveryPhrase() {
  const reveal = useMutation({ mutationFn: () => api.revealPhrase() })
  const words = reveal.data
  return (
    <CardSection id="phrase-h" title="Recovery phrase" intro="12 words. Your Molo ID's key is made from them.">
      <div role="note" className="flex gap-3 rounded-xl bg-warn-soft p-3.5 text-[15px] text-warn">
        <TriangleAlertIcon className="mt-0.5 size-5 flex-none" {...icon} />
        <span>{walletWarning}</span>
      </div>
      {words && <Words words={words} />}
      {reveal.isError &&
        (needsRecentSignIn(reveal.error) ? (
          <ConfirmItsYou onConfirmed={() => reveal.mutate()} />
        ) : (
          <Muted role="alert" className="text-danger">
            {reveal.error.message}
          </Muted>
        ))}
      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="outline"
          className={tap}
          aria-pressed={words !== undefined}
          disabled={reveal.isPending}
          onClick={() => (words ? reveal.reset() : reveal.mutate())}
        >
          {words ? <EyeOffIcon {...icon} /> : <EyeIcon {...icon} />}
          {words ? "Hide" : "Reveal"}
        </Button>
        <Muted>Kept encrypted on this server only. Revealing it needs a recent sign-in.</Muted>
      </div>
    </CardSection>
  )
}

function UseExisting({ locked }: { locked: boolean }) {
  const qc = useQueryClient()
  const [phrase, setPhrase] = useState("")
  const [merge, setMerge] = useState("merge")
  const headingId = useId()
  const use = useMutation({
    mutationFn: () => api.adoptIdentity(phrase, locked || merge === "merge"),
    onSuccess: () => {
      setPhrase("")
      void qc.invalidateQueries({ queryKey: keys.identity })
      void qc.invalidateQueries({ queryKey: keys.achievements })
    },
  })
  return (
    <CardSection
      id="use-h"
      title={locked ? "Merge another ID into this one" : "Use an existing Molo ID"}
      intro="Running Molo on more than one server? Give them the same ID and their achievements count together."
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          use.mutate()
        }}
      >
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="phrase-in">Recovery phrase from another server</Label>
          <Textarea
            id="phrase-in"
            rows={3}
            spellCheck={false}
            autoComplete="off"
            placeholder="twelve words separated by spaces"
            value={phrase}
            onChange={(e) => setPhrase(e.target.value)}
            className="rounded-xl font-mono"
          />
        </div>
        {!locked && phrase.trim() !== "" && (
          <fieldset aria-labelledby={headingId} className="m-0 flex flex-col gap-3 border-0 p-0">
            <legend id={headingId} className="mb-2 font-medium">
              How to switch
            </legend>
            <RadioGroup value={merge} onValueChange={setMerge}>
              <Label className="flex items-start gap-3 font-normal">
                <RadioGroupItem value="merge" className="mt-1" />
                <span className="flex flex-col">
                  <span className="font-medium">Merge progress into the other ID (recommended)</span>
                  <span className="text-[13px] text-muted-foreground">
                    Counters add up and each achievement keeps its earliest date. This ID is retired. Can't be undone.
                  </span>
                </span>
              </Label>
              <Label className="flex items-start gap-3 font-normal">
                <RadioGroupItem value="switch" className="mt-1" />
                <span className="flex flex-col">
                  <span className="font-medium">Switch without merging</span>
                  <span className="text-[13px] text-muted-foreground">This ID's progress stays with this ID.</span>
                </span>
              </Label>
            </RadioGroup>
          </fieldset>
        )}
        {use.isError && (
          <Muted role="alert" className="text-danger">
            {use.error.message}
          </Muted>
        )}
        {use.data?.merged && (
          <Muted role="status" className="text-ok">
            Progress of {use.data.merged} moved to {use.data.short ?? use.data.id}.
          </Muted>
        )}
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" variant="outline" className={tap} disabled={phrase.trim() === "" || use.isPending}>
            {locked ? "Merge into this ID" : merge === "merge" ? "Merge and switch" : "Switch"}
          </Button>
          <Muted>The phrase is checked on this server and never sent anywhere.</Muted>
        </div>
      </form>
    </CardSection>
  )
}

function EnvIdentity({ identity }: { identity: IdentityStatus }) {
  return (
    <CardSection id="env-h" title="Your Molo ID">
      <div className="flex flex-wrap items-center gap-3">
        <EnvLock />
        <code className="rounded-lg bg-surface-2 px-2.5 py-1 font-mono text-[13px]">MOLO_IDENTITY</code>
      </div>
      <Muted className="text-[15px]">Set by the environment. To change it, edit your server's configuration.</Muted>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="env-id">Public ID</Label>
        <Input id="env-id" disabled value={identity.id ?? ""} className="h-11 rounded-xl font-mono" />
      </div>
      <Button variant="outline" className={`${tap} self-start`} disabled>
        Reveal phrase
      </Button>
    </CardSection>
  )
}

function NeedsPersistence() {
  const generate = useMutation({ mutationFn: () => api.generateIdentity() })
  const g = generate.data
  return (
    <CardSection id="np-h" title="Your Molo ID">
      <Muted className="text-[15px]">
        Molo ID needs a persistent database or <span className="font-mono">MOLO_IDENTITY</span>. With an in-memory
        database every restart would make a new ID, so this server doesn't create one.
      </Muted>
      {g ? (
        <div className="flex flex-col gap-3">
          <div role="note" className="flex gap-3 rounded-xl bg-warn-soft p-3.5 text-[15px] text-warn">
            <TriangleAlertIcon className="mt-0.5 size-5 flex-none" {...icon} />
            <span>Shown once, never stored. {walletWarning}</span>
          </div>
          <Words words={g.phrase.split(/\s+/)} />
          <Muted>Put this line into the server's environment and restart:</Muted>
          <code className="rounded-xl bg-stage px-3 py-2.5 font-mono text-[13px] break-all text-stage-foreground">
            {g.env}
          </code>
          <Muted>
            Public ID: <span className="font-mono">{g.id}</span>
          </Muted>
        </div>
      ) : (
        <Button variant="outline" className={`${tap} self-start`} onClick={() => generate.mutate()}>
          Generate a phrase
        </Button>
      )}
      {generate.isError && (
        <Muted role="alert" className="text-danger">
          {generate.error.message}
        </Muted>
      )}
    </CardSection>
  )
}

function IntegrationsSection({ integrations }: { integrations: Integrations }) {
  const update = useUpdateIntegrations()
  const on = integrations.enabled
  return (
    <CardSection id="int-h" title="Integrations">
      {integrations.locked && (
        <div className="flex flex-wrap items-center gap-3">
          <EnvLock />
          <code className="rounded-lg bg-surface-2 px-2.5 py-1 font-mono text-[13px]">
            MOLO_INTEGRATIONS={on ? "on" : "off"}
          </code>
        </div>
      )}
      <div className="divide-y divide-border">
        <SwitchRow
          title="All third-party integrations"
          hint="Molo Hub, molo-relay and the update check. Only MOLO_INTEGRATIONS in the server's environment turns them off."
          checked={on}
          disabled
        />
        <SwitchRow
          title="Achievements & anonymous counters"
          hint="Signed counters to Molo Hub once a day: devices, uptime, skill runs. No names, no content."
          checked={on && integrations.achievements}
          disabled={!on || update.isPending}
          onChange={(v) => update.mutate({ achievements: v })}
        />
        <SwitchRow
          title="Push relay for phone notifications"
          hint="Wakes the Molo phone app through our relay. It sees a sealed blob and a device token, never the message."
          checked={on && integrations.relay}
          disabled
        />
      </div>
      {update.isError && (
        <Muted role="alert" className="text-danger">
          {update.error.message}
        </Muted>
      )}
      {!on && (
        <p className="m-0 rounded-xl bg-surface-2 px-3.5 py-3 text-[14px] text-muted-foreground">
          Shame you opted out of this wonderful feature. Molo will keep working just the same, only a little less proud
          of you. Remove MOLO_INTEGRATIONS=off from the environment and restart to turn them back on.
        </p>
      )}
      <Muted>
        Browser notifications keep working either way: Web Push goes straight from your server to the browser's own push
        service.
      </Muted>
    </CardSection>
  )
}

function IdentitySections({ identity }: { identity: IdentityStatus }) {
  switch (identity.mode) {
    case "off":
      return null
    case "none":
      return <NeedsPersistence />
    case "env":
      return (
        <>
          <EnvIdentity identity={identity} />
          <UseExisting locked />
        </>
      )
    case "stored":
      return (
        <>
          <PublicId identity={identity} />
          <RecoveryPhrase />
          <UseExisting locked={false} />
        </>
      )
  }
}

export function IdentityPage() {
  const identity = useIdentity()
  const integrations = useIntegrations()
  return (
    <>
      <header className="flex flex-col gap-1">
        <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-[13px] text-muted-foreground">
          <Link to="/settings">Settings</Link>
          <span aria-hidden="true">/</span>
          <span aria-current="page">Molo ID &amp; integrations</span>
        </nav>
        <h1 className="m-0 text-2xl font-bold">Molo ID &amp; integrations</h1>
        <Muted className="max-w-[72ch] text-[15px]">
          One identity for achievements and support, made when this server was created. Only counters ever leave the
          server: never app names, screens, files or what you type.
        </Muted>
      </header>
      <div className="flex max-w-[880px] flex-col gap-5">
        <QueryView query={identity}>{(id) => <IdentitySections identity={id} />}</QueryView>
        <QueryView query={integrations}>{(i) => <IntegrationsSection integrations={i} />}</QueryView>
      </div>
    </>
  )
}
