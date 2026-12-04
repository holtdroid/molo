import { Link } from "@tanstack/react-router"
import { BellOffIcon, CheckCheckIcon, PlayIcon, Trash2Icon } from "lucide-react"
import type { AgentAction, AgentNotification } from "@/api/types"
import { useAgentInbox, useAgentInboxAction, useInbox, useRunScript } from "@/api/queries"
import { icon, Muted, PageHeader, Panel, Pill, QueryView, tap } from "@/components/kit"
import { SupportCardSlot } from "@/components/support-card"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { actionLabel, actionTarget, levelTone, unreadIds } from "@/lib/agents"
import { errorMessage } from "@/lib/errors"
import { formatDateTime } from "@/lib/format"
import { idle } from "@/lib/support-card"
import { cn } from "@/lib/utils"

function ActionButton({ action }: { action: AgentAction }) {
  const run = useRunScript()
  const target = actionTarget(action)
  const label = actionLabel(action)
  if (target.kind === "link") {
    return (
      <Button asChild variant="outline" className={tap}>
        <Link to={target.to} params={target.params}>
          {label}
        </Link>
      </Button>
    )
  }
  if (target.kind === "run") {
    return (
      <>
        <Button
          variant="outline"
          className={tap}
          disabled={run.isPending || run.isSuccess}
          onClick={() => run.mutate({ slug: target.slug })}
        >
          <PlayIcon {...icon} />
          {run.isSuccess ? "Queued" : label}
        </Button>
        {run.error && (
          <Muted role="alert" className="text-danger">
            {errorMessage(run.error)}
          </Muted>
        )}
      </>
    )
  }
  return (
    <Button variant="outline" className={tap} disabled>
      {label}
    </Button>
  )
}

function AgentItem({ n, muted }: { n: AgentNotification; muted: boolean }) {
  const act = useAgentInboxAction()
  const unread = !n.readAt
  return (
    <li className={cn("flex gap-4 rounded-2xl border bg-card p-4", unread ? "border-agent/50" : "border-border")}>
      <span
        aria-label={unread ? "Unread" : undefined}
        role={unread ? "img" : undefined}
        className={cn("mt-2 size-2 flex-none rounded-full", unread ? "bg-agent" : "bg-transparent")}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="flex flex-wrap items-baseline justify-between gap-3 text-[13px] text-muted-foreground">
          <span className="flex items-center gap-2">
            <Pill tone="agent">{n.senderKind === "script" ? "Script" : "Agent"}</Pill>
            {n.sender}
            {n.level !== "info" && <Pill tone={levelTone[n.level]}>{n.level}</Pill>}
          </span>
          <span className="font-mono">{formatDateTime(n.createdAt)}</span>
        </div>
        <span className="font-semibold">{n.title}</span>
        {n.body && <p className="m-0 text-[15px] whitespace-pre-wrap text-muted-foreground">{n.body}</p>}
        <div className="flex flex-wrap gap-2">
          {n.actions.map((a) => (
            <ActionButton key={`${a.kind}:${a.ref}`} action={a} />
          ))}
          {unread && (
            <Button variant="ghost" className={tap} onClick={() => act.mutate({ action: "read", ids: [n.id] })}>
              <CheckCheckIcon {...icon} />
              Mark read
            </Button>
          )}
          <Button variant="ghost" className={tap} onClick={() => act.mutate({ action: "clear", ids: [n.id] })}>
            <Trash2Icon {...icon} />
            Clear
          </Button>
          {!muted && (
            <Button variant="ghost" className={tap} onClick={() => act.mutate({ action: "mute", sender: n.sender })}>
              <BellOffIcon {...icon} />
              Mute {n.senderKind === "script" ? "script" : "agent"}
            </Button>
          )}
        </div>
        {act.error && (
          <Muted role="alert" className="text-danger">
            {errorMessage(act.error)}
          </Muted>
        )}
      </div>
    </li>
  )
}

