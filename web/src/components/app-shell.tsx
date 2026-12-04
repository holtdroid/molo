import { Link, useMatchRoute, useRouterState } from "@tanstack/react-router"
import {
  ActivityIcon,
  CalendarClockIcon,
  CodeXmlIcon,
  DatabaseIcon,
  HeartIcon,
  InboxIcon,
  ListTodoIcon,
  LogOutIcon,
  ServerIcon,
  SlidersHorizontalIcon,
  SmartphoneIcon,
  TabletIcon,
  TrophyIcon,
  WalletCardsIcon,
  type LucideIcon,
} from "lucide-react"
import type { ReactNode } from "react"
import { icon } from "@/components/kit"
import { Indicator, IndicatorGroup, Pop, RouteTransition, Tick, routeKey } from "@/components/motion"
import { Wordmark } from "@/components/molo"
import { ThemeCycleButton, useThemeChoice } from "@/components/theme-switch"
import {
  useAchievements,
  useAgentInbox,
  useDevices,
  useInbox,
  useIntegrations,
  useSchedules,
  useServer,
  useSignOut,
} from "@/api/queries"
import { waitingForApproval } from "@/lib/agents"
import { agentRunning, isAwake, stateView } from "@/lib/device"
import { cn } from "@/lib/utils"

type NavTo =
  | "/devices"
  | "/tasks"
  | "/skills"
  | "/wallet"
  | "/schedules"
  | "/activity"
  | "/inbox"
  | "/storage"
  | "/settings"
  | "/achievements"
  | "/support"

const item =
  "flex min-h-11 items-center gap-3 rounded-xl px-3 font-medium text-foreground no-underline hover:bg-surface-2 hover:text-foreground relative isolate data-[status=active]:font-semibold data-[status=active]:hover:bg-transparent data-[status=active]:text-primary"

function NavItem({
  to,
  label,
  Icon,
  trailing,
  dim = false,
}: {
  to: NavTo
  label: string
  Icon: LucideIcon
  trailing?: ReactNode
  dim?: boolean
}) {
  return (
    <Link to={to} className={cn(item, dim && "text-muted-foreground")}>
      {({ isActive }) => (
        <>
          {isActive && <Indicator id="nav" className="rounded-xl bg-primary-soft" />}
          <Icon className="size-5" {...icon} />
          <span className="min-w-0 flex-1 truncate">{label}</span>
          {trailing}
        </>
      )}
    </Link>
  )
}

function Count({ value, tone = "ink" }: { value: number; tone?: "ink" | "soft" }) {
  return (
    <Pop show={value > 0}>
      <span
        className={cn(
          "min-w-[22px] rounded-full px-[7px] py-0.5 text-center text-[13px] font-semibold",
          tone === "ink" ? "bg-foreground text-background" : "bg-surface-2 text-muted-foreground",
        )}
      >
        <Tick value={value} />
      </span>
    </Pop>
  )
}

function DeviceLinks() {
  const devices = useDevices().data ?? []
  return (
    <div className="ml-5 flex flex-col gap-0.5 border-l border-border pl-2">
      {devices.map((d) => {
        const Icon = d.form === "tablet" ? TabletIcon : SmartphoneIcon
        return (
          <Link
            key={d.id}
            to="/devices/$deviceId"
            params={{ deviceId: d.id }}
            className={cn(item, "min-h-10 text-[15px]")}
          >
            {({ isActive }) => (
              <>
                {isActive && <Indicator id="nav-device" className="rounded-xl bg-primary-soft" />}
                <Icon className="size-[18px]" {...icon} />
                <span className="min-w-0 flex-1 truncate" title={d.name}>
                  {d.name}
                </span>
                {isAwake(d.state) ? (
                  <Count value={d.unread ?? 0} />
                ) : (
                  <span className="text-[13px] font-normal text-muted-foreground">{stateView[d.state].label}</span>
                )}
              </>
            )}
          </Link>
        )
      })}
    </div>
  )
}

