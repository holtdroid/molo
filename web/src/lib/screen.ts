import type { ScreenStatus } from "@holtdroid/device-screen"
import type { Device } from "@/api/types"

export type ScreenPhase =
  | "asleep"
  | "waking"
  | "sleeping"
  | "failed"
  | "preview"
  | "connecting"
  | "live"
  | "reconnecting"

export type PhaseInput = {
  device: Pick<Device, "state" | "mode" | "reason">
  status: ScreenStatus | null
  stream: boolean
  wakePending: boolean
  wakeError?: string
}

export type PhaseView = { phase: ScreenPhase; reason?: string }

export function wakesOnOpen(device: Pick<Device, "state" | "mode" | "busy">): boolean {
  return device.mode === "on-demand" && device.state === "stopped" && device.busy === undefined
}

export function screenPhase({ device, status, stream, wakePending, wakeError }: PhaseInput): PhaseView {
  if (wakePending) return { phase: "waking" }
  switch (device.state) {
    case "starting":
      return { phase: "waking" }
    case "stopping":
      return { phase: "sleeping" }
    case "failed":
      return { phase: "failed", reason: wakeError ?? device.reason }
    case "stopped":
      if (wakeError !== undefined) return { phase: "failed", reason: wakeError }
      return { phase: "asleep" }
    case "running":
      if (!stream) return { phase: "preview" }
      if (status === "live") return { phase: "live" }
      if (status === "retrying") return { phase: "reconnecting" }
      return { phase: "connecting" }
  }
}

export type Overlay = { title: string; detail?: string; action?: "wake" | "retry"; busy: boolean; dim: boolean }

export function overlayFor({ phase, reason }: PhaseView): Overlay | null {
  switch (phase) {
    case "live":
      return null
    case "waking":
      return { title: "Waking up", detail: "The device is starting. This takes a few seconds.", busy: true, dim: false }
    case "asleep":
      return { title: "Asleep", detail: "Wake it to see the screen.", action: "wake", busy: false, dim: false }
    case "sleeping":
      return { title: "Going to sleep", busy: true, dim: false }
    case "failed":
      return {
        title: "Couldn't start the device",
        detail: reason || "It stopped unexpectedly.",
        action: "retry",
        busy: false,
        dim: false,
      }
    case "preview":
      return {
        title: "Preview mode",
        detail: "The screen streams when the panel talks to a server.",
        busy: false,
        dim: false,
      }
    case "connecting":
      return { title: "Connecting to the screen", busy: true, dim: false }
    case "reconnecting":
      return { title: "Reconnecting", busy: true, dim: true }
  }
}

export function devicePollMs(device: Pick<Device, "state" | "mode" | "busy"> | undefined): number | false {
  if (!device) return false
  if (device.busy) return 2000
  if (device.state === "starting" || device.state === "stopping") return 1000
  if (device.state === "running") return 10_000
  return false
}

export function agentBase(device: Pick<Device, "id" | "agentPath">): string {
  return (device.agentPath || `/d/${encodeURIComponent(device.id)}/agent`).replace(/\/+$/, "")
}

export function screenshotName(deviceName: string, at: Date): string {
  const slug =
    deviceName
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "") || "device"
  const stamp = at
    .toISOString()
    .replace(/\.\d+Z$/, "")
    .replace(/[:T]/g, "-")
  return `${slug}-${stamp}.png`
}

export type DeviceAction = "volume-up" | "volume-down" | "rotate-left" | "rotate-right"

type Fetch = (input: string, init?: RequestInit) => Promise<Response>

export async function deviceAction(base: string, action: DeviceAction, f: Fetch = fetch): Promise<void> {
  const res = await f(`${base}/v1/device/actions/${action}`, { method: "POST", credentials: "same-origin" })
  if (!res.ok) throw new Error(`${action} failed: ${res.status}`)
}

export async function deviceClipboard(base: string, f: Fetch = fetch): Promise<string> {
  const res = await f(`${base}/v1/clipboard`, { credentials: "same-origin" })
  if (!res.ok) throw new Error(`clipboard failed: ${res.status}`)
  const body = (await res.json()) as { text?: unknown }
  return typeof body.text === "string" ? body.text : ""
}