function AgentsTab() {
  const inbox = useAgentInbox()
  const act = useAgentInboxAction()
  return (
    <QueryView query={inbox}>
      {(data) => (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Muted>Messages that agents and their scripts send you. Secrets are masked; links are removed.</Muted>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="outline"
                className={tap}
                disabled={unreadIds(data.notifications).length === 0 || act.isPending}
                onClick={() => act.mutate({ action: "read" })}
              >
                <CheckCheckIcon {...icon} />
                Mark all read
              </Button>
              <Button
                variant="ghost"
                className={tap}
                disabled={data.notifications.length === 0 || act.isPending}
                onClick={() => act.mutate({ action: "clear" })}
              >
                <Trash2Icon {...icon} />
                Clear all
              </Button>
            </div>
          </div>
          {data.muted.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 text-[13px] text-muted-foreground">
              Muted:
              {data.muted.map((sender) => (
                <Button
                  key={sender}
                  variant="outline"
                  className="h-9 rounded-lg"
                  onClick={() => act.mutate({ action: "unmute", sender })}
                >
                  Unmute {sender}
                </Button>
              ))}
            </div>
          )}
          {data.notifications.length === 0 ? (
            <Panel className="text-[15px] text-muted-foreground">
              No messages from agents. They send them with molo_studio notify or notify() in a script.
            </Panel>
          ) : (
            <ul aria-label="Agent notifications" className="m-0 flex list-none flex-col gap-2 p-0">
              {data.notifications.map((n) => (
                <AgentItem key={n.id} n={n} muted={data.muted.includes(n.sender)} />
              ))}
            </ul>
          )}
        </div>
      )}
    </QueryView>
  )
}

function DevicesTab() {
  const inbox = useInbox()
  return (
    <QueryView query={inbox}>
      {(items) =>
        items.length === 0 ? (
          <Panel className="text-[15px] text-muted-foreground">Nothing here yet.</Panel>
        ) : (
          <ul aria-label="Notifications" className="m-0 flex list-none flex-col gap-2 p-0">
            {items.map((n) => (
              <li
                key={n.id}
                className={cn(
                  "flex gap-4 rounded-2xl border bg-card p-4",
                  n.unread ? "border-primary/40" : "border-border",
                )}
              >
                <span
                  aria-label={n.unread ? "Unread" : undefined}
                  role={n.unread ? "img" : undefined}
                  className={cn("mt-2 size-2 flex-none rounded-full", n.unread ? "bg-primary" : "bg-transparent")}
                />
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <div className="flex items-baseline justify-between gap-3 text-[13px] text-muted-foreground">
                    <span>
                      {n.app} · {n.device}
                    </span>
                    <span className="font-mono">{n.at}</span>
                  </div>
                  <span className="font-semibold">{n.title}</span>
                  <span className="text-[15px] text-muted-foreground">{n.body}</span>
                </div>
              </li>
            ))}
          </ul>
        )
      }
    </QueryView>
  )
}

export function InboxPage() {
  const inbox = useInbox()
  const agents = useAgentInbox()
  const deviceUnread = inbox.data?.filter((n) => n.unread).length ?? 0
  const agentUnread = agents.data?.unread ?? 0
  const unread = deviceUnread + agentUnread
  return (
    <>
      <PageHeader
        title="Inbox"
        subtitle={unread > 0 ? `${unread} unread` : "Notifications from your devices and agents"}
      />
      <SupportCardSlot page="inbox" busy={{ ...idle, error: inbox.isError }} />
      <Tabs defaultValue="agents">
        <TabsList aria-label="Inbox" className="flex h-auto w-full flex-wrap justify-start">
          <TabsTrigger value="agents" className="min-h-9 flex-none px-3">
            Agents{agentUnread > 0 ? ` (${agentUnread})` : ""}
          </TabsTrigger>
          <TabsTrigger value="devices" className="min-h-9 flex-none px-3">
            Devices{deviceUnread > 0 ? ` (${deviceUnread})` : ""}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="agents" className="pt-4">
          <AgentsTab />
        </TabsContent>
        <TabsContent value="devices" className="pt-4">
          <DevicesTab />
        </TabsContent>
      </Tabs>
    </>
  )
}
