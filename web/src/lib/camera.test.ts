import { describe, expect, test } from "bun:test"
import type { DeviceCamera } from "@/api/types"
import { cameraFileMax, cameraFileProblem, cameraSummary } from "./camera"

describe("cameraFileProblem", () => {
  test.each<[string, { type: string; size: number }, string | undefined]>([
    ["png", { type: "image/png", size: 1000 }, undefined],
    ["video", { type: "video/mp4", size: 1000 }, undefined],
    ["text", { type: "text/plain", size: 10 }, "The camera takes an image or a video."],
    ["empty", { type: "image/png", size: 0 }, "The file is empty."],
    ["too large", { type: "image/jpeg", size: cameraFileMax + 1 }, "The camera takes files up to 64 MiB."],
  ])("%s", (_, file, want) => expect(cameraFileProblem(file)).toBe(want))
})

describe("cameraSummary", () => {
  test.each<[DeviceCamera, string]>([
    [{ available: true, source: "bars", inUse: false }, "Test card"],
    [{ available: true, source: "black", inUse: true }, "No picture · an app is looking"],
    [{ available: true, source: "file", file: "qr.png", inUse: false }, "File: qr.png"],
    [{ available: true, source: "browser", inUse: false }, "A browser's camera"],
    [
      { available: false, source: "bars", inUse: false },
      "This device has no camera: it needs a system image with Molo's camera (versions 13 to 15).",
    ],
  ])("%p", (c, want) => expect(cameraSummary(c)).toBe(want))
})
