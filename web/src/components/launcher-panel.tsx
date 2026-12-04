import { useState } from "react"
import { toast } from "sonner"
import { api } from "@/api"
import { useLauncher, useLauncherAction, useLauncherState, usePutLauncherLayout } from "@/api/queries"
import type { Device } from "@/api/types"
import { Muted, QueryView } from "@/components/kit"
import { LauncherEditor, LauncherHome, moveApp } from "@/components/launcher"
import { errorMessage } from "@/lib/errors"

const iconUrl = (pkg: string) => api.appIconUrl(pkg)
const failed = (e: unknown) => toast.error(errorMessage(e))

export function LauncherLayer({ device, live }: { device: Device; live: boolean }) {
  const state = useLauncherState(device.id, live)
  const home = live && state.data?.home === true
  const [hidden, setHidden] = useState(false)
  const [wasHome, setWasHome] = useState(false)
  if (home !== wasHome) {
    setWasHome(home)
    if (!home) setHidden(false)
  }
  const view = useLauncher(device.id, home)
  const action = useLauncherAction(device.id)
  const save = usePutLauncherLayout(device.id)
  if (!home || hidden) return null

  return (
    <div className="absolute inset-0 z-10">
      <LauncherHome
        groups={view.data?.groups}
        tasks={state.data?.tasks ?? []}
        loading={view.isPending}
        error={view.isError ? errorMessage(view.error) : undefined}
        busy={action.isPending || save.isPending}
        iconUrl={iconUrl}
        onOpen={(pkg) => action.mutate({ kind: "open", pkg }, { onError: failed })}
        onCloseTask={(t) => action.mutate({ kind: "close", task: t.id }, { onError: failed })}
        onMove={(pkg, section) => {
          if (view.data) save.mutate(moveApp(view.data.layout, pkg, section), { onError: failed })
        }}
        onUninstall={(app) =>
          toast(`Remove ${app.label}?`, {
            description: "Its data on this device goes away with it.",
            action: {
              label: "Remove",
              onClick: () => action.mutate({ kind: "uninstall", pkg: app.package }, { onError: failed }),
            },
          })
        }
        onHide={() => setHidden(true)}
      />
    </div>
  )
}

export function HomeScreenTab({ device }: { device: Device }) {
  const running = device.state === "running"
  const view = useLauncher(device.id, running)
  const save = usePutLauncherLayout(device.id)
  if (!running) return <Muted className="text-[15px]">Wake the device to arrange its home screen.</Muted>
  return (
    <QueryView query={view}>
      {(v) => (
        <LauncherEditor
          layout={v.layout}
          groups={v.groups}
          iconUrl={iconUrl}
          saving={save.isPending}
          error={save.isError ? errorMessage(save.error) : undefined}
          onSave={(layout) => save.mutate(layout, { onSuccess: () => toast.success("Home screen saved") })}
        />
      )}
    </QueryView>
  )
}
