import { type CSSProperties, type ReactNode, type Ref, useEffect, useEffectEvent, useImperativeHandle } from "react"
import type { DeviceScreenHandle } from "./controls"
import { type StreamRate, useStreamRate } from "./live-screen"
import { type DeviceScreenOptions, type ScreenState, useDeviceScreen, type VideoSize } from "./use-device-screen"

export type DeviceScreenProps = DeviceScreenOptions & {
  ref?: Ref<DeviceScreenHandle>
  className?: string
  style?: CSSProperties
  label?: string
  unsupported?: ReactNode
  onState?: (state: ScreenState) => void
  onStats?: (rate: StreamRate) => void
  onVideoSize?: (size: VideoSize | null) => void
}

export function DeviceScreen({
  ref,
  className,
  style,
  label = "Device screen",
  unsupported = null,
  onState,
  onStats,
  onVideoSize,
  ...options
}: DeviceScreenProps) {
  const { supported, state, live, attachCanvas, canvasProps, videoSize, controls } = useDeviceScreen(options)
  const { status, since, framed } = state
  const rate = useStreamRate(live, onStats !== undefined)
  const emitState = useEffectEvent((s: ScreenState) => onState?.(s))
  const emitStats = useEffectEvent((r: StreamRate) => onStats?.(r))
  const emitSize = useEffectEvent((s: VideoSize | null) => onVideoSize?.(s))
  useImperativeHandle(ref, () => controls, [controls])

  useEffect(() => emitState({ status, since, framed }), [status, since, framed])
  useEffect(() => {
    if (rate) emitStats(rate)
  }, [rate])
  useEffect(() => emitSize(videoSize), [videoSize])

  if (!supported) return unsupported
  return (
    <canvas
      ref={attachCanvas}
      aria-label={label}
      className={className}
      style={{
        display: "block",
        width: "100%",
        height: "100%",
        objectFit: "contain",
        outline: "none",
        userSelect: "none",
        touchAction: canvasProps.tabIndex === undefined ? undefined : "none",
        ...style,
      }}
      {...canvasProps}
    />
  )
}
