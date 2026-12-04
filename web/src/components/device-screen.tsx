import {
  agentSocketURL,
  AndroidKeyCode,
  audioAutoplayAllowed,
  audioSupported,
  DeviceScreen,
  type DeviceScreenHandle,
  formatBitRate,
  type KeyboardMode,
  type RotateDirection,
  type ScreenStatus,
  type StreamRate,
  useAudioStream,
  type VideoSize,
} from "@holtdroid/device-screen"
import {
  CameraIcon,
  ChevronLeftIcon,
  CircleIcon,
  ClipboardCopyIcon,
  ClipboardPasteIcon,
  EllipsisIcon,
  KeyboardIcon,
  LoaderCircleIcon,
  type LucideIcon,
  MaximizeIcon,
  MinimizeIcon,
  PowerIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  RotateCwIcon,
  SquareIcon,
  SunIcon,
  Volume1Icon,
  Volume2Icon,
  VolumeOffIcon,
} from "lucide-react"
import { useQueryClient } from "@tanstack/react-query"
import { useEffect, useRef, useState, useSyncExternalStore } from "react"
import { toast } from "sonner"
import type { Device } from "@/api/types"
import { keys } from "@/api/queries"
import { icon } from "@/components/kit"
import { LauncherLayer } from "@/components/launcher-panel"
import { Molo } from "@/components/molo"
import { agentRunning } from "@/lib/device"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { audioPref, keyboardPref, saveAudioPref, saveKeyboardPref } from "@/lib/prefs"
import {
  agentBase,
  type DeviceAction,
  deviceAction,
  deviceClipboard,
  overlayFor,
  type PhaseView,
  screenPhase,
  screenshotName,
} from "@/lib/screen"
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
          className="mt-1 flex h-11 items-center gap-2 rounded-xl bg-stage-foreground/12 px-[18px] text-[15px] font-semibold hover:bg-stage-foreground/20"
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

type ToolId =
  | "back"
  | "home"
  | "recents"
  | "audio"
  | "volume-down"
  | "volume-up"
  | "power"
  | "rotate-left"
  | "rotate-right"
  | "keyboard"
  | "copy"
  | "paste"
  | "screenshot"
  | "fullscreen"

type Tool = {
  id: ToolId
  label: string
  Icon: LucideIcon
  disabled?: boolean
  pressed?: boolean
  more?: boolean
}

function useScreenAudio(deviceId: string, base: string, live: boolean) {
  const [on, setOn] = useState(() => audioPref(deviceId))
  const [supported, setSupported] = useState<boolean | null>(null)
  const [unlocked, setUnlocked] = useState(false)

  useEffect(() => {
    let alive = true
    void audioSupported().then((ok) => alive && setSupported(ok))
    return () => {
      alive = false
    }
  }, [])

  useEffect(() => {
    if (!on || unlocked) return undefined
    let alive = true
    const unlock = () => setUnlocked(true)
    void audioAutoplayAllowed().then((ok) => alive && ok && setUnlocked(true))
    document.addEventListener("pointerdown", unlock, { once: true })
    document.addEventListener("keydown", unlock, { once: true })
    return () => {
      alive = false
      document.removeEventListener("pointerdown", unlock)
      document.removeEventListener("keydown", unlock)
    }
  }, [on, unlocked])

  const active = on && live && supported === true
  const url = active && unlocked ? agentSocketURL(base, "audio", location) : null
  const { connected } = useAudioStream(url, (reason) => {
    toast.error(reason)
    setOn(false)
  })

  const toggle = () => {
    const next = !on
    setOn(next)
    saveAudioPref(deviceId, next)
    if (next) setUnlocked(true)
  }

  return { on, supported: supported === true, waiting: active && !unlocked, connected, toggle }
}

