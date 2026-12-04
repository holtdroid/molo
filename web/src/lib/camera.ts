import type { DeviceCamera } from "@/api/types"

export const cameraFileMax = 64 << 20

export function cameraFileProblem(file: { type: string; size: number }): string | undefined {
  if (!file.type.startsWith("image/") && !file.type.startsWith("video/")) return "The camera takes an image or a video."
  if (file.size === 0) return "The file is empty."
  if (file.size > cameraFileMax) return "The camera takes files up to 64 MiB."
  return undefined
}

export function cameraSummary(c: DeviceCamera): string {
  if (!c.available) return "This device has no camera: it needs a system image with Molo's camera (versions 13 to 15)."
  const source =
    c.source === "bars"
      ? "Test card"
      : c.source === "black"
        ? "No picture"
        : c.source === "browser"
          ? "A browser's camera"
          : `File${c.file ? `: ${c.file}` : ""}`
  return c.inUse ? `${source} · an app is looking` : source
}
