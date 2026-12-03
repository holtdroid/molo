import { MonitorSmartphoneIcon } from "lucide-react"
import { icon } from "@/components/kit"
import { cn } from "@/lib/utils"

export type ControlMode = "you" | "agent"

export type StreamStats = {
  width: number
  height: number
  fps: number
  latencyMs: number
  bitrateMbps: number
}

export type DeviceScreenProps = {
  deviceId: string
  width: number
  height: number
  control: ControlMode
  active: boolean
  onStats?: (stats: StreamStats) => void
  className?: string
}

export function DeviceScreen({ deviceId, width, height, control, active, className }: DeviceScreenProps) {
  return (
    <div
      role="img"
      aria-label={active ? "Device screen, waiting for the stream" : "Device screen, asleep"}
      data-device={deviceId}
      data-control={control}
      className={cn(
        "flex max-h-full max-w-full flex-col items-center justify-center gap-3 rounded-[20px] bg-[#1d1d22] p-6 text-center text-stage-foreground/80",
        control === "agent" && active && "outline-2 outline-offset-4 outline-agent",
        className,
      )}
      style={{ aspectRatio: `${width} / ${height}` }}
    >
      <MonitorSmartphoneIcon className="size-8" {...icon} />
      <span className="text-[13px]">
        {active ? "The screen stream appears here" : "Asleep. Wake it to see the screen"}
      </span>
      <span className="font-mono text-[12px] text-stage-foreground/60">
        {width}×{height}
      </span>
    </div>
  )
}