function ToolbarButton({ tool, onClick }: { tool: Tool; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-label={tool.label}
      aria-pressed={tool.pressed}
      title={tool.label}
      disabled={tool.disabled}
      onClick={onClick}
      className={cn(
        "size-11 flex-none items-center justify-center rounded-xl bg-stage-foreground/8 text-stage-foreground hover:bg-stage-foreground/15 disabled:opacity-40 aria-pressed:bg-stage-foreground/25",
        tool.more ? "hidden sm:flex" : "flex",
      )}
    >
      <tool.Icon className="size-5" {...icon} />
    </button>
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
  const [keyboard, setKeyboard] = useState<KeyboardMode>(keyboardPref)
  const fullscreen = useSyncExternalStore(
    subscribeFullscreen,
    () => frame !== null && document.fullscreenElement === frame,
    () => false,
  )
  const running = device.state === "running"
  const view = screenPhase({ device, status, stream, wakePending, wakeError })
  const live = view.phase === "live"
  const agent = agentRunning(device) && control === "agent" ? device.agent : undefined
  const base = agentBase(device)
  const audio = useScreenAudio(device.id, base, live)

  const qc = useQueryClient()
  const act = (fn: (s: DeviceScreenHandle) => void) => {
    const s = screen.current
    if (!s) return
    fn(s)
    s.focus()
  }
  const navigate = (fn: (s: DeviceScreenHandle) => void) => {
    act(fn)
    setTimeout(() => void qc.invalidateQueries({ queryKey: keys.launcherState(device.id) }), 400)
  }

  const rotate = (direction: RotateDirection) => {
    screen.current?.rotate(direction).catch(() => toast.error("Couldn't rotate the screen"))
  }

  const press = (action: DeviceAction, failed: string) => {
    deviceAction(base, action).catch(() => toast.error(failed))
  }

  const paste = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (text) act((s) => s.paste(text))
      else toast("Your clipboard is empty")
    } catch {
      toast.error("The browser blocked reading the clipboard")
    }
  }

  const copyFromDevice = async () => {
    try {
      const text = await deviceClipboard(base)
      if (!text) {
        toast("The device's clipboard is empty")
        return
      }
      await navigator.clipboard.writeText(text)
      toast.success("Copied from the device")
    } catch {
      toast.error("Couldn't copy the device's clipboard")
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

  const switchKeyboard = () => {
    const next = keyboard === "text" ? "uhid" : "text"
    setKeyboard(next)
    saveKeyboardPref(next)
    toast(next === "uhid" ? "Keys go in as a hardware keyboard" : "Keys go in as typed text")
    screen.current?.focus()
  }

  const trigger = (id: ToolId) => {
    switch (id) {
      case "back":
        return navigate((s) => s.back())
      case "home":
        return navigate((s) => s.home())
      case "recents":
        return navigate((s) => s.recents())
      case "audio":
        return audio.toggle()
      case "volume-down":
        return press("volume-down", "Couldn't turn the volume down")
      case "volume-up":
        return press("volume-up", "Couldn't turn the volume up")
      case "power":
        return act((s) => s.press(AndroidKeyCode.Power))
      case "rotate-left":
        return rotate("left")
      case "rotate-right":
        return rotate("right")
      case "keyboard":
        return switchKeyboard()
      case "copy":
        return void copyFromDevice()
      case "paste":
        return void paste()
      case "screenshot":
        return void screenshot()
      case "fullscreen":
        return toggleFullscreen()
    }
  }

  const audioTools: Tool[] = audio.supported
    ? [
        {
          id: "audio",
          label: audio.on ? (audio.waiting ? "Sound on: tap anywhere to start it" : "Sound on") : "Sound off",
          Icon: audio.on ? Volume2Icon : VolumeOffIcon,
          pressed: audio.on,
        },
      ]
    : []
  const tools: Tool[] = [
    { id: "back", label: "Back", Icon: ChevronLeftIcon, disabled: !live },
    { id: "home", label: "Home", Icon: CircleIcon, disabled: !live },
    { id: "recents", label: "Recent apps", Icon: SquareIcon, disabled: !live },
    ...audioTools,
    {
      id: "volume-down",
      label: "Volume down",
      Icon: Volume1Icon,
      disabled: !live,
      more: true,
    },
    {
      id: "volume-up",
      label: "Volume up",
      Icon: Volume2Icon,
      disabled: !live,
      more: true,
    },
    {
      id: "power",
      label: "Power button",
      Icon: PowerIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "rotate-left",
      label: "Rotate left",
      Icon: RotateCcwIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "rotate-right",
      label: "Rotate right",
      Icon: RotateCwIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "keyboard",
      label:
        keyboard === "uhid"
          ? "Keyboard: hardware keys (switch to typed text)"
          : "Keyboard: typed text (switch to hardware keys)",
      Icon: KeyboardIcon,
      pressed: keyboard === "uhid",
      more: true,
    },
    {
      id: "copy",
      label: "Copy from the device",
      Icon: ClipboardCopyIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "paste",
      label: "Paste to the device",
      Icon: ClipboardPasteIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "screenshot",
      label: "Screenshot",
      Icon: CameraIcon,
      disabled: !live,
      more: true,
    },
    {
      id: "fullscreen",
      label: fullscreen ? "Exit fullscreen" : "Fullscreen",
      Icon: fullscreen ? MinimizeIcon : MaximizeIcon,
      more: true,
    },
  ]
  const more = tools.filter((t) => t.more)

  return (
    <section
      ref={setFrame}
      aria-label="Device screen"
      className={cn(
        "flex h-[min(80dvh,920px)] min-h-[420px] flex-col gap-3 rounded-3xl bg-stage p-3 text-stage-foreground sm:p-5 [&:fullscreen]:rounded-none",
        "max-md:-mx-4 max-md:h-dvh max-md:min-h-0 max-md:gap-2 max-md:rounded-none max-md:px-[max(0.5rem,env(safe-area-inset-left))] max-md:pt-[max(0.5rem,env(safe-area-inset-top))] max-md:pb-[max(0.5rem,env(safe-area-inset-bottom))]",
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 text-[13px]">
        {agent ? (
          <span className="flex items-center gap-2 rounded-full bg-agent px-3 py-1 font-semibold text-agent-foreground">
            Agent · {agent.agent} is tapping
          </span>
        ) : (
          <span className="text-stage-foreground/70">
            {live ? "You are in control" : running ? "Online" : "Offline"}
            {audio.on && live && (audio.waiting ? " · tap to hear sound" : audio.connected ? " · sound on" : "")}
          </span>
        )}
        {live && (
          <span className="font-mono text-stage-foreground/70 max-sm:hidden">
            {size && `${size.width}×${size.height}`}
            {rate && ` · ${Math.round(rate.fps)} fps · ${formatBitRate(rate.bitrate)}`}
          </span>
        )}
      </div>
      <div
        className={cn(
          "relative flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-[20px] bg-stage-screen",
          agent && live && "outline-2 outline-offset-4 outline-agent",
        )}
      >
        <DeviceScreen
          key={run}
          ref={screen}
          agentBase={base}
          enabled={stream && running}
          control
          keyboard={keyboard}
          label={`${device.name} screen`}
          unsupported={unsupported}
          onUnsupportedCodec={() => toast.error("This browser can't decode the screen stream")}
          onState={(s) => setScreenState({ run, status: s.status })}
          onStats={setRate}
          onVideoSize={setSize}
        />
        {!agent && <LauncherLayer device={device} live={live} />}
        <StageOverlay view={view} onWake={onWake} />
      </div>
      <div
        role="toolbar"
        aria-label="Device controls"
        className="flex flex-nowrap items-center justify-around gap-2 sm:flex-wrap sm:justify-center"
      >
        {tools.map((t) => (
          <ToolbarButton key={t.id} tool={t} onClick={() => trigger(t.id)} />
        ))}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              aria-label="More controls"
              className="flex size-11 flex-none items-center justify-center rounded-xl bg-stage-foreground/8 text-stage-foreground hover:bg-stage-foreground/15 sm:hidden"
            >
              <EllipsisIcon className="size-5" {...icon} />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" side="top" className="min-w-56">
            {more.map((t) => (
              <DropdownMenuItem key={t.id} disabled={t.disabled} onSelect={() => trigger(t.id)} className="min-h-11">
                <t.Icon {...icon} />
                {t.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </section>
  )
}
