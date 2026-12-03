import { useEffect, useEffectEvent, useState } from "react"
import { type AudioConnection, AudioUnavailableError, openAudio } from "./audio"

export function useAudioStream(url: string | null, onUnavailable?: (reason: string) => void) {
  const [connected, setConnected] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const unavailable = useEffectEvent((reason: string) => onUnavailable?.(reason))

  useEffect(() => {
    if (url === null) return undefined
    let stopped = false
    let conn: AudioConnection | null = null
    let retry: ReturnType<typeof setTimeout> | undefined
    const connect = async () => {
      try {
        conn = await openAudio(url)
        if (stopped) return
        setConnected(true)
        setError(null)
        await conn.done
      } catch (e) {
        if (e instanceof AudioUnavailableError) {
          unavailable(e.message)
          return
        }
        setError(e instanceof Error ? e.message : String(e))
      } finally {
        conn?.close()
        conn = null
        setConnected(false)
      }
      if (!stopped) retry = setTimeout(() => void connect(), 3000)
    }
    void connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      conn?.close()
    }
  }, [url])

  return { connected, error }
}
