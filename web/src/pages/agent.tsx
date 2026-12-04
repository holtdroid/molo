import { Link, useNavigate } from "@tanstack/react-router"
import { ChevronLeftIcon, SearchIcon } from "lucide-react"
import { useEffect, useReducer, useState } from "react"
import { toast } from "sonner"
import { api } from "@/api"
import {
  useAgentStatus,
  useAgentStream,
  useAgentTask,
  useAgentTasks,
  useAskAgent,
  useCancelAgentTask,
  useDevices,
  usePutAgent,
  useStopAgent,
} from "@/api/queries"
import type { AgentTaskStatus } from "@/api/types"
import { AgentChat, type ChatTurn } from "@/components/agent-chat"
import { AgentQueue, AgentStatusStrip, RunningTask, StopAgentButton } from "@/components/agent-live"
import { TaskDetailView, TaskRow } from "@/components/agent-task"
import { useNow } from "@/components/builtin-agent-panel"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { Empty, icon, Muted, PageHeader, Panel, QueryView, tap } from "@/components/kit"
import { Crossfade } from "@/components/motion"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  applyUpdate,
  chatBusy,
  chatReducer,
  emptyChat,
  emptyLive,
  followUpId,
  lastSeq,
  taskStatuses,
  taskStatusView,
  withHost,
  withLive,
  type Chat,
  type ChatAction,
  type Live,
} from "@/lib/agent"
import { errorMessage } from "@/lib/errors"

export const agentTabs = ["live", "history", "ask"] as const
export type AgentTab = (typeof agentTabs)[number]

export function validateAgentSearch(search: Record<string, unknown>): { tab?: AgentTab } {
  const tab = agentTabs.find((t) => t === search.tab)
  return tab ? { tab } : {}
}

const CHAT_KEY = "molo.agent.chat"

function useDeviceNames() {
  const devices = useDevices().data ?? []
  return {
    list: devices.map((d) => ({ id: d.id, name: d.name })),
    names: Object.fromEntries(devices.map((d) => [d.id, d.name])) as Record<string, string>,
  }
}

function LiveTab({ open, live }: { open: (id: string) => void; live: Live }) {
  const status = useAgentStatus()
  const queued = useAgentTasks({ status: "queued" })
  const stop = useStopAgent()
  const cancel = useCancelAgentTask()
  const { names } = useDeviceNames()
  const now = useNow()
  const runningId = status.data?.running?.id
  const seed = useAgentTask(runningId)
  const running = runningId ? withLive(seed.data, live, runningId) : undefined
  const queue = (queued.data?.pages.flatMap((p) => p.tasks) ?? [])
    .map((t) => live.tasks[t.id] ?? t)
    .filter((t) => t.status === "queued")
  return (
    <QueryView query={status}>
      {(s) => (
        <div className="flex flex-col gap-6">
          <AgentStatusStrip
            status={s}
            now={now}
            actions={
              <StopAgentButton
                queue={s.queue}
                running={Boolean(s.running)}
                pending={stop.isPending}
                disabled={!s.settings.enabled && !s.running && s.queue === 0}
                onStop={() =>
                  stop.mutate(undefined, {
                    onSuccess: (n) =>
                      toast.success(n === 1 ? "Stopped; 1 task canceled" : `Stopped; ${n} tasks canceled`),
                    onError: (e) => toast.error(errorMessage(e)),
                  })
                }
              />
            }
          />
          <section className="flex flex-col gap-2">
            <h2 className="m-0 text-lg font-semibold">Running now</h2>
            <Crossfade stateKey={running && running.task.status === "running" ? running.task.id : "idle"}>
              {running && running.task.status === "running" ? (
                <RunningTask
                  task={running.task}
                  events={running.events}
                  deviceName={running.task.device ? names[running.task.device] : undefined}
                  onOpen={() => open(running.task.id)}
                  onCancel={() => cancel.mutate(running.task.id)}
                  canceling={cancel.isPending}
                />
              ) : (
                <Empty title="The agent is idle">
                  {s.settings.enabled
                    ? "When a script, a schedule or you give it a task, every step shows up here as it happens."
                    : "It's switched off. Turn it on in Settings → AI."}
                </Empty>
              )}
            </Crossfade>
          </section>
          <section className="flex flex-col gap-2">
            <h2 className="m-0 text-lg font-semibold">Queue</h2>
            <QueryView query={queued}>
              {() => (
                <AgentQueue
                  tasks={queue}
                  deviceNames={names}
                  onOpen={open}
                  onCancel={(id) => cancel.mutate(id)}
                  canceling={cancel.isPending}
                />
              )}
            </QueryView>
          </section>
          {cancel.error && (
            <Muted role="alert" className="text-danger">
              {errorMessage(cancel.error)}
            </Muted>
          )}
        </div>
      )}
    </QueryView>
  )
}

