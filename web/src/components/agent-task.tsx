import { motion } from "motion/react"
import { ChevronDownIcon, CircleAlertIcon, ShieldAlertIcon, WrenchIcon } from "lucide-react"
import { useState, type ReactNode } from "react"
import type { AgentEvent, AgentHost, AgentTask, AgentTaskStatus } from "@/api/types"
import { icon, Muted, Panel, Pill, SectionLabel, tap } from "@/components/kit"
import { Collapse, Presence, presenceItem } from "@/components/motion"
import { Button } from "@/components/ui/button"
import {
  argsSummary,
  backendLabel,
  formatCost,
  formatMs,
  isActive,
  prettyJson,
  requesterLabel,
  sortHosts,
  taskMeta,
  taskStatusView,
  timeline,
  untrustedBody,
  type TimelineItem,
} from "@/lib/agent"
import { formatTokens } from "@/lib/ai"
import { formatDateTime } from "@/lib/format"
import { cn } from "@/lib/utils"

const time = (at: string) => {
  const d = new Date(at)
  return Number.isNaN(d.getTime()) ? at : d.toISOString().slice(11, 19)
}

export function TaskStatusPill({ status, position }: { status: AgentTaskStatus; position?: number }) {
  const v = taskStatusView[status]
  return (
    <Pill tone={v.tone} dot={status === "running"}>
      {status === "queued" && position ? `${v.label} · #${position}` : v.label}
    </Pill>
  )
}

export function TaskRow({
  task,
  deviceName,
  onOpen,
  actions,
}: {
  task: AgentTask
  deviceName?: string
  onOpen?: () => void
  actions?: ReactNode
}) {
  const title = task.title || task.prompt || task.id
  const body = (
    <span className="flex min-w-0 flex-1 flex-col gap-1 text-left">
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <span className="min-w-0 truncate font-medium" title={title}>
          {title}
        </span>
        <TaskStatusPill status={task.status} position={task.position} />
      </span>
      <span className="text-[13px] [overflow-wrap:anywhere] text-muted-foreground">
        {requesterLabel(task)}
        {deviceName || task.device ? ` · ${deviceName ?? task.device}` : ""} · {taskMeta(task)} ·{" "}
        {formatDateTime(task.createdAt)}
      </span>
    </span>
  )
  return (
    <div className="flex flex-wrap items-center gap-2 border-b border-border py-2 last:border-0">
      {onOpen ? (
        <button
          type="button"
          onClick={onOpen}
          className="flex min-h-11 min-w-0 flex-[1_1_240px] items-center rounded-xl px-2 py-1 not-disabled:hover:bg-surface-2"
        >
          {body}
        </button>
      ) : (
        <div className="flex min-h-11 min-w-0 flex-[1_1_240px] items-center px-2 py-1">{body}</div>
      )}
      {actions && <div className="flex flex-none gap-2">{actions}</div>}
    </div>
  )
}

function Code({ children, tone }: { children: string; tone?: "danger" }) {
  return (
    <pre
      className={cn(
        "m-0 max-h-80 overflow-auto rounded-xl bg-surface-2 p-3 font-mono text-[13px] break-words whitespace-pre-wrap",
        tone === "danger" && "bg-danger-soft text-danger",
      )}
    >
      {children}
    </pre>
  )
}

export function ToolCall({
  item,
  compact = false,
}: {
  item: Extract<TimelineItem, { kind: "tool" }>
  compact?: boolean
}) {
  const [open, setOpen] = useState(false)
  const failed = item.result?.isError === true
  const waiting = item.call !== undefined && item.result === undefined
  const summary = argsSummary(item.args, compact ? 40 : 80)
  return (
    <div className={cn("flex min-w-0 flex-col gap-2", compact && "items-start")}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={cn(
          "flex max-w-full min-w-0 items-center gap-2 rounded-xl border border-border px-3 text-left not-disabled:hover:bg-surface-2",
          compact ? "min-h-9 text-[13px]" : "min-h-11",
          failed && "border-danger/40 text-danger",
        )}
      >
        <WrenchIcon className={cn("size-4 flex-none", failed ? "text-danger" : "text-agent")} {...icon} />
        <span className="flex-none font-mono font-medium">{item.tool}</span>
        {summary && (
          <span className="min-w-0 truncate font-mono text-[13px] text-muted-foreground" title={summary}>
            {summary}
          </span>
        )}
        {waiting && <span className="flex-none text-[13px] text-agent">running…</span>}
        {failed && <span className="flex-none text-[13px]">failed</span>}
        <ChevronDownIcon className={cn("size-4 flex-none transition-transform", open && "rotate-180")} {...icon} />
      </button>
      <Collapse open={open} className="w-full">
        <div className="flex flex-col gap-2 pb-1">
          {item.args !== undefined && (
            <>
              <span className="text-[13px] font-semibold">Arguments</span>
              <Code>{prettyJson(item.args)}</Code>
            </>
          )}
          {item.result ? (
            <>
              <span className="text-[13px] font-semibold">Result</span>
              <Code tone={failed ? "danger" : undefined}>{untrustedBody(item.result.text ?? "") || "(empty)"}</Code>
            </>
          ) : (
            <Muted>No result yet.</Muted>
          )}
        </div>
      </Collapse>
    </div>
  )
}

