import { PlayIcon, SquareIcon, Trash2Icon, UploadIcon } from "lucide-react"
import { useId, useState, type DragEvent } from "react"
import type { Device, DeviceApp, InstalledApp } from "@/api/types"
import { useAppAction, useApps, useInstallApp } from "@/api/queries"
import { icon, Mono, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { isAwake } from "@/lib/device"
import { errorMessage } from "@/lib/errors"
import { cn } from "@/lib/utils"

function InstallZone({ device, onInstalled }: { device: Device; onInstalled: (app: InstalledApp) => void }) {
  const install = useInstallApp(device.id)
  const inputId = useId()
  const [progress, setProgress] = useState(0)
  const [over, setOver] = useState(false)
  const start = (file: File | undefined) => {
    if (!file || install.isPending) return
    setProgress(0)
    install.mutate({ file, onProgress: setProgress }, { onSuccess: onInstalled })
  }
  const drop = (e: DragEvent<HTMLLabelElement>) => {
    e.preventDefault()
    setOver(false)
    start(e.dataTransfer.files[0])
  }
  const percent = Math.round(progress * 100)
  return (
    <div className="flex flex-col gap-2">
      <label
        htmlFor={inputId}
        onDragOver={(e) => {
          e.preventDefault()
          setOver(true)
        }}
        onDragLeave={() => setOver(false)}
        onDrop={drop}
        className={cn(
          "flex min-h-28 cursor-pointer flex-col items-center justify-center gap-1.5 rounded-2xl border-2 border-dashed border-border px-4 py-5 text-center",
          over && "border-primary bg-primary-soft",
          install.isPending && "cursor-default",
        )}
      >
        <UploadIcon className="size-6 text-muted-foreground" {...icon} />
        <span className="text-[15px] font-semibold">
          {install.isPending ? "Installing…" : "Drop a build here or choose a file"}
        </span>
        <span className="text-[13px] text-muted-foreground">It installs over the same app and keeps its data.</span>
        <input
          id={inputId}
          type="file"
          className="sr-only"
          disabled={install.isPending}
          onChange={(e) => {
            start(e.target.files?.[0])
            e.target.value = ""
          }}
        />
      </label>
      {install.isPending && (
        <div className="flex flex-col gap-1.5" role="status">
          <Progress value={percent} aria-label="Upload progress" />
          <Muted>{percent < 100 ? `Uploading ${percent}%` : "Installing on the device…"}</Muted>
        </div>
      )}
      {install.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(install.error)}
        </Muted>
      )}
      {install.isSuccess && (
        <Muted role="status" className="text-ok">
          Installed {install.data.label || install.data.package}
          {install.data.versionName ? ` ${install.data.versionName}` : ""}.
        </Muted>
      )}
    </div>
  )
}

function RemoveConfirm({
  name,
  pending,
  onRemove,
  onCancel,
}: {
  name: string
  pending: boolean
  onRemove: () => void
  onCancel: () => void
}) {
  const titleId = useId()
  return (
    <div role="alertdialog" aria-labelledby={titleId} className="flex flex-col gap-2 rounded-xl bg-danger-soft p-3.5">
      <span id={titleId} className="font-semibold text-danger">
        Remove {name}?
      </span>
      <Muted className="text-[15px] text-foreground">Its data on this device goes away with it.</Muted>
      <div className="flex gap-2">
        <Button variant="destructive" className={tap} disabled={pending} onClick={onRemove}>
          {pending ? "Removing…" : "Remove"}
        </Button>
        <Button variant="outline" className={tap} disabled={pending} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  )
}

function AppRow({ device, app, known }: { device: Device; app: DeviceApp; known?: InstalledApp }) {
  const action = useAppAction(device.id)
  const [confirming, setConfirming] = useState(false)
  const name = known?.label || app.package
  const busy = action.isPending
  return (
    <li className="flex flex-col gap-2 border-b border-border py-3 last:border-b-0">
      <div className="flex items-center gap-3">
        {known?.icon ? (
          <img src={`data:image/png;base64,${known.icon}`} alt="" className="size-10 rounded-xl" />
        ) : (
          <span aria-hidden="true" className="size-10 flex-none rounded-xl bg-surface-2" />
        )}
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-semibold">{name}</span>
          <Mono className="truncate text-[13px] text-muted-foreground">
            {app.package}
            {app.versionCode ? ` · ${app.versionCode}` : ""}
          </Mono>
        </div>
        <div className="flex flex-none gap-1">
          <Button
            variant="ghost"
            size="icon"
            className="size-11 rounded-xl"
            aria-label={`Open ${name}`}
            disabled={busy}
            onClick={() => action.mutate({ pkg: app.package, action: "launch" })}
          >
            <PlayIcon className="size-5" {...icon} />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-11 rounded-xl"
            aria-label={`Stop ${name}`}
            disabled={busy}
            onClick={() => action.mutate({ pkg: app.package, action: "stop" })}
          >
            <SquareIcon className="size-5" {...icon} />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="size-11 rounded-xl text-danger"
            aria-label={`Remove ${name}`}
            disabled={busy}
            onClick={() => setConfirming(true)}
          >
            <Trash2Icon className="size-5" {...icon} />
          </Button>
        </div>
      </div>
      {action.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(action.error)}
        </Muted>
      )}
      {confirming && (
        <RemoveConfirm
          name={name}
          pending={busy}
          onCancel={() => setConfirming(false)}
          onRemove={() =>
            action.mutate({ pkg: app.package, action: "uninstall" }, { onSettled: () => setConfirming(false) })
          }
        />
      )}
    </li>
  )
}

export function AppsTab({ device }: { device: Device }) {
  const running = device.state === "running"
  const apps = useApps(device.id, running)
  const [known, setKnown] = useState<Record<string, InstalledApp>>({})
  if (!isAwake(device.state)) {
    return <Muted className="text-[15px]">Wake the device to install and manage its apps.</Muted>
  }
  return (
    <div className="flex flex-col gap-4">
      <InstallZone device={device} onInstalled={(app) => setKnown((k) => ({ ...k, [app.package]: app }))} />
      <div className="flex flex-col gap-1">
        <h3 className="m-0 text-[17px] font-semibold">Installed apps</h3>
        {!running || apps.isPending ? (
          <Muted>Loading…</Muted>
        ) : apps.isError ? (
          <Muted role="alert" className="text-danger">
            {errorMessage(apps.error)}
          </Muted>
        ) : apps.data.length === 0 ? (
          <Muted className="text-[15px]">
            Nothing installed yet. Apps that come with the device aren&apos;t listed.
          </Muted>
        ) : (
          <ul className="m-0 list-none p-0">
            {apps.data.map((a) => (
              <AppRow key={a.package} device={device} app={a} known={known[a.package]} />
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}