const ALL = "all"

function HistoryTab({ open }: { open: (id: string) => void }) {
  const [q, setQ] = useState("")
  const [status, setStatus] = useState<AgentTaskStatus | undefined>()
  const [debounced, setDebounced] = useState("")
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q.trim()), 300)
    return () => clearTimeout(t)
  }, [q])
  const tasks = useAgentTasks({ q: debounced || undefined, status })
  const { names } = useDeviceNames()
  const list = tasks.data?.pages.flatMap((p) => p.tasks) ?? []
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-2">
        <div className="relative min-w-0 flex-[1_1_260px]">
          <SearchIcon
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            {...icon}
          />
          <Input
            type="search"
            aria-label="Search tasks"
            placeholder="Search prompts, answers, tool calls…"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            className="h-11 rounded-xl pl-9"
          />
        </div>
        <Select value={status ?? ALL} onValueChange={(v) => setStatus(v === ALL ? undefined : (v as AgentTaskStatus))}>
          <SelectTrigger aria-label="Status" className="h-11 w-44 rounded-xl">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>Every status</SelectItem>
            {taskStatuses.map((st) => (
              <SelectItem key={st} value={st}>
                {taskStatusView[st].label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <QueryView query={tasks}>
        {() =>
          list.length === 0 ? (
            <Empty title={debounced || status ? "No task matches" : "No tasks yet"}>
              {debounced || status
                ? "Try other words or another status."
                : "Tasks from scripts, schedules and your questions are kept here with every step."}
            </Empty>
          ) : (
            <Panel className="flex flex-col py-2 sm:py-2">
              {list.map((t) => (
                <TaskRow
                  key={t.id}
                  task={t}
                  deviceName={t.device ? names[t.device] : undefined}
                  onOpen={() => open(t.id)}
                />
              ))}
            </Panel>
          )
        }
      </QueryView>
      {tasks.hasNextPage && (
        <Button
          variant="outline"
          className={`${tap} self-start`}
          disabled={tasks.isFetchingNextPage}
          onClick={() => void tasks.fetchNextPage()}
        >
          {tasks.isFetchingNextPage ? "Loading…" : "Load more"}
        </Button>
      )}
    </div>
  )
}

function storedChat(): string[] {
  try {
    const v: unknown = JSON.parse(globalThis.sessionStorage?.getItem(CHAT_KEY) ?? "[]")
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string").slice(-50) : []
  } catch {
    return []
  }
}

function AskTab({
  open,
  chat,
  dispatch,
}: {
  open: (id: string) => void
  chat: Chat
  dispatch: (action: ChatAction) => void
}) {
  const status = useAgentStatus().data
  const ask = useAskAgent()
  const { list } = useDeviceNames()
  const [device, setDevice] = useState<string | undefined>()
  useEffect(() => {
    let alive = true
    for (const id of storedChat()) {
      api.agentTask(id).then(
        (d) => {
          if (!alive) return
          dispatch({ type: "sent", task: d.task })
          dispatch({ type: "seed", detail: d })
        },
        () => undefined,
      )
    }
    return () => {
      alive = false
    }
  }, [dispatch])
  useEffect(() => {
    globalThis.sessionStorage?.setItem(CHAT_KEY, JSON.stringify(chat.order))
  }, [chat.order])
  const turns: ChatTurn[] = chat.order.flatMap((id) => {
    const task = chat.tasks[id]
    return task ? [{ task, events: chat.events[id] ?? [] }] : []
  })
  const disabledReason =
    status && !status.settings.enabled ? "The built-in agent is off. Switch it on in Settings → AI." : undefined
  return (
    <AgentChat
      turns={turns}
      devices={list}
      device={device}
      onDevice={setDevice}
      sending={ask.isPending}
      busy={chatBusy(chat)}
      error={ask.error ? errorMessage(ask.error) : undefined}
      disabledReason={disabledReason}
      onOpen={open}
      onClear={() => dispatch({ type: "clear" })}
      onSend={(prompt) =>
        ask.mutate(
          { prompt, device, followUp: followUpId(chat) },
          {
            onSuccess: (task) => {
              dispatch({ type: "sent", task })
              api.agentTask(task.id).then(
                (detail) => dispatch({ type: "seed", detail }),
                () => undefined,
              )
            },
          },
        )
      }
    />
  )
}

export function AgentPage({ tab = "live" }: { tab?: AgentTab }) {
  const navigate = useNavigate()
  const open = (taskId: string) => void navigate({ to: "/agent/tasks/$taskId", params: { taskId } })
  const [live, liveDispatch] = useReducer(applyUpdate, emptyLive)
  const [chat, chatDispatch] = useReducer(chatReducer, emptyChat)
  useAgentStream((update) => {
    liveDispatch(update)
    chatDispatch({ type: "update", update })
  })
  return (
    <>
      <PageHeader
        title="Built-in agent"
        subtitle="Everything the agent on this server does: what it was asked, each tool call, the hosts it reached."
      />
      <Tabs value={tab} onValueChange={(v) => void navigate({ to: "/agent", search: validateAgentSearch({ tab: v }) })}>
        <TabsList aria-label="Agent" className="flex h-auto w-full flex-wrap justify-start sm:w-fit">
          <TabsTrigger value="live" className="min-h-9 flex-none px-3">
            Live
          </TabsTrigger>
          <TabsTrigger value="history" className="min-h-9 flex-none px-3">
            History
          </TabsTrigger>
          <TabsTrigger value="ask" className="min-h-9 flex-none px-3">
            Ask
          </TabsTrigger>
        </TabsList>
        <TabsContent value="live" className="pt-4">
          <LiveTab open={open} live={live} />
        </TabsContent>
        <TabsContent value="history" className="pt-4">
          <HistoryTab open={open} />
        </TabsContent>
        <TabsContent value="ask" className="pt-4">
          <AskTab open={open} chat={chat} dispatch={chatDispatch} />
        </TabsContent>
      </Tabs>
    </>
  )
}

export function AgentTaskPage({ taskId }: { taskId: string }) {
  const detail = useAgentTask(taskId)
  const cancel = useCancelAgentTask()
  const status = useAgentStatus().data
  const put = usePutAgent()
  const [lastHost, setLastHost] = useState<string>()
  const { names } = useDeviceNames()
  const [live, dispatch] = useReducer(applyUpdate, emptyLive)
  useAgentStream(dispatch, { task: taskId, after: detail.data ? lastSeq(detail.data.events) : undefined })
  const merged = withLive(detail.data, live, taskId)
  const allow = (host: string) => {
    if (!status) return
    setLastHost(host)
    put.mutate(withHost(status.settings, host), { onSuccess: () => toast.success(`${host} allowed`) })
  }
  return (
    <>
      <PageHeader
        breadcrumb={
          <Link
            to="/agent"
            search={{ tab: "history" }}
            className="inline-flex min-h-11 items-center gap-1 self-start text-[15px] no-underline"
          >
            <ChevronLeftIcon className="size-4" {...icon} />
            Built-in agent
          </Link>
        }
        title={merged?.task.title || "Agent task"}
      />
      {put.error &&
        (needsRecentSignIn(put.error) ? (
          <ConfirmItsYou purpose="let the agent reach a new host" onConfirmed={() => lastHost && allow(lastHost)} />
        ) : (
          <Muted role="alert" className="text-danger">
            {errorMessage(put.error)}
          </Muted>
        ))}
      <QueryView query={detail}>
        {() =>
          merged ? (
            <TaskDetailView
              task={merged.task}
              events={merged.events}
              deviceName={merged.task.device ? names[merged.task.device] : undefined}
              onCancel={() => cancel.mutate(taskId)}
              canceling={cancel.isPending}
              cancelError={cancel.error ? errorMessage(cancel.error) : undefined}
              onAllowHost={status ? allow : undefined}
            />
          ) : null
        }
      </QueryView>
    </>
  )
}
