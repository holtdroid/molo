import { OctagonXIcon } from "lucide-react"
import { useState, type ReactNode } from "react"
import type { AgentEvent, AgentStatus, AgentTask } from "@/api/types"
import { Empty, icon, Muted, Panel, Pill, tap } from "@/components/kit"
import { Collapse, Tick } from "@/components/motion"
import { TaskRow, TaskStatusPill, TaskTimeline } from "@/components/agent-task"
import { Button } from "@/components/ui/button"
import { backendLabel, backendOf, containerView, requesterLabel, signInState, untilText, usageLine } from "@/lib/agent"

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-[1_1_160px] flex-col gap-1">
      <span className="text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">{label}</span>
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">{children}</div>
    </div>
  )
}

export function AgentStatusStrip({ status, now, actions }: { status: AgentStatus; now: number; actions?: ReactNode }) {
  const s = status.settings
  const b = backendOf(status, s.backend)
  const sign = signInState(b, now)
  const expiry = s.apiKeySecret ? undefined : untilText(b?.expiresAt, now)
  const c = containerView(status)
  return (
    <Panel className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-4">
        <Stat label="Agent">
          <Pill tone={s.enabled ? "ok" : "neutral"} dot={s.enabled}>
            {s.enabled ? "On" : "Off"}
          </Pill>
        </Stat>
        <Stat label="Backend">
          <span className="min-w-0 truncate font-medium">{backendLabel(s.backend)}</span>
          {s.apiKeySecret ? (
            <Pill tone="accent">API key</Pill>
          ) : (
            status.daemon && <Pill tone={sign.tone}>{sign.label}</Pill>
          )}
          {expiry && <span className="text-[13px] text-muted-foreground">{expiry}</span>}
        </Stat>
        <Stat label="Container">
          <Pill tone={c.tone}>{c.label}</Pill>
        </Stat>
        <Stat label="Queue">
          <span className="text-[17px] font-semibold">
            <Tick value={status.queue} />
          </span>
          {status.running && <Pill tone="agent">1 running</Pill>}
        </Stat>
        <Stat label={`This month · ${status.usage.month}`}>
          <span className="text-[14px]">{usageLine(status.usage)}</span>
        </Stat>
      </div>
      {c.detail && c.tone !== "ok" && (
        <Muted role="alert" className="[overflow-wrap:anywhere] text-danger">
          {c.detail}
        </Muted>
      )}
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </Panel>
  )
}

export function StopAgentButton({
  queue,
  running,
  pending,
  disabled,
  onStop,
}: {
  queue: number
  running: boolean
  pending?: boolean
  disabled?: boolean
  onStop: () => void
}) {
  const [confirming, setConfirming] = useState(false)
  const tasks = queue + (running ? 1 : 0)
  return (
    <div className="flex w-full flex-col gap-2">
      {!confirming && (
        <Button
          variant="destructive"
          className={`${tap} self-start bg-danger text-background not-disabled:hover:bg-danger/90 dark:bg-danger`}
          disabled={disabled || pending}
          onClick={() => setConfirming(true)}
        >
          <OctagonXIcon {...icon} />
          Stop the agent
        </Button>
      )}
      <Collapse open={confirming}>
        <div
          role="alertdialog"
          aria-label="Stop the agent"
          className="flex flex-col gap-3 rounded-xl bg-danger-soft p-4"
        >
          <span className="font-semibold text-danger">
            Stop everything?{" "}
            {tasks === 0 ? "No task is waiting." : tasks === 1 ? "1 task is canceled." : `${tasks} tasks are canceled.`}
          </span>
          <Muted>The container is switched off. Scripts waiting for an answer get agent_canceled.</Muted>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="destructive"
              className={`${tap} bg-danger text-background not-disabled:hover:bg-danger/90 dark:bg-danger`}
              disabled={pending}
              onClick={() => {
                onStop()
                setConfirming(false)
              }}
            >
              Stop now
            </Button>
            <Button variant="outline" className={tap} onClick={() => setConfirming(false)}>
              Keep running
            </Button>
          </div>
        </div>
      </Collapse>
    </div>
  )
}

export function RunningTask({
  task,
  events,
  deviceName,
  onOpen,
  onCancel,
  canceling,
}: {
  task: AgentTask
  events: AgentEvent[]
  deviceName?: string
  onOpen?: () => void
  onCancel?: () => void
  canceling?: boolean
}) {
  const title = task.title || task.prompt || task.id
  return (
    <Panel className="flex flex-col gap-4 border-agent/40">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-[1_1_240px] flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="min-w-0 truncate text-[17px] font-semibold" title={title}>
              {title}
            </span>
            <TaskStatusPill status={task.status} />
          </div>
          <Muted className="[overflow-wrap:anywhere]">
            {requesterLabel(task)}
            {task.device ? ` · on ${deviceName ?? task.device}` : " · answers only"} · {task.turns} turns
          </Muted>
        </div>
        <div className="flex flex-wrap gap-2">
          {onOpen && (
            <Button variant="outline" className={tap} onClick={onOpen}>
              Details
            </Button>
          )}
          {onCancel && (
            <Button variant="destructive" className={tap} disabled={canceling} onClick={onCancel}>
              Cancel
            </Button>
          )}
        </div>
      </div>
      <TaskTimeline events={events} running />
    </Panel>
  )
}

const noNames: Record<string, string> = {}

export function AgentQueue({
  tasks,
  deviceNames = noNames,
  onOpen,
  onCancel,
  canceling,
}: {
  tasks: AgentTask[]
  deviceNames?: Record<string, string>
  onOpen?: (id: string) => void
  onCancel?: (id: string) => void
  canceling?: boolean
}) {
  if (tasks.length === 0)
    return <Empty title="Nothing waiting">Tasks from scripts, schedules and you line up here.</Empty>
  const sorted = tasks.toSorted((a, b) => (a.position ?? 1e9) - (b.position ?? 1e9))
  return (
    <Panel className="flex flex-col py-2 sm:py-2">
      {sorted.map((t) => (
        <TaskRow
          key={t.id}
          task={t}
          deviceName={t.device ? deviceNames[t.device] : undefined}
          onOpen={onOpen && (() => onOpen(t.id))}
          actions={
            onCancel && (
              <Button
                variant="ghost"
                className="h-11 rounded-xl text-danger"
                disabled={canceling}
                onClick={() => onCancel(t.id)}
              >
                Cancel
              </Button>
            )
          }
        />
      ))}
    </Panel>
  )
}
