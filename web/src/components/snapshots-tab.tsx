import { CameraIcon, DownloadIcon, History, Trash2Icon, UploadIcon } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { api } from "@/api"
import type { Device, DeviceSnapshot } from "@/api/types"
import {
  useCheckSnapshotExport,
  useCreateSnapshot,
  useDeleteSnapshot,
  useImportSnapshot,
  useRestoreSnapshot,
} from "@/api/queries"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Progress } from "@/components/ui/progress"
import { errorMessage } from "@/lib/errors"
import { busyNote, needsSleep, snapshotArchiveAccept, snapshotMeta, snapshotName, startDownload } from "@/lib/snapshots"
import { cn } from "@/lib/utils"

type Ask = { kind: "take" } | { kind: "restore" | "delete"; snapshot: DeviceSnapshot }

function Confirm({
  title,
  danger,
  pending,
  action,
  onConfirm,
  onCancel,
  children,
}: {
  title: string
  danger?: boolean
  pending: boolean
  action: string
  onConfirm: () => void
  onCancel: () => void
  children: ReactNode
}) {
  const titleId = useId()
  return (
    <div
      role="alertdialog"
      aria-labelledby={titleId}
      className={cn("flex flex-col gap-2 rounded-xl p-3.5", danger ? "bg-danger-soft" : "bg-surface-2")}
    >
      <span id={titleId} className={cn("font-semibold", danger && "text-danger")}>
        {title}
      </span>
      <Muted className="text-[15px] text-foreground">{children}</Muted>
      <div className="flex flex-wrap gap-2">
        <Button variant={danger ? "destructive" : "default"} className={tap} disabled={pending} onClick={onConfirm}>
          {action}
        </Button>
        <Button variant="outline" className={tap} disabled={pending} onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  )
}

function UploadSnapshot({ device, disabled }: { device: Device; disabled: boolean }) {
  const upload = useImportSnapshot(device.id)
  const inputId = useId()
  const [progress, setProgress] = useState(0)
  const start = (file: File | undefined) => {
    if (!file || upload.isPending) return
    setProgress(0)
    upload.mutate({ file, label: "", onProgress: setProgress })
  }
  const percent = Math.round(progress * 100)
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button asChild variant="outline" className={tap}>
          <label
            htmlFor={inputId}
            className={cn("cursor-pointer", (disabled || upload.isPending) && "pointer-events-none opacity-50")}
          >
            <UploadIcon {...icon} />
            Upload snapshot
          </label>
        </Button>
        <Muted className="text-[13px]">A .tar.zst downloaded from Molo becomes a new snapshot of this device.</Muted>
        <input
          id={inputId}
          type="file"
          accept={snapshotArchiveAccept}
          className="sr-only"
          disabled={disabled || upload.isPending}
          onChange={(e) => {
            start(e.target.files?.[0])
            e.target.value = ""
          }}
        />
      </div>
      {upload.isPending && (
        <div className="flex flex-col gap-1.5" role="status">
          <Progress value={percent} aria-label="Upload progress" />
          <Muted>{percent < 100 ? `Uploading ${percent}%` : "Unpacking on the server…"}</Muted>
        </div>
      )}
      {upload.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(upload.error)}
        </Muted>
      )}
      {upload.isSuccess && (
        <Muted role="status" className="text-ok">
          Uploaded {snapshotName(upload.data)}.
        </Muted>
      )}
    </div>
  )
}

