import type { Device, DeviceInfo, DeviceMode, DeviceState } from "@/api/types"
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

export const modeHint: Record<DeviceMode, string> = {
  "always-on": "Runs all the time and comes back by itself after the server restarts. Holds a slot while it runs.",
  "on-demand": "Sleeps until you open it, so it holds a slot only while you use it.",
}

export function deviceSubtitle(d: Device): string {
  const version = d.image ? undefined : d.android && `Version ${d.android}`
  return [d.image ?? version, modeLabel[d.mode], d.server].filter(Boolean).join(" · ")
}

export function transitioning(state: DeviceState): boolean {
  return state === "starting" || state === "stopping"
}

export function listPollMs(devices: Pick<Device, "state">[] | undefined): number | false {
  return devices?.some((d) => transitioning(d.state)) ? 1500 : false
}

export function slotsLine(info: DeviceInfo | undefined): string | undefined {
  if (!info) return undefined
  const { used, total } = info.slots
  return `${used} of ${total} ${total === 1 ? "slot" : "slots"} in use`
}

export function versionLabel(version: string, info: Pick<DeviceInfo, "versions">): string {
  return info.versions[0] === version ? `Version ${version} (newest)` : `Version ${version}`
}

export function defaultDeviceName(existing: Pick<Device, "name">[]): string {
  const names = new Set(existing.map((d) => d.name))
  if (!names.has("My device")) return "My device"
  for (let n = 2; ; n++) if (!names.has(`My device ${n}`)) return `My device ${n}`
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

export const idleChoices = [0, 300, 900, 1800, 3600, 7200]

export function idleLabel(seconds: number): string {
  if (seconds === 0) return "Never"
  const minutes = Math.round(seconds / 60)
  if (minutes % 60 === 0) return minutes === 60 ? "1 hour" : `${minutes / 60} hours`
  return `${minutes} min`
}

export function idleNote(d: Pick<Device, "mode" | "idleTimeout">): string | undefined {
  if (d.mode !== "on-demand" || d.idleTimeout === undefined) return undefined
  if (d.idleTimeout === 0) return "Stays on until you put it to sleep"
  return `Sleeps after ${idleLabel(d.idleTimeout)} idle`
}

export function idleOptions(current: number | undefined): number[] {
  if (current === undefined || idleChoices.includes(current)) return idleChoices
  return [...idleChoices, current].toSorted((a, b) => a - b)
}
