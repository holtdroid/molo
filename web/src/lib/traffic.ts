import type { Tone } from "@/components/kit"
import type { TrafficFlow, TrafficMode, TrafficQuery, TrafficState } from "@/api/types"
import { formatBytes } from "@/lib/format"

export const trafficModes: TrafficMode[] = ["off", "on-demand", "always"]

export const trafficModeLabel: Record<TrafficMode, string> = {
  off: "Off",
  "on-demand": "On demand",
  always: "Always",
}

export const trafficModeHint: Record<TrafficMode, string> = {
  off: "Nobody reads this device's app traffic.",
  "on-demand":
    "Secure traffic is decoded only while you, an agent or a script captures it, at most 30 minutes at a time.",
  always: "Secure traffic is always decoded. Apps that pin their certificates may stop connecting.",
}

export type TrafficStatus = { label: string; tone: Tone; note?: string }

export function trafficStatus(s: TrafficState): TrafficStatus {
  if (s.mode === "off") return { label: "Off", tone: "neutral" }
  if (s.error) return { label: "Unreachable", tone: "danger", note: s.error }
  if (!s.running) return { label: "Asleep", tone: "neutral", note: "Wake the device to see its traffic." }
  if (!s.available)
    return {
      label: "Not available",
      tone: "warn",
      note: "This server runs devices without the network sidecar that carries app traffic. Turn it on in the provider settings and wake the device again.",
    }
  if (s.caError) return { label: "Not decoding", tone: "danger", note: s.caError }
  if (s.inspecting) return { label: "Decoding secure traffic", tone: "agent" }
  return { label: "Plain traffic only", tone: "accent", note: "Start a capture to decode secure traffic." }
}

export function windowLine(by: string, until: string): string {
  const who = by === "owner" ? "You" : by.replace(/^agent · /, "").replace(/^script · ([^·]+) · .*$/, "Script $1")
  const d = new Date(until)
  const at = Number.isNaN(d.getTime())
    ? until
    : `${String(d.getUTCHours()).padStart(2, "0")}:${String(d.getUTCMinutes()).padStart(2, "0")} UTC`
  return `${who.trim()} · until ${at}`
}

export const statusFilters = ["", "2xx", "3xx", "4xx", "5xx"] as const

export function flowQuery(contains: string, status: string): TrafficQuery {
  const q: TrafficQuery = { limit: 100 }
  const c = contains.trim()
  if (c) q.contains = c
  if (status) q.status = status
  return q
}

export function splitUrl(url: string): { host: string; path: string } {
  try {
    const u = new URL(url)
    return { host: u.host, path: `${u.pathname}${u.search}` }
  } catch {
    return { host: "", path: url }
  }
}

export function statusTone(f: Pick<TrafficFlow, "status" | "error" | "tunnel">): Tone {
  if (f.error) return "danger"
  if (f.tunnel) return "neutral"
  const s = f.status ?? 0
  if (s >= 500) return "danger"
  if (s >= 400) return "warn"
  if (s >= 200 && s < 400) return "ok"
  return "neutral"
}

export function statusLabel(f: Pick<TrafficFlow, "status" | "error" | "tunnel" | "method">): string {
  if (f.error) return "Failed"
  if (f.tunnel || f.method === "CONNECT") return "Encrypted"
  return f.status ? String(f.status) : "—"
}

export function flowMeta(f: Pick<TrafficFlow, "start" | "end" | "size" | "mimeType">): string {
  const parts: string[] = []
  if (f.end && f.end > f.start) parts.push(`${f.end - f.start} ms`)
  if (f.size) parts.push(formatBytes(f.size))
  if (f.mimeType) parts.push(f.mimeType.split(";")[0] ?? f.mimeType)
  return parts.join(" · ")
}

export function prettyBody(body: string, mime = ""): string {
  const t = body.trim()
  if (!mime.includes("json") && !t.startsWith("{") && !t.startsWith("[")) return body
  try {
    return JSON.stringify(JSON.parse(t), null, 2)
  } catch {
    return body
  }
}

export function headerLines(h: Record<string, string> | undefined): [string, string][] {
  return Object.entries(h ?? {}).toSorted(([a], [b]) => a.localeCompare(b))
}