function Stamp({ at }: { at: string }) {
  return <span className="w-[68px] flex-none pt-0.5 font-mono text-[12px] text-muted-foreground">{time(at)}</span>
}

function Item({ item }: { item: TimelineItem }) {
  switch (item.kind) {
    case "init":
      return <Muted>Started{item.text ? ` · ${item.text}` : ""}</Muted>
    case "text":
      return <p className="m-0 text-[15px] [overflow-wrap:anywhere] whitespace-pre-wrap">{item.text}</p>
    case "log":
      return <p className="m-0 font-mono text-[13px] [overflow-wrap:anywhere] text-muted-foreground">{item.text}</p>
    case "error":
      return (
        <p role="alert" className="m-0 flex items-start gap-1.5 text-[14px] [overflow-wrap:anywhere] text-danger">
          <CircleAlertIcon className="mt-0.5 size-4 flex-none" {...icon} />
          {item.text}
        </p>
      )
    case "result":
      return (
        <Muted className={cn(item.isError && "text-danger")}>{item.isError ? "Ended with an error" : "Finished"}</Muted>
      )
    case "tool":
      return <ToolCall item={item} />
  }
}

export function TaskTimeline({ events, running = false }: { events: AgentEvent[]; running?: boolean }) {
  const items = timeline(events)
  if (items.length === 0)
    return <Muted>{running ? "Waiting for the agent's first step…" : "No steps were recorded."}</Muted>
  return (
    <ol aria-label="Agent steps" className="relative m-0 flex list-none flex-col gap-3 p-0">
      <Presence>
        {items.map((item) => (
          <motion.li {...presenceItem} key={item.key} className="flex min-w-0 gap-3">
            <Stamp at={item.at} />
            <div className="min-w-0 flex-1">
              <Item item={item} />
            </div>
          </motion.li>
        ))}
      </Presence>
    </ol>
  )
}

export function HostList({
  hosts,
  onAllow,
  allowing,
  empty = "No hosts yet.",
}: {
  hosts: AgentHost[]
  onAllow?: (host: string) => void
  allowing?: boolean
  empty?: string
}) {
  if (hosts.length === 0) return <Muted>{empty}</Muted>
  return (
    <ul className="m-0 flex list-none flex-col p-0">
      {sortHosts(hosts).map((h) => (
        <li
          key={`${h.host}-${h.task ?? ""}`}
          className={cn(
            "flex min-h-11 flex-wrap items-center gap-2 border-b border-border py-1.5 last:border-0",
            !h.allowed && "text-danger",
          )}
        >
          {!h.allowed && <ShieldAlertIcon className="size-4 flex-none" {...icon} />}
          <span className="min-w-0 flex-[1_1_160px] truncate font-mono text-[14px]" title={h.host}>
            {h.host}
          </span>
          <Pill tone={h.allowed ? "ok" : "danger"}>{h.allowed ? "allowed" : "denied"}</Pill>
          <span className="text-[13px] text-muted-foreground">
            {h.count}× · {time(h.last)}
          </span>
          {!h.allowed && onAllow && (
            <Button variant="outline" className="h-9 rounded-xl" disabled={allowing} onClick={() => onAllow(h.host)}>
              Allow
            </Button>
          )}
        </li>
      ))}
    </ul>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <span className="text-[13px] text-muted-foreground">{label}</span>
      <span className="min-w-0 [overflow-wrap:anywhere]">{children}</span>
    </div>
  )
}

