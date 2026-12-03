import { useInbox } from "@/api/queries"
import { PageHeader, Panel, QueryView } from "@/components/kit"
import { SupportCardSlot } from "@/components/support-card"
import { idle } from "@/lib/support-card"
import { cn } from "@/lib/utils"

export function InboxPage() {
  const inbox = useInbox()
  const unread = inbox.data?.filter((n) => n.unread).length ?? 0
  return (
    <>
      <PageHeader
        title="Inbox"
        subtitle={unread > 0 ? `${unread} unread from your devices` : "Notifications from your devices"}
      />
      <SupportCardSlot page="inbox" busy={{ ...idle, error: inbox.isError }} />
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
    </>
  )
}
