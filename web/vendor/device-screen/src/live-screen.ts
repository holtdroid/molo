import { useEffect, useState, useSyncExternalStore } from "react"
import type { ScreenConnection, StreamStats } from "./scrcpy"

export class LiveScreen {
  #connection: ScreenConnection | null = null
  readonly #listeners = new Set<() => void>()

  get connection() {
    return this.#connection
  }

  set(connection: ScreenConnection | null) {
    this.#connection = connection
    for (const l of this.#listeners) l()
  }

  release(connection: ScreenConnection | undefined) {
    if (connection && this.#connection === connection) this.set(null)
  }

  subscribe = (l: () => void) => {
    this.#listeners.add(l)
    return () => this.#listeners.delete(l)
  }
}

export function useLiveScreen() {
  const [live] = useState(() => new LiveScreen())
  return live
}

export function useScreenLive(live: LiveScreen) {
  return useSyncExternalStore(live.subscribe, () => live.connection !== null)
}

export type StreamRate = { fps: number; bitrate: number; dropped: number }

export function streamRate(prev: StreamStats, next: StreamStats, seconds: number): StreamRate {
  return {
    fps: (next.frames - prev.frames) / seconds,
    bitrate: ((next.bytes - prev.bytes) * 8) / seconds,
    dropped: next.skipped - prev.skipped,
  }
}

export function useStreamRate(live: LiveScreen, enabled = true) {
  const [rate, setRate] = useState<StreamRate | null>(null)
  useEffect(() => {
    if (!enabled) return undefined
    let prev: { at: number; stats: StreamStats; connection: ScreenConnection } | null = null
    const timer = window.setInterval(() => {
      const connection = live.connection
      if (!connection) {
        prev = null
        setRate(null)
        return
      }
      const at = performance.now()
      const stats = connection.stats()
      if (prev?.connection === connection) setRate(streamRate(prev.stats, stats, (at - prev.at) / 1000))
      prev = { at, stats, connection }
    }, 2000)
    return () => window.clearInterval(timer)
  }, [live, enabled])
  return rate
}

export function formatBitRate(bps: number) {
  return bps >= 1e6 ? `${(bps / 1e6).toFixed(1)} Mb/s` : `${Math.round(bps / 1e3)} kb/s`
}
