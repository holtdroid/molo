import type { Device, DeviceSnapshot } from "@/api/types"
import { formatBytes, formatDateTime } from "./format"

export function snapshotName(s: DeviceSnapshot): string {
  return s.label || `Snapshot of ${formatDateTime(s.createdAt)}`
}

export function snapshotMeta(s: DeviceSnapshot): string {
  const parts = [formatDateTime(s.createdAt)]
  if (s.size) parts.push(formatBytes(s.size))
  return parts.join(" · ")
}

export function needsSleep(device: Pick<Device, "state">): boolean {
  return device.state !== "stopped"
}

export function busyNote(busy: Device["busy"]): string | undefined {
  if (busy === "snapshot") return "Taking a snapshot. The copy can take a few minutes; the device stays asleep."
  if (busy === "restore") return "Restoring a snapshot. The copy can take a few minutes; the device stays asleep."
  return undefined
}
