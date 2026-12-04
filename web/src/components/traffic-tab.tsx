import { ArrowLeftIcon, CircleStopIcon, RadioIcon } from "lucide-react"
import { useId, useState } from "react"
import type { Device, TrafficFlow, TrafficMode, TrafficState } from "@/api/types"
import { useSetTrafficMode, useTraffic, useTrafficCapture, useTrafficFlow, useTrafficFlows } from "@/api/queries"
import { icon, Mono, Muted, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { errorMessage } from "@/lib/errors"
import {
  flowMeta,
  flowQuery,
  headerLines,
  prettyBody,
  splitUrl,
  statusFilters,
  statusLabel,
  statusTone,
  trafficModeHint,
  trafficModeLabel,
  trafficModes,
  trafficStatus,
  windowLine,
} from "@/lib/traffic"
import { cn } from "@/lib/utils"

function ModeSetting({ device, state }: { device: Device; state: TrafficState }) {
  const setMode = useSetTrafficMode(device.id)
  const id = useId()
  return (
    <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
      <legend className="mb-2 text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">
        App traffic
      </legend>
      <RadioGroup
        value={state.mode}
        disabled={setMode.isPending}
        onValueChange={(v) => setMode.mutate(v as TrafficMode)}
        className="gap-2"
      >
        {trafficModes.map((m) => (
          <Label
            key={m}
            htmlFor={`${id}-${m}`}
            className={cn(
              "flex cursor-pointer items-start gap-3 rounded-xl border p-3 font-normal",
              state.mode === m ? "border-primary bg-primary-soft" : "border-border",
            )}
          >
            <RadioGroupItem id={`${id}-${m}`} value={m} className="mt-1" />
            <span className="flex flex-col gap-0.5">
              <span className="font-semibold">{trafficModeLabel[m]}</span>
              <span className="text-[13px] text-muted-foreground">{trafficModeHint[m]}</span>
            </span>
          </Label>
        ))}
      </RadioGroup>
      {setMode.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(setMode.error)}
        </Muted>
      )}
    </fieldset>
  )
}

function CaptureStrip({ device, state }: { device: Device; state: TrafficState }) {
  const capture = useTrafficCapture(device.id)
  const status = trafficStatus(state)
  const ready = state.running && state.available
  return (
    <section aria-label="Capture" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Pill tone={status.tone} dot>
          {status.label}
        </Pill>
        {state.running && state.available && <Muted>{state.flows} kept on the device</Muted>}
      </div>
      {status.note && <Muted>{status.note}</Muted>}
      {state.windows.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {state.windows.map((w) => (
            <li key={w.id} className="text-[13px]">
              {windowLine(w.by, w.until)}
            </li>
          ))}
        </ul>
      )}
      {state.mode === "on-demand" && (ready || state.windows.length > 0) && (
        <div className="flex flex-wrap gap-2">
          {ready && (
            <Button variant="outline" className={tap} disabled={capture.isPending} onClick={() => capture.mutate(true)}>
              <RadioIcon {...icon} />
              Capture 10 min
            </Button>
          )}
          {state.windows.length > 0 && (
            <Button
              variant="outline"
              className={tap}
              disabled={capture.isPending}
              onClick={() => capture.mutate(false)}
            >
              <CircleStopIcon {...icon} />
              Stop all captures
            </Button>
          )}
        </div>
      )}
      {capture.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(capture.error)}
        </Muted>
      )}
    </section>
  )
}

function Headers({ title, headers }: { title: string; headers?: Record<string, string> }) {
  const lines = headerLines(headers)
  if (lines.length === 0) return null
  return (
    <details className="rounded-xl border border-border p-3">
      <summary className="cursor-pointer text-[13px] font-semibold">
        {title} ({lines.length})
      </summary>
      <dl className="m-0 mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-[13px]">
        {lines.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="font-mono text-muted-foreground">{k}</dt>
            <dd className="m-0 font-mono break-all">{v}</dd>
          </div>
        ))}
      </dl>
    </details>
  )
}

function Body({ title, text, mime, note }: { title: string; text?: string; mime?: string; note?: string }) {
  if (!text && !note) return null
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-semibold">{title}</span>
      {text ? (
        <pre className="m-0 max-h-80 overflow-auto rounded-xl bg-surface-2 p-3 font-mono text-[12px] break-all whitespace-pre-wrap">
          {prettyBody(text, mime)}
        </pre>
      ) : (
        <Muted>{note}</Muted>
      )}
    </div>
  )
}

const skipped: Record<string, string> = {
  type: "Not kept: images, media and fonts have no body.",
  size: "Not kept: too big.",
  unavailable: "Not kept.",
}