export function AppShell({ children }: { children: ReactNode }) {
  const matchRoute = useMatchRoute()
  const server = useServer().data
  const devices = useDevices().data ?? []
  const inbox = useInbox().data ?? []
  const agentUnread = useAgentInbox().data?.unread ?? 0
  const approvals = waitingForApproval(useSchedules().data ?? []).length
  const integrations = useIntegrations().data
  const achievements = useAchievements().data
  const signOut = useSignOut()
  const [theme, setTheme] = useThemeChoice()

  const agentWorking = devices.some(agentRunning)
  const unread = inbox.filter((n) => n.unread).length + agentUnread
  const achievementsOff = integrations !== undefined && !integrations.enabled
  const onDevice = Boolean(matchRoute({ to: "/devices/$deviceId" }))
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  return (
    <div className="min-h-screen bg-background text-foreground">
      <div className="mx-auto flex min-h-screen max-w-[1440px] flex-wrap items-stretch">
        <nav
          aria-label="Main"
          className={cn(
            "box-border flex flex-col gap-7 border-border px-4 py-7 max-md:w-full max-md:border-b md:max-w-[280px] md:flex-[1_1_220px] md:border-r",
            onDevice && "max-md:hidden",
          )}
        >
          <Link to="/devices" className="flex min-h-11 items-center px-3 no-underline">
            <Wordmark />
          </Link>
          <IndicatorGroup>
            <div className="flex flex-col gap-1">
              <NavItem to="/devices" label="Devices" Icon={SmartphoneIcon} />
              {onDevice && <DeviceLinks />}
              <NavItem to="/tasks" label="Tasks" Icon={ListTodoIcon} />
              <NavItem to="/skills" label="Skills" Icon={CodeXmlIcon} />
              <NavItem to="/wallet" label="Wallet" Icon={WalletCardsIcon} />
              <NavItem
                to="/schedules"
                label="Schedules"
                Icon={CalendarClockIcon}
                trailing={<Count value={approvals} />}
              />
              <NavItem
                to="/activity"
                label="Agent activity"
                Icon={ActivityIcon}
                trailing={
                  agentWorking ? (
                    <span role="img" aria-label="Agent is working" className="size-2 rounded-full bg-agent" />
                  ) : undefined
                }
              />
              <NavItem to="/inbox" label="Inbox" Icon={InboxIcon} trailing={<Count value={unread} />} />
              <NavItem to="/storage" label="Storage" Icon={DatabaseIcon} />
              <NavItem to="/settings" label="Settings" Icon={SlidersHorizontalIcon} />
            </div>
            <div className="flex flex-col gap-1">
              <NavItem
                to="/achievements"
                label="Achievements"
                Icon={TrophyIcon}
                dim={achievementsOff}
                trailing={
                  achievements?.state === "on" ? <Count value={achievements.unlocked} tone="soft" /> : undefined
                }
              />
              <NavItem to="/support" label="Support" Icon={HeartIcon} />
            </div>
          </IndicatorGroup>
          <div className="mt-auto flex items-center gap-3 rounded-2xl border border-border bg-card p-3">
            <div className="flex size-9 flex-none items-center justify-center rounded-[10px] bg-surface-2">
              <ServerIcon className="size-5" {...icon} />
            </div>
            <div className="flex min-w-0 flex-1 flex-col">
              <span className="truncate font-mono text-[13px] font-medium">{server?.name ?? "…"}</span>
              <span className="text-[13px] text-muted-foreground">Owner</span>
            </div>
            <ThemeCycleButton value={theme} onChange={setTheme} />
            <button
              type="button"
              aria-label="Sign out"
              onClick={() => signOut.mutate()}
              className="flex size-11 flex-none items-center justify-center rounded-xl text-muted-foreground hover:bg-surface-2 hover:text-foreground"
            >
              <LogOutIcon className="size-5" {...icon} />
            </button>
          </div>
        </nav>
        <main className="box-border min-w-0 flex-[999_1_560px] px-4 pt-4 pb-12 md:px-10 md:pt-8">
          <RouteTransition routeKey={routeKey(pathname)} className="flex flex-col gap-7">
            {children}
          </RouteTransition>
        </main>
      </div>
    </div>
  )
}
