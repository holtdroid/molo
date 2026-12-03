import {
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type RefObject,
  useCallback,
  useEffect,
  useEffectEvent,
  useMemo,
  useState,
} from "react"
import { type DeviceScreenHandle, screenControls } from "./controls"
import { LiveScreen } from "./live-screen"
import { type KeyboardMode, openScreen, screenSupported, UnsupportedCodecError, type VideoCodec } from "./scrcpy"
import { agentSocketURL, type ScreenStream } from "./urls"

export type ScreenStatus = "connecting" | "live" | "retrying"

export type ScreenState = { status: ScreenStatus; since: number; framed: boolean }

export type VideoSize = { width: number; height: number }

export type DeviceScreenOptions = {
  agentBase?: string
  socketURL?: (stream: ScreenStream) => string
  token?: string
  control?: boolean
  enabled?: boolean
  codec?: VideoCodec
  maxSize?: number
  maxFps?: number
  bitRate?: number
  keyboard?: KeyboardMode
  live?: LiveScreen
  canvasRef?: RefObject<HTMLCanvasElement | null>
  passthroughKey?: (e: KeyboardEvent) => boolean
  onUnsupportedCodec?: (codec: VideoCodec, reason: string) => void
}

export const defaultStream = { codec: "h264", maxSize: 0, maxFps: 0, bitRate: 4_000_000 } as const

export function retryDelay(attempt: number) {
  return Math.min(500 * 2 ** attempt, 5000)
}

export function screenSocketURL({ agentBase, socketURL }: Pick<DeviceScreenOptions, "agentBase" | "socketURL">) {
  if (socketURL) return socketURL("scrcpy")
  if (agentBase === undefined) return null
  return agentSocketURL(agentBase, "scrcpy", window.location)
}

export function useDeviceScreen({
  agentBase,
  socketURL,
  token,
  control = true,
  enabled = true,
  codec = defaultStream.codec,
  maxSize = defaultStream.maxSize,
  maxFps = defaultStream.maxFps,
  bitRate = defaultStream.bitRate,
  keyboard = "text",
  passthroughKey,
  live: sharedLive,
  canvasRef: externalRef,
  onUnsupportedCodec,
}: DeviceScreenOptions) {
  const [ownLive] = useState(() => new LiveScreen())
  const live = sharedLive ?? ownLive
  const [canvas, setCanvas] = useState<HTMLCanvasElement | null>(null)
  const attachCanvas = useCallback(
    (el: HTMLCanvasElement | null) => {
      if (externalRef) externalRef.current = el
      setCanvas(el)
    },
    [externalRef],
  )
  const supported = screenSupported()
  const url = screenSocketURL({ agentBase, socketURL })
  const readOnly = !control
  const stream = `${url}/${codec}/${maxSize}/${maxFps}/${bitRate}/${readOnly ? "ro" : "rw"}`
  const [state, setState] = useState<ScreenState & { stream: string }>({
    stream,
    status: "connecting",
    since: 0,
    framed: false,
  })
  const current: ScreenState =
    state.stream === stream
      ? { status: state.status, since: state.since, framed: state.framed }
      : { status: "connecting", since: state.since, framed: state.framed }
  const [videoSize, setVideoSize] = useState<VideoSize | null>(null)
  const unsupportedCodec = useEffectEvent((c: VideoCodec, reason: string) => onUnsupportedCodec?.(c, reason))

  useEffect(() => {
    if (!canvas || !supported || !enabled || url === null) return undefined
    let stopped = false
    let attempt = 0
    let timer = 0
    const connect = async () => {
      let conn
      try {
        conn = await openScreen(url, canvas, { codec, maxSize, maxFps, bitRate, readOnly })
        if (stopped) {
          conn.close()
          return
        }
        live.set(conn)
        attempt = 0
        setState({ stream, status: "live", since: 0, framed: true })
        await conn.done
      } catch (e) {
        if (e instanceof UnsupportedCodecError && !stopped) {
          unsupportedCodec(codec, e.message)
          return
        }
      }
      live.release(conn)
      if (stopped) return
      setState((s) => ({
        stream,
        status: "retrying",
        since: s.stream === stream && s.status === "retrying" ? s.since : Date.now(),
        framed: s.framed,
      }))
      timer = window.setTimeout(() => void connect(), retryDelay(attempt++))
    }
    void connect()
    return () => {
      stopped = true
      window.clearTimeout(timer)
      live.connection?.close()
      live.set(null)
    }
  }, [canvas, url, readOnly, supported, enabled, live, codec, maxSize, maxFps, bitRate, stream])

  useEffect(() => {
    if (!canvas || readOnly) return undefined
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      live.connection?.control.wheel(e)
    }
    canvas.addEventListener("wheel", onWheel, { passive: false })
    return () => canvas.removeEventListener("wheel", onWheel)
  }, [canvas, live, readOnly])

  useEffect(() => {
    if (!canvas) return undefined
    const observer = new MutationObserver(() =>
      setVideoSize(canvas.width > 0 && canvas.height > 0 ? { width: canvas.width, height: canvas.height } : null),
    )
    observer.observe(canvas, { attributes: true, attributeFilter: ["width", "height"] })
    return () => observer.disconnect()
  }, [canvas])

  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === "visible") live.connection?.control.resetVideo()
    }
    document.addEventListener("visibilitychange", onVisible)
    return () => document.removeEventListener("visibilitychange", onVisible)
  }, [live])

  const controls = useMemo<DeviceScreenHandle>(
    () => screenControls({ live, canvas, agentBase, token }),
    [live, canvas, agentBase, token],
  )

  const onPointerDown = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    e.currentTarget.focus()
    const c = live.connection?.control
    if (e.pointerType === "mouse" && e.button === 2) {
      c?.backOrScreenOn()
      return
    }
    if (e.pointerType === "mouse" && e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    c?.pointer(e.nativeEvent, "down")
  }

  const onPointerMove = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    if (e.currentTarget.hasPointerCapture(e.pointerId)) live.connection?.control.pointer(e.nativeEvent, "move")
  }

  const onPointerUp = (e: ReactPointerEvent<HTMLCanvasElement>) => {
    if (!e.currentTarget.hasPointerCapture(e.pointerId)) return
    live.connection?.control.pointer(e.nativeEvent, "up")
    e.currentTarget.releasePointerCapture(e.pointerId)
  }

  const onKey = (e: ReactKeyboardEvent<HTMLCanvasElement>, down: boolean) => {
    const c = live.connection?.control
    if (!c) return
    if (passthroughKey?.(e.nativeEvent)) return
    if (down && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "v") {
      e.preventDefault()
      navigator.clipboard.readText().then(
        (text) => text && c.paste(text),
        () => undefined,
      )
      return
    }
    if (c.key(e.nativeEvent, down, keyboard)) e.preventDefault()
  }

  const canvasProps = readOnly
    ? { tabIndex: undefined, onContextMenu: (e: React.MouseEvent) => e.preventDefault() }
    : {
        tabIndex: 0,
        onPointerDown,
        onPointerMove,
        onPointerUp,
        onPointerCancel: onPointerUp,
        onKeyDown: (e: ReactKeyboardEvent<HTMLCanvasElement>) => onKey(e, true),
        onKeyUp: (e: ReactKeyboardEvent<HTMLCanvasElement>) => onKey(e, false),
        onBlur: () => live.connection?.control.releaseKeys(),
        onContextMenu: (e: React.MouseEvent) => e.preventDefault(),
      }

  return { supported, state: current, live, attachCanvas, canvasProps, videoSize, controls }
}
