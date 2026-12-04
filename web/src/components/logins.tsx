import { useMutation, useQuery } from "@tanstack/react-query"
import { CopyIcon, EyeIcon, EyeOffIcon, UploadIcon } from "lucide-react"
import { useEffect, useId, useState } from "react"
import { toast } from "sonner"
import { api } from "@/api"
import { useDismissVariableRequest, useImportLogins, usePutLogin, useVariableRequests } from "@/api/queries"
import type { LoginEntry, Variable, VariableRequest } from "@/api/types"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { icon, Muted, Pill, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { errorMessage } from "@/lib/errors"
import { formatDate } from "@/lib/format"
import { loginProblem, secondsLeft, splitList, variableKey } from "@/lib/variables"

const field = "h-11 rounded-xl bg-card"

function Failure({ error, purpose, retry }: { error: Error | null; purpose: string; retry: () => void }) {
  if (!error) return null
  if (needsRecentSignIn(error)) return <ConfirmItsYou purpose={purpose} onConfirmed={retry} />
  return (
    <Muted role="alert" className="text-danger">
      {errorMessage(error)}
    </Muted>
  )
}

function copy(text: string) {
  navigator.clipboard.writeText(text).then(
    () => toast.success("Copied"),
    () => toast.error("The browser blocked the clipboard. Select the text and copy it."),
  )
}

export type LoginPreset = { name: string; script?: string; apps: string[]; sites: string[] }

export function LoginForm({
  initial,
  preset,
  editing,
  onDone,
}: {
  initial?: LoginEntry
  preset?: LoginPreset
  editing?: { name: string; script?: string }
  onDone: () => void
}) {
  const id = useId()
  const save = usePutLogin()
  const [name, setName] = useState(editing?.name ?? preset?.name ?? "")
  const [script, setScript] = useState(editing?.script ?? preset?.script ?? "")
  const [title, setTitle] = useState(initial?.title ?? "")
  const [username, setUsername] = useState(initial?.username ?? "")
  const [password, setPassword] = useState(initial?.password ?? "")
  const [totp, setTotp] = useState(initial?.totp ?? "")
  const [notes, setNotes] = useState(initial?.notes ?? "")
  const [appsText, setApps] = useState((initial?.apps ?? preset?.apps ?? []).join("\n"))
  const [sitesText, setSites] = useState((initial?.sites ?? preset?.sites ?? []).join("\n"))
  const [show, setShow] = useState(false)
  const problem = loginProblem({ name, title, password, isNew: initial === undefined, script })
  const submit = () =>
    save.mutate(
      {
        name,
        ...(script ? { script } : {}),
        title,
        username,
        password,
        totp,
        notes,
        apps: splitList(appsText),
        sites: splitList(sitesText),
      },
      { onSuccess: onDone },
    )
  const text = (key: string, label: string, value: string, set: (v: string) => void, extra: object = {}) => (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={`${id}-${key}`}>{label}</Label>
      <Input
        id={`${id}-${key}`}
        value={value}
        onChange={(e) => set(e.target.value)}
        autoComplete="off"
        spellCheck={false}
        className={field}
        {...extra}
      />
    </div>
  )
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!problem) submit()
      }}
    >
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        {text("name", "Name", name, (v) => setName(v.toUpperCase()), {
          readOnly: editing !== undefined,
          maxLength: 64,
          placeholder: "SHOP_ACCOUNT",
          className: `${field} font-mono`,
        })}
        {text("script", "Script", script, setScript, {
          readOnly: editing !== undefined,
          maxLength: 64,
          placeholder: "Every script",
          className: `${field} font-mono`,
        })}
        {text("title", "Title", title, setTitle, { maxLength: 200, placeholder: "GastroMarket" })}
        {text("username", "Username", username, setUsername, { maxLength: 500 })}
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-password`}>Password</Label>
        <div className="flex gap-2">
          <Input
            id={`${id}-password`}
            type={show ? "text" : "password"}
            autoComplete="new-password"
            spellCheck={false}
            maxLength={1024}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            className={`${field} font-mono`}
          />
          <Button
            type="button"
            variant="outline"
            className="size-11 rounded-xl"
            aria-label={show ? "Hide password" : "Show password"}
            onClick={() => setShow(!show)}
          >
            {show ? <EyeOffIcon {...icon} /> : <EyeIcon {...icon} />}
          </Button>
        </div>
      </div>
      {text("totp", "TOTP seed or otpauth:// URI (optional)", totp, setTotp, { className: `${field} font-mono` })}
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-apps`}>Apps, one package per line</Label>
          <Textarea
            id={`${id}-apps`}
            value={appsText}
            onChange={(e) => setApps(e.target.value)}
            placeholder="com.example.shop"
            spellCheck={false}
            className="rounded-xl bg-card font-mono"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-sites`}>Sites, one per line</Label>
          <Textarea
            id={`${id}-sites`}
            value={sitesText}
            onChange={(e) => setSites(e.target.value)}
            placeholder="https://shop.example.dev"
            spellCheck={false}
            className="rounded-xl bg-card font-mono"
          />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-notes`}>Notes</Label>
        <Textarea
          id={`${id}-notes`}
          value={notes}
          maxLength={4096}
          onChange={(e) => setNotes(e.target.value)}
          className="rounded-xl bg-card"
        />
      </div>
      {name !== "" && problem && <Muted>{problem}</Muted>}
      <Failure error={save.error} purpose="save a login" retry={submit} />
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

