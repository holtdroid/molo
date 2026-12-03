import type { Device, DeviceMode, DeviceState } from "@/api/types"
import type { Tone } from "@/components/kit"

export function isAwake(state: DeviceState): boolean {
  return state === "running" || state === "starting"
}

export const modeLabel: Record<DeviceMode, string> = {
  "always-on": "Always on",
  "on-demand": "On demand",
}

export const stateView: Record<DeviceState, { label: string; tone: Tone }> = {
  running: { label: "Online", tone: "ok" },
  starting: { label: "Waking up", tone: "accent" },
  stopping: { label: "Going to sleep", tone: "neutral" },
  stopped: { label: "Asleep", tone: "neutral" },
  failed: { label: "Failed", tone: "danger" },
}

export function deviceSubtitle(d: Device): string {
  return [d.image, modeLabel[d.mode], d.server].filter(Boolean).join(" · ")
}

export function retryNote(d: Device): string | undefined {
  if (!d.retry) return undefined
  const at = new Date(d.retry.nextAttemptAt).toLocaleTimeString("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    timeZone: "UTC",
  })
  const tries = d.retry.attempts === 1 ? "1 try" : `${d.retry.attempts} tries`
  return `Didn't come back after ${tries}: ${d.retry.reason}. Next try at ${at} UTC`
}

export function agentRunning(d: Device): boolean {
  return d.agent?.status === "running"
}
