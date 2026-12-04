import "./index.css"
import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createRootRoute, createRoute, createRouter, Navigate, Outlet, RouterProvider } from "@tanstack/react-router"
import { ThemeProvider } from "next-themes"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { ApiError } from "@/api"
import { keys } from "@/api/queries"
import { AppShell } from "@/components/app-shell"
import { AuthGate } from "@/components/auth-gate"
import { MotionProvider } from "@/components/motion"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { AchievementsPage } from "@/pages/achievements"
import { AgentPage, AgentTaskPage, validateAgentSearch } from "@/pages/agent"
import { ActivityPage } from "@/pages/activity"
import { DevicePage } from "@/pages/device"
import { DevicesPage } from "@/pages/devices"
import { IdentityPage } from "@/pages/identity"
import { InboxPage } from "@/pages/inbox"
import { SchedulesPage } from "@/pages/schedules"
import { LoginPage } from "@/pages/login"
import { OAuthPage } from "@/pages/oauth"
import { SettingsPage } from "@/pages/settings"
import { SetupPage } from "@/pages/setup"
import { SkillsPage } from "@/pages/skills"
import { StoragePage } from "@/pages/storage"
import { TasksPage } from "@/pages/tasks"
import { WalletPage } from "@/pages/wallet"
import { SupportPage, validateSupportSearch } from "@/pages/support"

const onUnauthorized = (error: Error) => {
  if (error instanceof ApiError && error.status === 401) void queryClient.invalidateQueries({ queryKey: keys.auth })
}

const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({ onError: onUnauthorized }),
  mutationCache: new MutationCache({ onError: onUnauthorized }),
  defaultOptions: {
    queries: {
      retry: (count, error) => !(error instanceof ApiError && error.status < 500) && count < 2,
      refetchOnWindowFocus: false,
    },
  },
})

const rootRoute = createRootRoute({ component: Outlet })

const loginRoute = createRoute({ getParentRoute: () => rootRoute, path: "/login", component: LoginPage })

const oauthRoute = createRoute({ getParentRoute: () => rootRoute, path: "/oauth/authorize", component: OAuthPage })

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/setup",
  component: () => <SetupPage kind="setup" />,
})

const recoverRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/recover",
  component: () => <SetupPage kind="recover" />,
})

const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "_app",
  component: () => (
    <AuthGate>
      <AppShell>
        <Outlet />
      </AppShell>
    </AuthGate>
  ),
})

const indexRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/",
  component: () => <Navigate to="/devices" replace />,
})

const devicesRoute = createRoute({ getParentRoute: () => appRoute, path: "/devices", component: DevicesPage })

const deviceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/devices/$deviceId",
  component: function Device() {
    return <DevicePage deviceId={deviceRoute.useParams().deviceId} />
  },
})

const skillsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/skills",
  component: () => <SkillsPage />,
})

const skillRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/skills/$skillId",
  component: function Skill() {
    return <SkillsPage skillId={skillRoute.useParams().skillId} />
  },
})

const tasksRoute = createRoute({ getParentRoute: () => appRoute, path: "/tasks", component: () => <TasksPage /> })

const taskRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/tasks/$taskId",
  component: function Task() {
    return <TasksPage taskId={taskRoute.useParams().taskId} />
  },
})

const agentRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/agent",
  validateSearch: validateAgentSearch,
  component: function Agent() {
    return <AgentPage tab={agentRoute.useSearch().tab} />
  },
})

const agentTaskRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/agent/tasks/$taskId",
  component: function AgentTask() {
    return <AgentTaskPage taskId={agentTaskRoute.useParams().taskId} />
  },
})

const schedulesRoute = createRoute({ getParentRoute: () => appRoute, path: "/schedules", component: SchedulesPage })
const activityRoute = createRoute({ getParentRoute: () => appRoute, path: "/activity", component: ActivityPage })
const walletRoute = createRoute({ getParentRoute: () => appRoute, path: "/wallet", component: WalletPage })
const inboxRoute = createRoute({ getParentRoute: () => appRoute, path: "/inbox", component: InboxPage })
const storageRoute = createRoute({ getParentRoute: () => appRoute, path: "/storage", component: StoragePage })
const settingsRoute = createRoute({ getParentRoute: () => appRoute, path: "/settings", component: SettingsPage })
const identityRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/settings/identity",
  component: IdentityPage,
})
const achievementsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/achievements",
  component: AchievementsPage,
})

const supportRoute = createRoute({
  getParentRoute: () => appRoute,
  path: "/support",
  validateSearch: validateSupportSearch,
  component: function Support() {
    return <SupportPage {...supportRoute.useSearch()} />
  },
})

const routeTree = rootRoute.addChildren([
  loginRoute,
  oauthRoute,
  setupRoute,
  recoverRoute,
  appRoute.addChildren([
    indexRoute,
    devicesRoute,
    deviceRoute,
    tasksRoute,
    taskRoute,
    skillsRoute,
    skillRoute,
    walletRoute,
    activityRoute,
    agentRoute,
    agentTaskRoute,
    inboxRoute,
    schedulesRoute,
    storageRoute,
    settingsRoute,
    identityRoute,
    achievementsRoute,
    supportRoute,
  ]),
])

const router = createRouter({ routeTree, defaultPreload: "intent" })

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router
  }
}

const root = document.getElementById("root")
if (!root) throw new Error("#root is missing")

createRoot(root).render(
  <StrictMode>
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <MotionProvider>
        <QueryClientProvider client={queryClient}>
          <TooltipProvider>
            <RouterProvider router={router} />
            <Toaster />
          </TooltipProvider>
        </QueryClientProvider>
      </MotionProvider>
    </ThemeProvider>
  </StrictMode>,
)