function useNow(ms: number) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), ms)
    return () => clearInterval(t)
  }, [ms])
  return now
}

function TotpCode({ name, script }: { name: string; script?: string }) {
  const now = useNow(1000)
  const code = useQuery({
    queryKey: ["login-totp", variableKey({ name, script })],
    queryFn: () => api.loginCode(name, script),
    refetchInterval: (q) =>
      q.state.data ? Math.max(500, Date.parse(q.state.data.validUntil) - Date.now() + 200) : false,
    retry: false,
  })
  if (code.error) return <Failure error={code.error} purpose="see the code" retry={() => void code.refetch()} />
  if (!code.data) return <Muted>Loading the code…</Muted>
  const left = secondsLeft(code.data.validUntil, now)
  return (
    <div className="flex flex-wrap items-center gap-3">
      <span className="font-mono text-2xl font-semibold tracking-widest" aria-live="polite">
        {code.data.code.replace(/^(\d{3})(\d+)$/, "$1 $2")}
      </span>
      <Pill tone={left <= 5 ? "warn" : "neutral"}>{left} s</Pill>
      <Button variant="outline" className={tap} onClick={() => copy(code.data.code)}>
        <CopyIcon {...icon} />
        Copy code
      </Button>
    </div>
  )
}

export function LoginDetails({ v, onClose }: { v: Variable; onClose: () => void }) {
  const reveal = useMutation({ mutationFn: () => api.revealLogin(v.name, v.script) })
  const [editing, setEditing] = useState(false)
  const [show, setShow] = useState(false)
  const entry = reveal.data
  if (editing && entry)
    return (
      <LoginForm
        initial={entry}
        editing={{ name: v.name, script: v.script }}
        onDone={() => {
          setEditing(false)
          onClose()
        }}
      />
    )
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-semibold">{v.login?.title ?? v.name}</span>
      {!entry && (
        <>
          <Muted>The password, one-time code and notes are shown after you confirm it&apos;s you.</Muted>
          <div className="flex gap-2">
            <Button className={tap} disabled={reveal.isPending} onClick={() => reveal.mutate()}>
              <EyeIcon {...icon} />
              Show
            </Button>
            <Button variant="outline" className={tap} onClick={onClose}>
              Close
            </Button>
          </div>
          <Failure error={reveal.error} purpose="see the password" retry={() => reveal.mutate()} />
        </>
      )}
      {entry && (
        <>
          {entry.username && (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">Username</span>
              <span className="font-mono break-all">{entry.username}</span>
              <Button variant="ghost" className="h-11 rounded-xl" onClick={() => copy(entry.username ?? "")}>
                Copy
              </Button>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-muted-foreground">Password</span>
            <span className="font-mono break-all">{show ? entry.password : "••••••••"}</span>
            <Button variant="ghost" className="h-11 rounded-xl" onClick={() => setShow(!show)}>
              {show ? "Hide" : "Show"}
            </Button>
            <Button variant="ghost" className="h-11 rounded-xl" onClick={() => copy(entry.password)}>
              Copy
            </Button>
          </div>
          {entry.totp && <TotpCode name={v.name} script={v.script} />}
          {entry.notes && <p className="text-[15px] whitespace-pre-wrap">{entry.notes}</p>}
          <div className="flex gap-2">
            <Button className={tap} onClick={() => setEditing(true)}>
              Edit
            </Button>
            <Button variant="outline" className={tap} onClick={onClose}>
              Close
            </Button>
          </div>
        </>
      )}
    </div>
  )
}

export function loginMeta(v: Variable) {
  const l = v.login
  if (!l) return null
  const parts = [l.title, l.username, ...l.apps, ...l.sites].filter(Boolean)
  return `${parts.join(" · ")}${l.hasTotp ? " · TOTP" : ""} · updated ${formatDate(v.updatedAt)}`
}

export function ImportLogins({ onDone }: { onDone: () => void }) {
  const id = useId()
  const importer = useImportLogins()
  const [csv, setCsv] = useState("")
  const run = () => importer.mutate(csv)
  const result = importer.data
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4">
      <span className="font-semibold">Import logins from CSV</span>
      <Muted>
        Export from Bitwarden, 1Password or Chrome as CSV. Entries are added under names made from their titles; nothing
        is replaced. Delete the exported file afterwards: it holds every password in plain text.
      </Muted>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-file`}>CSV file</Label>
        <Input
          id={`${id}-file`}
          type="file"
          accept=".csv,text/csv"
          className={field}
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) void file.text().then(setCsv)
          }}
        />
      </div>
      <Failure error={importer.error} purpose="import logins" retry={run} />
      {result && (
        <Muted role="status">
          Imported {result.imported.length} from {result.format}
          {result.imported.length > 0 && `: ${result.imported.join(", ")}`}.
          {result.skipped.length > 0 &&
            ` Skipped ${result.skipped.map((s) => `line ${s.line} (${s.reason})`).join(", ")}.`}
        </Muted>
      )}
      <div className="flex gap-2">
        <Button className={tap} disabled={csv === "" || importer.isPending} onClick={run}>
          <UploadIcon {...icon} />
          Import
        </Button>
        <Button variant="outline" className={tap} onClick={onDone}>
          {result ? "Done" : "Cancel"}
        </Button>
      </div>
    </div>
  )
}

export function VariableRequests({ onFill }: { onFill: (r: VariableRequest) => void }) {
  const requests = useVariableRequests()
  const dismiss = useDismissVariableRequest()
  const list = requests.data ?? []
  if (list.length === 0) return null
  return (
    <div className="flex flex-col gap-2 rounded-xl bg-surface-2 p-4">
      <span className="font-semibold">Agents asked for</span>
      {list.map((r) => (
        <div
          key={r.id}
          className="flex flex-wrap items-center justify-between gap-3 border-b border-border py-2 last:border-0"
        >
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="flex flex-wrap items-center gap-2 font-medium">
              <span className="font-mono">{r.name}</span>
              <Pill tone="ink">{r.kind}</Pill>
              {r.script && (
                <Pill tone="accent" className="font-mono">
                  {r.script}
                </Pill>
              )}
            </span>
            <span className="text-[13px] text-muted-foreground">
              {r.why} · {r.requestedBy} · {formatDate(r.createdAt)}
              {[...r.apps, ...r.sites].length > 0 && ` · ${[...r.apps, ...r.sites].join(", ")}`}
            </span>
          </div>
          <div className="flex gap-2">
            <Button variant="outline" className="h-11 rounded-xl" onClick={() => onFill(r)}>
              Fill in
            </Button>
            <Button
              variant="ghost"
              className="h-11 rounded-xl"
              disabled={dismiss.isPending}
              onClick={() => dismiss.mutate(r.id)}
            >
              Dismiss
            </Button>
          </div>
        </div>
      ))}
      {dismiss.error && (
        <Muted role="alert" className="text-danger">
          {errorMessage(dismiss.error)}
        </Muted>
      )}
    </div>
  )
}