function FlowDetail({ device, flowId, onBack }: { device: Device; flowId: string; onBack: () => void }) {
  const flow = useTrafficFlow(device.id, flowId)
  return (
    <div className="flex flex-col gap-3">
      <Button variant="ghost" className={cn(tap, "self-start px-2")} onClick={onBack}>
        <ArrowLeftIcon {...icon} />
        All requests
      </Button>
      <QueryView query={flow}>
        {(f) => (
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1">
              <div className="flex items-center gap-2">
                <Mono className="text-[13px] font-semibold">{f.method}</Mono>
                <Pill tone={statusTone(f)}>{statusLabel(f)}</Pill>
              </div>
              <Mono className="text-[13px] break-all">{f.url}</Mono>
              <Muted>{flowMeta(f)}</Muted>
              {f.error && <Muted className="text-danger">{f.error}</Muted>}
            </div>
            <Headers title="Request headers" headers={f.requestHeaders} />
            <Body
              title="Request body"
              text={f.postData}
              mime={f.requestHeaders?.["Content-Type"]}
              note={f.postDataTruncated ? "Cut by the device." : undefined}
            />
            <Headers title="Response headers" headers={f.responseHeaders} />
            <Body
              title={f.bodyTruncated ? "Response body (cut by the device)" : "Response body"}
              text={f.bodyBase64 ? undefined : f.body}
              mime={f.mimeType}
              note={f.bodyBase64 ? "Binary body, not shown." : f.bodySkipped ? skipped[f.bodySkipped] : undefined}
            />
          </div>
        )}
      </QueryView>
    </div>
  )
}

function FlowRow({ flow, onOpen }: { flow: TrafficFlow; onOpen: () => void }) {
  const { host, path } = splitUrl(flow.url)
  return (
    <li className="border-b border-border last:border-b-0">
      <button
        type="button"
        onClick={onOpen}
        className="flex min-h-11 w-full items-center gap-3 py-2 text-left hover:bg-surface-2"
      >
        <Mono className="w-14 shrink-0 text-[12px] font-semibold">{flow.method}</Mono>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-[14px]">{path || "/"}</span>
          <span className="truncate text-[12px] text-muted-foreground">
            {host}
            {flowMeta(flow) ? ` · ${flowMeta(flow)}` : ""}
          </span>
        </span>
        <Pill tone={statusTone(flow)}>{statusLabel(flow)}</Pill>
      </button>
    </li>
  )
}

function FlowList({ device, state }: { device: Device; state: TrafficState }) {
  const [contains, setContains] = useState("")
  const [status, setStatus] = useState("")
  const [open, setOpen] = useState<string>()
  const filterId = useId()
  const query = flowQuery(contains, status)
  const enabled = state.mode !== "off" && state.running && state.available
  const flows = useTrafficFlows(device.id, query, enabled && open === undefined)
  if (!enabled) return null
  if (open !== undefined) return <FlowDetail device={device} flowId={open} onBack={() => setOpen(undefined)} />
  return (
    <section aria-label="Requests" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end gap-2">
        <div className="flex min-w-40 flex-1 flex-col gap-1.5">
          <Label htmlFor={filterId} className="text-[13px] font-normal text-muted-foreground">
            Address contains
          </Label>
          <Input
            id={filterId}
            value={contains}
            placeholder="api.example.dev/v1"
            onChange={(e) => setContains(e.target.value)}
            className="h-11 rounded-xl"
          />
        </div>
        <Select value={status || "any"} onValueChange={(v) => setStatus(v === "any" ? "" : v)}>
          <SelectTrigger aria-label="Status" className="h-11 w-auto min-w-28 rounded-xl">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {statusFilters.map((s) => (
              <SelectItem key={s || "any"} value={s || "any"}>
                {s || "Any status"}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <QueryView query={flows}>
        {(f) =>
          f.flows.length === 0 ? (
            <Muted className="text-[15px]">No requests yet. Use an app on the device and they show up here.</Muted>
          ) : (
            <ul className="m-0 flex list-none flex-col p-0">
              {f.flows.toReversed().map((flow) => (
                <FlowRow key={flow.id} flow={flow} onOpen={() => setOpen(flow.id)} />
              ))}
            </ul>
          )
        }
      </QueryView>
    </section>
  )
}

export function TrafficTab({ device }: { device: Device }) {
  const state = useTraffic(device.id)
  return (
    <QueryView query={state}>
      {(s) => (
        <div className="flex flex-col gap-5">
          <div className="flex items-center justify-between gap-2">
            <h3 className="m-0 text-[17px] font-semibold">Traffic</h3>
            <Pill tone="warn">Browser and MCP only</Pill>
          </div>
          <ModeSetting device={device} state={s} />
          <CaptureStrip device={device} state={s} />
          <FlowList device={device} state={s} />
          <Muted>
            Agents read requests with the traffic capability; scripts with traffic.capture and traffic.waitFor. Bodies
            can hold the apps' sign-in tokens.
          </Muted>
        </div>
      )}
    </QueryView>
  )
}
