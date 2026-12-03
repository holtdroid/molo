import { Link } from "@tanstack/react-router"
import { EllipsisIcon, XIcon } from "lucide-react"
import { useEffect, useEffectEvent, useState } from "react"
import type { ReminderAction } from "@/api/types"
import { useAuth, useIntegrations, useReminder, useReminderAction } from "@/api/queries"
import { icon, tap } from "@/components/kit"
import { Molo } from "@/components/molo"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { decideReminder, type ReminderBusy, type ReminderCard, type ReminderPage } from "@/lib/support-card"
import { cn } from "@/lib/utils"

export function SupportCardView({
  card,
  onAction,
  className,
}: {
  card: ReminderCard
  onAction: (action: ReminderAction) => void
  className?: string
}) {
  const { variant } = card
  return (
    <aside
      aria-label="Support Molo"
      className={cn("relative flex gap-4 rounded-2xl border border-border bg-card p-5 pr-24", className)}
    >
      <Molo pose={variant.pose} size={72} />
      <div className="flex min-w-0 flex-col gap-2">
        <h3 className="m-0 text-lg font-semibold">{variant.title}</h3>
        <p className="m-0 max-w-[52ch] text-[15px] text-muted-foreground">{card.text}</p>
        <div className="mt-1 flex flex-wrap gap-2">
          <Button asChild className={tap}>
            <Link to="/support" search={{ from: variant.id }} onClick={() => onAction("primary")}>
              {variant.primary}
            </Link>
          </Button>
          <Button variant="outline" className={tap} onClick={() => onAction("not-now")}>
            Not now
          </Button>
        </div>
      </div>
      <div className="absolute top-3 right-3 flex gap-1">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-11 rounded-xl" aria-label="More reminder options">
              <EllipsisIcon className="size-5" {...icon} />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => onAction("snooze")}>Remind me in 3 months</DropdownMenuItem>
            <DropdownMenuItem onSelect={() => onAction("never")}>Don't show again</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button
          variant="ghost"
          size="icon"
          className="size-11 rounded-xl"
          aria-label="Dismiss reminder"
          onClick={() => onAction("close")}
        >
          <XIcon className="size-5" {...icon} />
        </Button>
      </div>
    </aside>
  )
}

export function SupportCardSlot({
  page,
  busy,
  className,
}: {
  page: ReminderPage
  busy: ReminderBusy
  className?: string
}) {
  const reminder = useReminder().data
  const integrations = useIntegrations().data
  const signedIn = useAuth().data?.signedIn === true
  const action = useReminderAction()
  const [card, setCard] = useState<ReminderCard | "dismissed" | null>(null)

  if (card === null && reminder && integrations && signedIn) {
    const decision = decideReminder({
      now: reminder.now,
      firstRunAt: reminder.firstRunAt,
      role: "admin",
      integrations: integrations.enabled ? "on" : "off",
      achievements: integrations.achievements,
      support: reminder.support,
      page,
      busy,
      milestones: reminder.milestones,
      memory: reminder.memory,
    })
    if (decision.show) setCard({ variant: decision.variant, milestone: decision.milestone, text: decision.text })
  }

  const shownId = card !== null && card !== "dismissed" ? card.variant.id : undefined
  const markShown = useEffectEvent((variant: number) => action.mutate({ action: "shown", variant }))
  useEffect(() => {
    if (shownId !== undefined) markShown(shownId)
  }, [shownId])

  if (card === null || card === "dismissed") return null
  return (
    <SupportCardView
      card={card}
      className={className}
      onAction={(a) => {
        action.mutate({ action: a, variant: card.variant.id })
        if (a !== "primary") setCard("dismissed")
      }}
    />
  )
}