export function SnapshotsTab({ device }: { device: Device }) {
  const create = useCreateSnapshot(device.id)
  const restore = useRestoreSnapshot(device.id)
  const remove = useDeleteSnapshot(device.id)
  const check = useCheckSnapshotExport(device.id)
  const download = (snapshot: string) =>
    check.mutate(snapshot, { onSuccess: () => startDownload(api.snapshotExportUrl(device.id, snapshot)) })
  const [label, setLabel] = useState("")
  const [ask, setAsk] = useState<Ask | null>(null)
  const labelId = useId()
  const sleep = needsSleep(device)
  const busy = device.busy ?? (create.isPending ? "snapshot" : restore.isPending ? "restore" : undefined)
  const pending = busy !== undefined || remove.isPending
  const take = (withSleep: boolean) =>
    create.mutate(
      { label, sleep: withSleep },
      {
        onSuccess: () => {
          setLabel("")
          setAsk(null)
        },
      },
    )
  const confirm = () => {
    if (!ask) return
    if (ask.kind === "take") take(true)
    else if (ask.kind === "restore")
      restore.mutate({ snapshot: ask.snapshot.id, sleep }, { onSuccess: () => setAsk(null) })
    else remove.mutate(ask.snapshot.id, { onSuccess: () => setAsk(null) })
  }
  const cancel = () => {
    setAsk(null)
    create.reset()
    restore.reset()
    remove.reset()
  }
  const askError = ask?.kind === "restore" ? restore.error : ask?.kind === "delete" ? remove.error : null
  const createError = create.error
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h3 className="m-0 text-[17px] font-semibold">Snapshots</h3>
        <Muted>
          A snapshot copies this device&apos;s data on the server so you can roll back to it later. The device has to
          sleep while the copy runs, which can take a few minutes. Download a snapshot to keep it off the server or move
          it to another device.
        </Muted>
      </div>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (sleep) setAsk({ kind: "take" })
          else take(false)
        }}
      >
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <Label htmlFor={labelId}>Label (optional)</Label>
          <Input
            id={labelId}
            value={label}
            maxLength={64}
            placeholder="Before the update"
            onChange={(e) => setLabel(e.target.value)}
            className="h-11 rounded-xl"
          />
        </div>
        <Button type="submit" className={tap} disabled={pending}>
          <CameraIcon {...icon} />
          Take snapshot
        </Button>
      </form>
      <UploadSnapshot device={device} disabled={pending} />
      {busyNote(busy) && (
        <Muted role="status" className="text-[15px]">
          {busyNote(busy)}
        </Muted>
      )}
      {createError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(createError)}
        </Muted>
      )}
      {ask?.kind === "take" && (
        <Confirm
          title={`Put ${device.name} to sleep?`}
          action="Sleep and take snapshot"
          pending={pending}
          onConfirm={confirm}
          onCancel={cancel}
        >
          A snapshot needs the device asleep. It stays asleep afterwards; wake it when the copy is done.
        </Confirm>
      )}
      {device.snapshots.length === 0 ? (
        <Muted className="text-[15px]">No snapshots yet.</Muted>
      ) : (
        <ul className="m-0 flex list-none flex-col p-0">
          {device.snapshots.toReversed().map((s) => (
            <li key={s.id} className="flex flex-col gap-2 border-b border-border py-3 last:border-b-0">
              <div className="flex items-center gap-3">
                <div className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate font-semibold">{snapshotName(s)}</span>
                  <span className="text-[13px] text-muted-foreground">{snapshotMeta(s)}</span>
                </div>
                <div className="flex flex-none gap-1">
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11 rounded-xl"
                    aria-label={`Download ${snapshotName(s)}`}
                    disabled={pending || check.isPending}
                    onClick={() => download(s.id)}
                  >
                    <DownloadIcon className="size-5" {...icon} />
                  </Button>
                  <Button
                    variant="outline"
                    className={tap}
                    disabled={pending}
                    onClick={() => setAsk({ kind: "restore", snapshot: s })}
                  >
                    <History {...icon} />
                    Restore
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11 rounded-xl text-danger"
                    aria-label={`Delete ${snapshotName(s)}`}
                    disabled={pending}
                    onClick={() => setAsk({ kind: "delete", snapshot: s })}
                  >
                    <Trash2Icon className="size-5" {...icon} />
                  </Button>
                </div>
              </div>
              {check.isError &&
                check.variables === s.id &&
                (needsRecentSignIn(check.error) ? (
                  <ConfirmItsYou purpose="download a snapshot" onConfirmed={() => download(s.id)} />
                ) : (
                  <Muted role="alert" className="text-danger">
                    {errorMessage(check.error)}
                  </Muted>
                ))}
              {ask?.kind === "restore" && ask.snapshot.id === s.id && (
                <Confirm
                  title={`Restore ${snapshotName(s)}?`}
                  danger
                  action={sleep ? "Sleep and restore" : "Restore"}
                  pending={pending}
                  onConfirm={confirm}
                  onCancel={cancel}
                >
                  The device&apos;s current data is replaced by this snapshot&apos;s: apps, files and settings changed
                  since it was taken are lost unless you take a snapshot first.
                  {sleep ? " The device goes to sleep first and stays asleep." : ""}
                </Confirm>
              )}
              {ask?.kind === "delete" && ask.snapshot.id === s.id && (
                <Confirm
                  title={`Delete ${snapshotName(s)}?`}
                  danger
                  action="Delete"
                  pending={pending}
                  onConfirm={confirm}
                  onCancel={cancel}
                >
                  The copy is removed from the server. This can&apos;t be undone.
                </Confirm>
              )}
            </li>
          ))}
        </ul>
      )}
      {askError &&
        (needsRecentSignIn(askError) ? (
          <ConfirmItsYou
            purpose={ask?.kind === "restore" ? "restore a snapshot" : "delete a snapshot"}
            onConfirmed={confirm}
          />
        ) : (
          <Muted role="alert" className="text-danger">
            {errorMessage(askError)}
          </Muted>
        ))}
    </div>
  )
}
