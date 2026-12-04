import { Link, useMatchRoute, useRouterState } from "@tanstack/react-router"
import {
  ActivityIcon,
  BotIcon,
  CalendarClockIcon,
  CodeXmlIcon,
  DatabaseIcon,
  HeartIcon,
  InboxIcon,
  ListTodoIcon,
  LogOutIcon,
  MenuIcon,
  ServerIcon,
  SlidersHorizontalIcon,
  SmartphoneIcon,
  TabletIcon,
  TrophyIcon,
  WalletCardsIcon,
  XIcon,
  type LucideIcon,
} from "lucide-react"
import { useState, type ReactNode } from "react"
import { icon } from "@/components/kit"
import { Indicator, IndicatorGroup, Pop, RouteTransition, Tick, routeKey } from "@/components/motion"
import { Wordmark } from "@/components/molo"
import { ThemeCycleButton, useThemeChoice } from "@/components/theme-switch"
import { usePushSync } from "@/components/push-settings"
import {
  useAchievements,
  useAgentInbox,
  useAgentStatus,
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
  | "/agent"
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
  const builtin = useAgentStatus().data
  const approvals = waitingForApproval(useSchedules().data ?? []).length
  const integrations = useIntegrations().data
  const achievements = useAchievements().data
  const signOut = useSignOut()
  const [theme, setTheme] = useThemeChoice()
  usePushSync()

  const builtinWorking = Boolean(builtin?.running)
  const agentWorking = devices.some(agentRunning) || builtinWorking
  const unread = inbox.filter((n) => n.unread).length + agentUnread
  const achievementsOff = integrations !== undefined && !integrations.enabled
  const onDevice = Boolean(matchRoute({ to: "/devices/$deviceId" }))
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [menu, setMenu] = useState({ open: false, at: pathname })
  if (menu.at !== pathname) setMenu({ open: false, at: pathname })
  const attention = unread > 0 || approvals > 0 || agentWorking

  return (
    <div className="min-h-dvh bg-background text-foreground">
      <div className="mx-auto min-h-dvh max-w-[1680px] md:flex md:items-start">
        <nav
          aria-label="Main"
          className={cn(
            "box-border flex flex-col border-border max-md:border-b md:sticky md:top-0 md:h-dvh md:w-[248px] md:flex-none md:gap-5 md:overflow-y-auto md:overscroll-contain md:border-r md:px-3 md:py-5",
            onDevice && "max-md:hidden",
          )}
        >
          <div className="flex items-center justify-between gap-2 max-md:px-3 max-md:py-1.5">
            <Link to="/devices" className="flex min-h-11 items-center px-3 no-underline">
              <Wordmark />
            </Link>
            <button
              type="button"
              aria-label={menu.open ? "Close menu" : "Open menu"}
              aria-expanded={menu.open}
              aria-controls="main-nav"
              onClick={() => setMenu({ open: !menu.open, at: pathname })}
              className="relative flex size-11 items-center justify-center rounded-xl text-muted-foreground hover:bg-surface-2 hover:text-foreground md:hidden"
            >
              {menu.open ? <XIcon className="size-5" {...icon} /> : <MenuIcon className="size-5" {...icon} />}
              {attention && !menu.open && (
                <span aria-hidden className="absolute top-2.5 right-2.5 size-2 rounded-full bg-agent" />
              )}
            </button>
          </div>
          <div
            id="main-nav"
            className={cn(
              "flex flex-1 flex-col gap-5 max-md:px-3 max-md:pb-4",
              menu.open ? "max-md:animate-in max-md:fade-in max-md:slide-in-from-top-1" : "max-md:hidden",
            )}
          >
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
                <NavItem
                  to="/agent"
                  label="Built-in agent"
                  Icon={BotIcon}
                  dim={builtin !== undefined && !builtin.settings.enabled}
                  trailing={
                    builtinWorking ? (
                      <span
                        role="img"
                        aria-label="Built-in agent is working"
                        className="size-2 rounded-full bg-agent"
                      />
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
            <div className="mt-auto flex items-center gap-1 rounded-2xl border border-border bg-card py-1 pr-1 pl-3">
              <ServerIcon className="size-[18px] flex-none text-muted-foreground" {...icon} />
              <div className="ml-1.5 flex min-w-0 flex-1 flex-col">
                <span className="truncate font-mono text-[13px] font-medium" title={server?.name}>
                  {server?.name ?? "…"}
                </span>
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
          </div>
        </nav>
        <main className="box-border min-w-0 flex-1 px-4 pt-4 pb-12 md:px-8 md:pt-7 xl:px-12">
          <RouteTransition routeKey={routeKey(pathname)} className="flex flex-col gap-6">
            {children}
          </RouteTransition>
        </main>
      </div>
    </div>
  )
}
