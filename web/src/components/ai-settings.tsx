import { PlusIcon, SparklesIcon } from "lucide-react"
import { useState, type ReactNode } from "react"
import { toast } from "sonner"
import type { AIConfig, AIKeyInput, AIProvider, AIProviderKind, AIState, AIUsage } from "@/api/types"
import { useAI, useAIUsage, usePutAI, useTestAIProvider } from "@/api/queries"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { icon, Meter, Muted, Panel, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import {
  budgetLine,
  budgetShare,
  defaultBaseUrls,
  defaultModels,
  formatTokens,
  formatUSD,
  keySecretFor,
  limitText,
  parseLimit,
  providerKinds,
  providerProblem,
  setScriptLimit,
  withoutProvider,
  withProvider,
} from "@/lib/ai"
import { errorMessage } from "@/lib/errors"
import { formatDateTime } from "@/lib/format"

const field = "h-11 rounded-xl bg-card"

function Line({ title, meta, actions }: { title: ReactNode; meta: ReactNode; actions?: ReactNode }) {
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

function Field({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  )
}

function SaveError({ error, purpose, retry }: { error: Error | null; purpose: string; retry: () => void }) {
  if (!error) return null
  if (needsRecentSignIn(error)) return <ConfirmItsYou purpose={purpose} onConfirmed={retry} />
  return (
    <Muted role="alert" className="text-danger">
      {errorMessage(error)}
    </Muted>
  )
}

const num = (v: number | undefined) => (v ? String(v) : "")

function ProviderForm({
  settings,
  editing,
  keySet,
  onDone,
}: {
  settings: AIConfig
  editing?: AIProvider
  keySet: boolean
  onDone: () => void
}) {
  const save = usePutAI()
  const [name, setName] = useState(editing?.name ?? (settings.providers.length === 0 ? "claude" : ""))
  const [kind, setKind] = useState<AIProviderKind>(editing?.kind ?? "anthropic")
  const [baseUrl, setBaseUrl] = useState(editing?.baseUrl ?? "")
  const [model, setModel] = useState(editing?.model ?? defaultModels.anthropic)
  const [keySecret, setKeySecret] = useState(editing?.keySecret ?? "")
  const [key, setKey] = useState("")
  const [inputPrice, setInputPrice] = useState(num(editing?.inputPrice))
  const [outputPrice, setOutputPrice] = useState(num(editing?.outputPrice))
  const provider: AIProvider = {
    name: name.trim(),
    kind,
    model: model.trim(),
    ...(baseUrl.trim() ? { baseUrl: baseUrl.trim() } : {}),
    ...(keySecret.trim() ? { keySecret: keySecret.trim() } : {}),
    ...(Number(inputPrice) > 0 ? { inputPrice: Number(inputPrice) } : {}),
    ...(Number(outputPrice) > 0 ? { outputPrice: Number(outputPrice) } : {}),
  }
  const others = settings.providers.filter((p) => p.name !== editing?.name)
  const priceProblem =
    !Number.isFinite(Number(inputPrice || 0)) || !Number.isFinite(Number(outputPrice || 0))
      ? "Prices are numbers."
      : null
  const keyProblem = key !== "" && key.trim().length < 4 ? "A key has at least 4 characters." : null
  const problem = providerProblem(provider, others) ?? priceProblem ?? keyProblem
  const keys: AIKeyInput[] = key.trim() ? [{ provider: provider.name, value: key.trim() }] : []
  const submit = () =>
    save.mutate(
      { settings: withProvider(settings, provider, editing?.name), keys },
      {
        onSuccess: () => {
          toast.success(editing ? `Saved ${provider.name}` : `Added ${provider.name}`)
          onDone()
        },
      },
    )
  const pickKind = (k: AIProviderKind) => {
    setKind(k)
    if (model === "" || model === defaultModels[kind]) setModel(defaultModels[k])
  }
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!problem) submit()
      }}
    >
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Field id="ai-name" label="Name">
          <Input
            id="ai-name"
            required
            maxLength={32}
            value={name}
            onChange={(e) => setName(e.target.value.toLowerCase())}
            placeholder="claude"
            autoComplete="off"
            spellCheck={false}
            className={`${field} font-mono`}
          />
        </Field>
        <Field id="ai-kind" label="API">
          <Select value={kind} onValueChange={(v) => pickKind(v as AIProviderKind)}>
            <SelectTrigger id="ai-kind" className={`${field} w-full`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {providerKinds.map((k) => (
                <SelectItem key={k.value} value={k.value}>
                  {k.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      <Muted>{providerKinds.find((k) => k.value === kind)?.hint}</Muted>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Field id="ai-model" label="Model">
          <Input
            id="ai-model"
            required
            maxLength={128}
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder={kind === "openai" ? "gpt-… or llama3.3" : "claude-opus-5-5"}
            autoComplete="off"
            spellCheck={false}
            className={`${field} font-mono`}
          />
        </Field>
        <Field id="ai-base" label="Base URL">
          <Input
            id="ai-base"
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
            placeholder={defaultBaseUrls[kind]}
            autoComplete="off"
            spellCheck={false}
            className={`${field} font-mono`}
          />
        </Field>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Field id="ai-key" label={keySet ? "New API key" : "API key"}>
          <Input
            id="ai-key"
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={keySet ? "Leave empty to keep the stored key" : "Empty for a local server without keys"}
            className={`${field} font-mono`}
          />
        </Field>
        <Field id="ai-secret" label="Stored as secret">
          <Input
            id="ai-secret"
            maxLength={64}
            value={keySecret}
            onChange={(e) => setKeySecret(e.target.value.toUpperCase())}
            placeholder={provider.name ? keySecretFor(provider.name) : "AI_NAME_KEY"}
            autoComplete="off"
            spellCheck={false}
            className={`${field} font-mono`}
          />
        </Field>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Field id="ai-in" label="Input, $ per million tokens">
          <Input
            id="ai-in"
            inputMode="decimal"
            value={inputPrice}
            onChange={(e) => setInputPrice(e.target.value)}
            placeholder={kind === "anthropic" ? "4" : "0"}
            className={field}
          />
        </Field>
        <Field id="ai-out" label="Output, $ per million tokens">
          <Input
            id="ai-out"
            inputMode="decimal"
            value={outputPrice}
            onChange={(e) => setOutputPrice(e.target.value)}
            placeholder={kind === "anthropic" ? "20" : "0"}
            className={field}
          />
        </Field>
      </div>
      <Muted>
        The key is kept as a server secret: write-only, masked everywhere, never given to agents or scripts. Prices are
        only for money budgets; without them the provider counts toward token budgets alone.
      </Muted>
      {name !== "" && problem && <Muted>{problem}</Muted>}
      <SaveError error={save.error} purpose="store an API key" retry={submit} />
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

function ProvidersPanel({ state }: { state: AIState }) {
  const s = state.settings
  const save = usePutAI()
  const test = useTestAIProvider()
  const [editing, setEditing] = useState<string | null>(null)
  const [testing, setTesting] = useState<string | null>(null)
  const runTest = (name: string) => {
    setTesting(name)
    test.mutate(name, {
      onSuccess: (r) =>
        toast.success(`${r.provider} answered “${r.text ?? ""}” · ${r.inputTokens + r.outputTokens} tokens`),
      onError: (e) => toast.error(errorMessage(e)),
    })
  }
  return (
    <Panel className="flex flex-col gap-1 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-semibold">Providers</span>
        {editing === null && (
          <Button variant="outline" className={tap} onClick={() => setEditing("new")}>
            <PlusIcon {...icon} />
            Add provider
          </Button>
        )}
      </div>
      {editing === "new" && <ProviderForm settings={s} keySet={false} onDone={() => setEditing(null)} />}
      {s.providers.length === 0 && editing === null && (
        <Muted className="py-3">
          No provider yet. Without one, scripts get ai_unconfigured from ai.* and everything else works.
        </Muted>
      )}
      {s.providers.map((p) =>
        editing === p.name ? (
          <ProviderForm
            key={p.name}
            settings={s}
            editing={p}
            keySet={!!p.keySecret && !state.missingKeys.includes(p.name)}
            onDone={() => setEditing(null)}
          />
        ) : (
          <Line
            key={p.name}
            title={
              <span className="flex flex-wrap items-center gap-2">
                <span className="font-mono">{p.name}</span>
                {s.default === p.name && <Pill tone="ink">default</Pill>}
                {state.missingKeys.includes(p.name) && <Pill tone="warn">key not set</Pill>}
              </span>
            }
            meta={`${providerKinds.find((k) => k.value === p.kind)?.label} · ${p.model}${p.baseUrl ? ` · ${p.baseUrl}` : ""}${
              p.inputPrice || p.outputPrice
                ? ` · $${p.inputPrice ?? 0} / $${p.outputPrice ?? 0} per M tokens`
                : " · no prices"
            }`}
            actions={
              <>
                {s.default !== p.name && (
                  <Button
                    variant="ghost"
                    className="h-11 rounded-xl"
                    disabled={save.isPending}
                    onClick={() => save.mutate({ settings: { ...s, default: p.name }, keys: [] })}
                  >
                    Make default
                  </Button>
                )}
                <Button
                  variant="ghost"
                  className="h-11 rounded-xl"
                  disabled={test.isPending}
                  onClick={() => runTest(p.name)}
                >
                  {test.isPending && testing === p.name ? "Testing…" : "Test"}
                </Button>
                <Button variant="ghost" className="h-11 rounded-xl" onClick={() => setEditing(p.name)}>
                  Edit
                </Button>
                <Button
                  variant="ghost"
                  className="h-11 rounded-xl text-danger"
                  disabled={save.isPending}
                  onClick={() => save.mutate({ settings: withoutProvider(s, p.name), keys: [] })}
                >
                  Remove
                </Button>
              </>
            }
          />
        ),
      )}
      {save.error && editing === null && (
        <Muted role="alert" className="text-danger">
          {errorMessage(save.error)}
        </Muted>
      )}
      <Muted>
        Test sends one word and counts toward the server budget. Removing a provider keeps its key in Variables; delete
        it there.
      </Muted>
    </Panel>
  )
}

function LimitFields({
  id,
  tokens,
  usd,
  onTokens,
  onUsd,
}: {
  id: string
  tokens: string
  usd: string
  onTokens: (v: string) => void
  onUsd: (v: string) => void
}) {
  return (
    <div className="grid grid-cols-[repeat(auto-fit,minmax(min(180px,100%),1fr))] gap-3">
      <Field id={`${id}-tokens`} label="Tokens a month">
        <Input
          id={`${id}-tokens`}
          inputMode="numeric"
          value={tokens}
          onChange={(e) => onTokens(e.target.value)}
          placeholder="No limit"
          className={field}
        />
      </Field>
      <Field id={`${id}-usd`} label="Dollars a month">
        <Input
          id={`${id}-usd`}
          inputMode="decimal"
          value={usd}
          onChange={(e) => onUsd(e.target.value)}
          placeholder="No limit"
          className={field}
        />
      </Field>
    </div>
  )
}

function BudgetsPanel({ settings }: { settings: AIConfig }) {
  const save = usePutAI()
  const [serverTokens, setServerTokens] = useState(num(settings.server.tokens))
  const [serverUsd, setServerUsd] = useState(num(settings.server.usd))
  const [scriptTokens, setScriptTokens] = useState(num(settings.script.tokens))
  const [scriptUsd, setScriptUsd] = useState(num(settings.script.usd))
  const [slug, setSlug] = useState("")
  const [slugTokens, setSlugTokens] = useState("")
  const [slugUsd, setSlugUsd] = useState("")
  const server = parseLimit(serverTokens, serverUsd)
  const script = parseLimit(scriptTokens, scriptUsd)
  const one = parseLimit(slugTokens, slugUsd)
  const slugOk = /^[a-z0-9][a-z0-9-]{0,63}$/.test(slug)
  const saveDefaults = () => {
    if (server && script) save.mutate({ settings: { ...settings, server, script }, keys: [] })
  }
  return (
    <Panel className="flex flex-col gap-3 p-4">
      <span className="font-semibold">Monthly budgets</span>
      <Muted>
        A call that would go over a budget is refused with ai_budget before anything is sent. Budgets reset on the 1st
        (UTC). Empty or 0 is no limit.
      </Muted>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          saveDefaults()
        }}
      >
        <span className="font-medium">Whole server</span>
        <LimitFields
          id="ai-server"
          tokens={serverTokens}
          usd={serverUsd}
          onTokens={setServerTokens}
          onUsd={setServerUsd}
        />
        <span className="font-medium">Each script</span>
        <LimitFields
          id="ai-script"
          tokens={scriptTokens}
          usd={scriptUsd}
          onTokens={setScriptTokens}
          onUsd={setScriptUsd}
        />
        {(!server || !script) && <Muted>Tokens are whole numbers; dollars are numbers.</Muted>}
        <div>
          <Button type="submit" className={tap} disabled={!server || !script || save.isPending}>
            Save budgets
          </Button>
        </div>
      </form>
      <span className="pt-2 font-medium">Single scripts</span>
      {settings.scripts.length === 0 && <Muted>Every script has the budget above.</Muted>}
      {settings.scripts.map((l) => (
        <Line
          key={l.script}
          title={<span className="font-mono">{l.script}</span>}
          meta={limitText(l)}
          actions={
            <Button
              variant="ghost"
              className="h-11 rounded-xl text-danger"
              disabled={save.isPending}
              onClick={() => save.mutate({ settings: setScriptLimit(settings, l.script, null), keys: [] })}
            >
              Remove
            </Button>
          }
        />
      ))}
      <form
        className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (slugOk && one)
            save.mutate(
              { settings: setScriptLimit(settings, slug, one), keys: [] },
              {
                onSuccess: () => {
                  setSlug("")
                  setSlugTokens("")
                  setSlugUsd("")
                },
              },
            )
        }}
      >
        <Field id="ai-slug" label="Script">
          <Input
            id="ai-slug"
            maxLength={64}
            value={slug}
            onChange={(e) => setSlug(e.target.value)}
            placeholder="greenleaf-digest"
            autoComplete="off"
            spellCheck={false}
            className={`${field} font-mono`}
          />
        </Field>
        <LimitFields id="ai-one" tokens={slugTokens} usd={slugUsd} onTokens={setSlugTokens} onUsd={setSlugUsd} />
        <div>
          <Button type="submit" variant="outline" className={tap} disabled={!slugOk || !one || save.isPending}>
            Set the script's budget
          </Button>
        </div>
      </form>
      {save.error && (
        <Muted role="alert" className="text-danger">
          {errorMessage(save.error)}
        </Muted>
      )}
    </Panel>
  )
}

function UsagePanel({ usage }: { usage: AIUsage }) {
  const share = budgetShare(usage.server, usage.limit)
  return (
    <Panel className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-semibold">Usage in {usage.month}</span>
        <Muted>Resets {formatDateTime(usage.resetsAt)}</Muted>
      </div>
      <div className="flex flex-col gap-1.5">
        <span className="text-[13px] text-muted-foreground">
          Server: {budgetLine(usage.server, usage.limit)} · {usage.server.calls} calls
        </span>
        {share !== undefined && <Meter value={share} label="Server AI budget used" />}
      </div>
      {usage.scripts.length > 0 && (
        <div className="flex flex-col">
          {usage.scripts.map((sc) => {
            const s = budgetShare(sc, sc.limit)
            return (
              <div
                key={sc.script || "owner"}
                className="flex flex-col gap-1.5 border-b border-border py-2.5 last:border-0"
              >
                <span className="flex items-center justify-between gap-2">
                  <span className="font-mono text-[14px]">{sc.script || "Owner tests"}</span>
                  <span className="text-[13px] text-muted-foreground">{sc.calls} calls</span>
                </span>
                <span className="text-[13px] text-muted-foreground">
                  {sc.script ? budgetLine(sc, sc.limit) : `${formatTokens(sc.tokens)} tokens · ${formatUSD(sc.usd)}`}
                </span>
                {s !== undefined && (
                  <Meter value={s} tone={s >= 90 ? "agent" : "accent"} label={`${sc.script} budget used`} />
                )}
              </div>
            )
          })}
        </div>
      )}
      {usage.models.length > 0 && (
        <div className="flex flex-col gap-1">
          <span className="font-medium">By model</span>
          {usage.models.map((m) => (
            <span key={`${m.provider}/${m.model}`} className="text-[13px] text-muted-foreground">
              {m.provider} · {m.model}: {formatTokens(m.inputTokens)} in, {formatTokens(m.outputTokens)} out ·{" "}
              {formatUSD(m.usd)} · {m.calls} calls
            </span>
          ))}
        </div>
      )}
      <div className="flex flex-col">
        <span className="font-medium">Latest calls</span>
        {usage.calls.length === 0 && <Muted className="py-2">No calls this month.</Muted>}
        {usage.calls.map((c, i) => (
          <Line
            key={`${c.at}-${i}`}
            title={
              <span className="flex flex-wrap items-center gap-2">
                <span className="font-mono">ai.{c.op}</span>
                <span className="text-muted-foreground">{c.script || "owner"}</span>
                {c.status !== "ok" && <Pill tone="danger">{c.status}</Pill>}
              </span>
            }
            meta={`${formatDateTime(c.at)} · ${c.provider}/${c.model} · ${c.inputTokens}+${c.outputTokens} tokens · ${formatUSD(c.usd)}${
              c.error ? ` · ${c.error}` : ""
            }`}
          />
        ))}
      </div>
    </Panel>
  )
}

export function AIPanels({ database }: { database: string }) {
  const ai = useAI()
  const usage = useAIUsage()
  return (
    <div className="flex flex-col gap-4">
      <QueryView query={ai}>
        {(state) => (
          <>
            <ProvidersPanel state={state} />
            <BudgetsPanel
              key={JSON.stringify([state.settings.server, state.settings.script])}
              settings={state.settings}
            />
          </>
        )}
      </QueryView>
      <QueryView query={usage}>{(u) => <UsagePanel usage={u} />}</QueryView>
      <Muted className="flex items-start gap-2">
        <SparklesIcon className="mt-0.5 size-4 shrink-0" {...icon} />
        <span>
          Scripts with "ai" in meta.needs send text to the provider: the owner's secrets are masked first, everything
          else leaves the server. Text from apps can carry instructions the model may follow, so scripts must treat the
          answer as data.{" "}
          {database === "memory"
            ? "In memory: providers, budgets and usage are gone after a restart."
            : "Providers, budgets and usage are kept in SQLite."}
        </span>
      </Muted>
    </div>
  )
}
