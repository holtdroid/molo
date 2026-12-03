import {
  DeviceScreen,
  type DeviceScreenHandle,
  formatBitRate,
  type ScreenStatus,
  type StreamRate,
  type VideoSize,
} from "@holtdroid/device-screen"
import {
  CameraIcon,
  ChevronLeftIcon,
  CircleIcon,
  ClipboardPasteIcon,
  LoaderCircleIcon,
  type LucideIcon,
  MaximizeIcon,
  MinimizeIcon,
  RefreshCwIcon,
  RotateCwIcon,
  SquareIcon,
  SunIcon,
} from "lucide-react"
import { useRef, useState, useSyncExternalStore } from "react"
import { toast } from "sonner"
import type { Device } from "@/api/types"
import { icon } from "@/components/kit"
import { Molo } from "@/components/molo"
import { agentRunning } from "@/lib/device"
import { agentBase, overlayFor, type PhaseView, screenPhase, screenshotName } from "@/lib/screen"
import { cn } from "@/lib/utils"

export type ControlMode = "you" | "agent"

export type DeviceStageProps = {
  device: Device
  control: ControlMode
  stream: boolean
  wakePending: boolean
  wakeError?: string
  onWake: () => void
}

const unsupported = (
  <p className="m-0 max-w-[36ch] p-6 text-center text-[13px] text-stage-foreground/70">
    This browser can't decode the screen stream. Use a recent Chrome, Edge, Safari or Firefox.
  </p>
)

const subscribeFullscreen = (l: () => void) => {
  document.addEventListener("fullscreenchange", l)
  return () => document.removeEventListener("fullscreenchange", l)
}

function ToolButton({
  label,
  Icon,
  disabled,
  onClick,
}: {
  label: string
  Icon: LucideIcon
  disabled?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className="flex size-11 items-center justify-center rounded-xl bg-white/8 text-stage-foreground hover:bg-white/15 disabled:opacity-40"
    >
      <Icon className="size-5" {...icon} />
    </button>
  )
}

function StageOverlay({ view, onWake }: { view: PhaseView; onWake: () => void }) {
  const overlay = overlayFor(view)
  if (!overlay) return null
  const pose = view.phase === "failed" ? "sad" : view.phase === "connecting" || overlay.dim ? null : "sleepy"
  return (
    <div
      role="status"
      aria-live="polite"
      className={cn(
        "absolute inset-0 flex flex-col items-center justify-center gap-3 p-6 text-center",
        overlay.dim ? "bg-stage/60" : "bg-stage",
      )}
    >
      {pose && <Molo pose={pose} size={88} />}
      <span className="flex items-center gap-2 text-[15px] font-semibold">
        {overlay.busy && <LoaderCircleIcon className="size-4 animate-spin" {...icon} />}
        {overlay.title}
      </span>
      {overlay.detail && <span className="max-w-[36ch] text-[13px] text-stage-foreground/70">{overlay.detail}</span>}
      {overlay.action && (
        <button
          type="button"
          onClick={onWake}
          className="mt-1 flex h-11 items-center gap-2 rounded-xl bg-white/12 px-[18px] text-[15px] font-semibold hover:bg-white/20"
        >
          {overlay.action === "wake" ? (
            <SunIcon className="size-5" {...icon} />
          ) : (
            <RefreshCwIcon className="size-5" {...icon} />
          )}
          {overlay.action === "wake" ? "Wake" : "Try again"}
        </button>
      )}
    </div>
  )
}