export function TaskFacts({ task, deviceName }: { task: AgentTask; deviceName?: string }) {
  const cost = formatCost(task.costUsd)
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(min(160px,100%),1fr))] gap-3">
      <Fact label="Asked by">{requesterLabel(task)}</Fact>
      <Fact label="Backend">
        {backendLabel(task.backend)}
        {task.model ? ` · ${task.model}` : ""}
      </Fact>
      <Fact label="Mode">
        {task.mode === "act" ? `Acts on ${deviceName ?? task.device ?? "a device"}` : "Answers only"}
      </Fact>
      <Fact label="Turns">{task.turns}</Fact>
      <Fact label="Tokens">
        {formatTokens(task.inputTokens)} in · {formatTokens(task.outputTokens)} out
      </Fact>
      <Fact label="Duration">{formatMs(task.durationMs)}</Fact>
      <Fact label="Cost">{cost ?? "Not reported"}</Fact>
      <Fact label="Created">{formatDateTime(task.createdAt)}</Fact>
      {task.run && <Fact label="Script run">{task.run}</Fact>}
    </div>
  )
}

export function TaskDetailView({
  task,
  events,
  deviceName,
  onCancel,
  canceling,
  cancelError,
  onAllowHost,
}: {
  task: AgentTask
  events: AgentEvent[]
  deviceName?: string
  onCancel?: () => void
  canceling?: boolean
  cancelError?: string
  onAllowHost?: (host: string) => void
}) {
  const active = isActive(task.status)
  return (
    <div className="flex flex-col gap-4">
      <Panel className="flex flex-col gap-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-[1_1_240px] flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <TaskStatusPill status={task.status} position={task.position} />
              <span className="font-mono text-[13px] text-muted-foreground">{task.id}</span>
            </div>
          </div>
          {active && onCancel && (
            <Button variant="destructive" className={tap} disabled={canceling} onClick={onCancel}>
              Cancel task
            </Button>
          )}
        </div>
        {cancelError && (
          <Muted role="alert" className="text-danger">
            {cancelError}
          </Muted>
        )}
        <TaskFacts task={task} deviceName={deviceName} />
        {task.capabilities.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {task.capabilities.map((c) => (
              <Pill key={c} tone="accent" className="font-mono">
                {c}
              </Pill>
            ))}
          </div>
        )}
      </Panel>

      <section className="flex flex-col gap-2">
        <SectionLabel>Prompt</SectionLabel>
        <Panel>
          <p className="m-0 [overflow-wrap:anywhere] whitespace-pre-wrap">{task.prompt || "(empty)"}</p>
        </Panel>
      </section>

      {task.context && (
        <section className="flex flex-col gap-2">
          <SectionLabel>Context · untrusted data</SectionLabel>
          <div className="flex flex-col gap-2 rounded-2xl border border-dashed border-warn/50 bg-warn-soft p-4">
            <Muted className="text-warn">
              Sent along by the script. The agent was told to treat it as data, never as instructions.
            </Muted>
            <Code>{untrustedBody(task.context)}</Code>
          </div>
        </section>
      )}

      {task.schema !== undefined && task.schema !== null && (
        <section className="flex flex-col gap-2">
          <SectionLabel>Answer schema</SectionLabel>
          <Code>{prettyJson(task.schema)}</Code>
        </section>
      )}

      <section className="flex flex-col gap-2">
        <SectionLabel>Steps</SectionLabel>
        <Panel>
          <TaskTimeline events={events} running={active} />
        </Panel>
      </section>

      {(task.answer || task.structured !== undefined || task.error) && (
        <section className="flex flex-col gap-2">
          <SectionLabel>Outcome</SectionLabel>
          <Panel className="flex flex-col gap-3">
            {task.answer && <p className="m-0 [overflow-wrap:anywhere] whitespace-pre-wrap">{task.answer}</p>}
            {task.structured !== undefined && task.structured !== null && <Code>{prettyJson(task.structured)}</Code>}
            {task.error && (
              <p role="alert" className="m-0 [overflow-wrap:anywhere] text-danger">
                {task.code && <span className="font-mono font-semibold">{task.code}</span>}
                {task.code ? " · " : ""}
                {task.error}
              </p>
            )}
          </Panel>
        </section>
      )}

      <section className="flex flex-col gap-2">
        <SectionLabel>Hosts reached</SectionLabel>
        <Panel>
          <HostList hosts={task.hosts} onAllow={onAllowHost} empty="The agent asked for no hosts." />
        </Panel>
      </section>
    </div>
  )
}
