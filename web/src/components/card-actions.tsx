import { CameraIcon, CircleHelpIcon } from "lucide-react"
import { useId, useState, type FormEvent } from "react"
import { toast } from "sonner"
import { api } from "@/api"
import { useAnswerPrompt, useDevices, usePrompts, useRunWidget } from "@/api/queries"
import type { OwnerPrompt, PromptAnswer, WidgetView } from "@/api/types"
import { icon, Muted, Panel, SectionLabel, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { errorMessage } from "@/lib/errors"
import { inputProblem, toBase64, walletSpec, widgetButtons, widgetSpec, type ActionInput } from "@/lib/widgets"

const pictureTypes = "image/png,image/jpeg"

async function pictureBytes(file: File): Promise<string> {
  return toBase64(new Uint8Array(await file.arrayBuffer()))
}

export function DevicePicker({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const id = useId()
  const devices = useDevices().data ?? []
  if (devices.length < 2) return null
  return (
    <div className="flex items-center gap-3">
      <Label htmlFor={id} className="text-[13px] text-muted-foreground">
        Run on
      </Label>
      <Select value={value || devices[0]?.id} onValueChange={onChange}>
        <SelectTrigger id={id} className="h-11 w-56 rounded-xl">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {devices.map((d) => (
            <SelectItem key={d.id} value={d.id}>
              {d.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

type Pending = { index: number; label: string; confirm?: string; input?: ActionInput }

function pendingAction(view: WidgetView, index: number): Pending | undefined {
  if (index === -1) return { index, label: "Refresh" }
  if (view.kind === "wallet") {
    const a = walletSpec(view).actions?.[index]
    return a && { index, label: a.label, confirm: a.confirm, input: a.input }
  }
  const b = widgetButtons(widgetSpec(view))[index]
  return b && { index, label: b.label, confirm: b.confirm }
}

export function useCardRun(view: WidgetView, device: string) {
  const run = useRunWidget()
  const devices = useDevices().data ?? []
  const [pending, setPending] = useState<Pending>()
  const target = devices.length > 1 ? device || devices[0]?.id : undefined
  const start = (p: Pending, input?: string, image?: string) =>
    run.mutate(
      { kind: view.kind, id: view.id, input: { action: p.index, input, image, device: target } },
      {
        onSuccess: (r) => {
          setPending(undefined)
          toast.success(`${p.label}: started ${r.slug}`)
        },
        onError: (e) => toast.error(errorMessage(e)),
      },
    )
  const trigger = (index: number) => {
    const p = pendingAction(view, index)
    if (!p) return
    if (p.confirm || p.input) setPending(p)
    else start(p)
  }
  return { trigger, pending, cancel: () => setPending(undefined), start, busy: run.isPending }
}

export function ActionForm({
  pending,
  busy,
  onCancel,
  onStart,
}: {
  pending: Pending
  busy: boolean
  onCancel: () => void
  onStart: (input?: string, image?: string) => void
}) {
  const id = useId()
  const [value, setValue] = useState("")
  const [problem, setProblem] = useState<string>()
  const kind = pending.input?.kind
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!kind) return onStart()
    const p = inputProblem(kind, value)
    setProblem(p)
    if (!p) onStart(value.trim())
  }
  const picture = async (file: File | undefined) => {
    if (file) onStart(undefined, await pictureBytes(file))
  }
  return (
    <form
      onSubmit={submit}
      aria-label={pending.label}
      className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-4"
    >
      <div className="text-[15px] font-semibold">{pending.label}</div>
      {pending.confirm ? <p className="m-0 text-[15px]">{pending.confirm}</p> : null}
      {kind === "photo" ? (
        <Muted>Photo input is not available yet.</Muted>
      ) : kind ? (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={id}>
            {pending.input?.prompt || (kind === "code" ? "Code" : kind === "number" ? "Number" : "Text")}
          </Label>
          <Input
            id={id}
            value={value}
            inputMode={kind === "number" ? "decimal" : undefined}
            onChange={(e) => setValue(e.target.value)}
            aria-invalid={problem ? true : undefined}
            className="h-11 rounded-xl"
            autoFocus
          />
          {problem ? <span className="text-[13px] text-danger">{problem}</span> : null}
        </div>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" className={tap} disabled={busy || kind === "photo"}>
          {kind ? "Run" : "Yes, run it"}
        </Button>
        {kind === "code" ? (
          <Button type="button" variant="outline" className={tap} disabled={busy} asChild>
            <label>
              <CameraIcon {...icon} />
              From a picture
              <input
                type="file"
                accept={pictureTypes}
                className="sr-only"
                onChange={(e) => void picture(e.target.files?.[0])}
              />
            </label>
          </Button>
        ) : null}
        <Button type="button" variant="ghost" className={tap} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function PromptCard({ prompt }: { prompt: OwnerPrompt }) {
  const id = useId()
  const answer = useAnswerPrompt()
  const [value, setValue] = useState("")
  const [problem, setProblem] = useState<string>()
  const send = (a: PromptAnswer) =>
    answer.mutate({ id: prompt.id, answer: a }, { onError: (e) => toast.error(errorMessage(e)) })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const p = inputProblem(prompt.input ?? "text", value)
    setProblem(p)
    if (!p) send({ value: value.trim() })
  }
  const picture = async (file: File | undefined) => {
    if (file) send({ image: await pictureBytes(file) })
  }
  const busy = answer.isPending
  return (
    <li className="flex flex-col gap-3 rounded-2xl border border-agent/40 bg-card p-4">
      <div className="flex items-start gap-3">
        <CircleHelpIcon className="mt-0.5 size-5 flex-none text-agent" {...icon} />
        <div className="flex min-w-0 flex-col gap-0.5">
          <span className="text-[15px] font-semibold">{prompt.question}</span>
          <Muted>
            {prompt.name} · {prompt.device}
          </Muted>
        </div>
      </div>
      {prompt.kind === "choose" ? (
        <div className="flex flex-wrap gap-2">
          {(prompt.options ?? []).map((o, i) => (
            <Button key={i} variant="outline" className={tap} disabled={busy} onClick={() => send({ choice: i })}>
              {o}
            </Button>
          ))}
        </div>
      ) : prompt.kind === "confirm" ? (
        <div className="flex flex-wrap gap-2">
          <Button className={tap} disabled={busy} onClick={() => send({ confirmed: true })}>
            Yes
          </Button>
          <Button variant="outline" className={tap} disabled={busy} onClick={() => send({ confirmed: false })}>
            No
          </Button>
        </div>
      ) : (
        <form onSubmit={submit} className="flex flex-col gap-1.5">
          <Label htmlFor={id} className="sr-only">
            Answer
          </Label>
          <div className="flex flex-wrap gap-2">
            <Input
              id={id}
              value={value}
              inputMode={prompt.input === "number" ? "decimal" : undefined}
              onChange={(e) => setValue(e.target.value)}
              aria-invalid={problem ? true : undefined}
              className="h-11 max-w-xs flex-1 rounded-xl"
            />
            <Button type="submit" className={tap} disabled={busy}>
              Send
            </Button>
            {prompt.input === "code" ? (
              <Button type="button" variant="outline" className={tap} disabled={busy} asChild>
                <label>
                  <CameraIcon {...icon} />
                  From a picture
                  <input
                    type="file"
                    accept={pictureTypes}
                    className="sr-only"
                    onChange={(e) => void picture(e.target.files?.[0])}
                  />
                </label>
              </Button>
            ) : null}
          </div>
          {problem ? <span className="text-[13px] text-danger">{problem}</span> : null}
        </form>
      )}
      <div>
        <Button variant="ghost" className={tap} disabled={busy} onClick={() => send({ cancel: true })}>
          Don't answer
        </Button>
      </div>
    </li>
  )
}

export function OwnerPrompts() {
  const prompts = usePrompts().data ?? []
  if (prompts.length === 0) return null
  return (
    <section aria-labelledby="prompts-label" className="flex flex-col gap-3">
      <SectionLabel id="prompts-label">Scripts are asking</SectionLabel>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {prompts.map((p) => (
          <PromptCard key={p.id} prompt={p} />
        ))}
      </ul>
    </section>
  )
}

export const appIconUrl = (pkg: string) => api.appIconUrl(pkg)

export function EmptyCards({ children }: { children: string }) {
  return <Panel className="text-[15px] text-muted-foreground">{children}</Panel>
}
