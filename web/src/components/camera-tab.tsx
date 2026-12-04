import { ImageUpIcon } from "lucide-react"
import { useId, useState, type ClipboardEvent, type DragEvent } from "react"
import { toast } from "sonner"
import type { Device } from "@/api/types"
import { useCamera, useSetCamera } from "@/api/queries"
import { icon, Muted, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { cameraFileProblem, cameraSummary } from "@/lib/camera"
import { isAwake } from "@/lib/device"
import { errorMessage } from "@/lib/errors"
import { cn } from "@/lib/utils"

export function CameraTab({ device }: { device: Device }) {
  const awake = isAwake(device.state)
  const camera = useCamera(device.id, awake)
  const set = useSetCamera(device.id)
  const inputId = useId()
  const [over, setOver] = useState(false)
  if (!awake) return <Muted>Wake the device to choose what its camera shows.</Muted>
  const send = (file: File | undefined) => {
    if (!file || set.isPending) return
    const problem = cameraFileProblem(file)
    if (problem) {
      toast.error(problem)
      return
    }
    set.mutate(
      { file },
      {
        onSuccess: () => toast.success(`The camera shows ${file.name || "the picture"}`),
        onError: (e) => toast.error(errorMessage(e)),
      },
    )
  }
  const drop = (e: DragEvent<HTMLLabelElement>) => {
    e.preventDefault()
    setOver(false)
    send(e.dataTransfer.files[0])
  }
  const paste = (e: ClipboardEvent<HTMLLabelElement>) => {
    const file = Array.from(e.clipboardData.files).find((f) => f.type.startsWith("image/"))
    if (file) {
      e.preventDefault()
      send(file)
    }
  }
  return (
    <QueryView query={camera}>
      {(c) => (
        <div className="flex flex-col gap-3">
          <Muted className="text-[15px] text-foreground">{cameraSummary(c)}</Muted>
          {c.available && (
            <>
              <div className="flex flex-wrap gap-2">
                {(["bars", "black"] as const).map((source) => (
                  <Button
                    key={source}
                    type="button"
                    variant={c.source === source ? "default" : "outline"}
                    className={tap}
                    disabled={set.isPending}
                    onClick={() => set.mutate({ source }, { onError: (e) => toast.error(errorMessage(e)) })}
                  >
                    {source === "bars" ? "Test card" : "No picture"}
                  </Button>
                ))}
              </div>
              <label
                htmlFor={inputId}
                tabIndex={0}
                onDragOver={(e) => {
                  e.preventDefault()
                  setOver(true)
                }}
                onDragLeave={() => setOver(false)}
                onDrop={drop}
                onPaste={paste}
                className={cn(
                  "flex min-h-28 cursor-pointer flex-col items-center justify-center gap-1.5 rounded-2xl border-2 border-dashed border-border px-4 py-5 text-center",
                  over && "border-primary bg-primary-soft",
                  set.isPending && "cursor-default",
                )}
              >
                <ImageUpIcon className="size-6 text-muted-foreground" {...icon} />
                <span className="text-[15px] font-semibold">
                  {set.isPending ? "Sending…" : "Drop, paste or choose a picture"}
                </span>
                <span className="text-[13px] text-muted-foreground">
                  A QR code or barcode from a chat, a document or a video, up to 64 MiB. Apps see it until you pick
                  another source.
                </span>
                <input
                  id={inputId}
                  type="file"
                  accept="image/*,video/*"
                  className="sr-only"
                  disabled={set.isPending}
                  onChange={(e) => {
                    send(e.target.files?.[0])
                    e.target.value = ""
                  }}
                />
              </label>
            </>
          )}
        </div>
      )}
    </QueryView>
  )
}