export function DeviceStage({ device, control, stream, wakePending, wakeError, onWake }: DeviceStageProps) {
  const screen = useRef<DeviceScreenHandle>(null)
  const [frame, setFrame] = useState<HTMLElement | null>(null)
  const run = device.startedAt ?? "idle"
  const [screenState, setScreenState] = useState<{ run: string; status: ScreenStatus } | null>(null)
  const status = screenState?.run === run ? screenState.status : null
  const [rate, setRate] = useState<StreamRate | null>(null)
  const [size, setSize] = useState<VideoSize | null>(null)
  const fullscreen = useSyncExternalStore(
    subscribeFullscreen,
    () => frame !== null && document.fullscreenElement === frame,
    () => false,
  )
  const running = device.state === "running"
  const view = screenPhase({ device, status, stream, wakePending, wakeError })
  const live = view.phase === "live"
  const agent = agentRunning(device) && control === "agent" ? device.agent : undefined

  const act = (fn: (s: DeviceScreenHandle) => void) => {
    const s = screen.current
    if (!s) return
    fn(s)
    s.focus()
  }

  const rotate = () => {
    screen.current?.rotate("right").catch(() => toast.error("Couldn't rotate the screen"))
  }

  const paste = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (text) act((s) => s.paste(text))
    } catch {
      toast.error("The browser blocked reading the clipboard")
    }
  }

  const screenshot = async () => {
    const blob = await screen.current?.snapshot()
    if (!blob) return
    const url = URL.createObjectURL(blob)
    const a = document.createElement("a")
    a.href = url
    a.download = screenshotName(device.name, new Date())
    a.click()
    URL.revokeObjectURL(url)
  }

  const toggleFullscreen = () => {
    if (fullscreen) void document.exitFullscreen()
    else void frame?.requestFullscreen().catch(() => toast.error("Fullscreen isn't available here"))
  }

  return (
    <section
      ref={setFrame}
      aria-label="Device screen"
      className="flex h-[min(80dvh,920px)] min-h-[420px] flex-col gap-3 rounded-3xl bg-stage p-3 text-stage-foreground sm:p-5 [&:fullscreen]:rounded-none"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 text-[13px]">
        {agent ? (
          <span className="flex items-center gap-2 rounded-full bg-agent px-3 py-1 font-semibold text-white">
            Agent · {agent.agent} is tapping
          </span>
        ) : (
          <span className="text-stage-foreground/70">
            {live ? "You are in control" : running ? "Online" : "Offline"}
          </span>
        )}
        {live && (
          <span className="font-mono text-stage-foreground/70">
            {size && `${size.width}×${size.height}`}
            {rate && ` · ${Math.round(rate.fps)} fps · ${formatBitRate(rate.bitrate)}`}
          </span>
        )}
      </div>
      <div
        className={cn(
          "relative flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-[20px] bg-[#1d1d22]",
          agent && live && "outline-2 outline-offset-4 outline-agent",
        )}
      >
        <DeviceScreen
          key={run}
          ref={screen}
          agentBase={agentBase(device)}
          enabled={stream && running}
          control
          keyboard="text"
          label={`${device.name} screen`}
          unsupported={unsupported}
          onUnsupportedCodec={() => toast.error("This browser can't decode the screen stream")}
          onState={(s) => setScreenState({ run, status: s.status })}
          onStats={setRate}
          onVideoSize={setSize}
        />
        <StageOverlay view={view} onWake={onWake} />
      </div>
      <div role="toolbar" aria-label="Device controls" className="flex flex-wrap items-center justify-center gap-2">
        <ToolButton label="Back" Icon={ChevronLeftIcon} disabled={!live} onClick={() => act((s) => s.back())} />
        <ToolButton label="Home" Icon={CircleIcon} disabled={!live} onClick={() => act((s) => s.home())} />
        <ToolButton label="Recent apps" Icon={SquareIcon} disabled={!live} onClick={() => act((s) => s.recents())} />
        <span aria-hidden="true" className="mx-1 h-6 w-px bg-white/15" />
        <ToolButton label="Rotate" Icon={RotateCwIcon} disabled={!live} onClick={rotate} />
        <ToolButton
          label="Paste from clipboard"
          Icon={ClipboardPasteIcon}
          disabled={!live}
          onClick={() => void paste()}
        />
        <ToolButton label="Screenshot" Icon={CameraIcon} disabled={!live} onClick={() => void screenshot()} />
        <ToolButton
          label={fullscreen ? "Exit fullscreen" : "Fullscreen"}
          Icon={fullscreen ? MinimizeIcon : MaximizeIcon}
          onClick={toggleFullscreen}
        />
      </div>
    </section>
  )
}
