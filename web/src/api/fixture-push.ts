import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { DeviceCamera, PushBrowser } from "./types"

type PushCameraApi = Pick<
  MoloApi,
  "push" | "subscribePush" | "unsubscribePush" | "testPush" | "camera" | "setCamera" | "uploadCamera"
>

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

export const fixtureVapidKey = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"

export function createFixturePush(persistent = true): PushCameraApi {
  let browsers: PushBrowser[] = [
    {
      id: "ps_phone",
      endpoint: "https://push.example.dev/phone",
      label: "Safari on iPhone",
      createdAt: "2026-11-30T08:00:00Z",
      sentAt: "2026-12-03T19:12:00Z",
      failures: 0,
    },
  ]
  const cameras = new Map<string, DeviceCamera>()
  const cameraOf = (id: string): DeviceCamera => cameras.get(id) ?? { available: true, source: "bars", inUse: false }
  let n = 0
  return {
    async push() {
      await delay()
      return { publicKey: fixtureVapidKey, persistent, subscriptions: structuredClone(browsers) }
    },
    async subscribePush(input) {
      await delay()
      if (!input.endpoint.startsWith("https://"))
        throw new ApiError(422, "push: invalid subscription: endpoint must be https")
      const known = browsers.find((b) => b.endpoint === input.endpoint)
      const browser: PushBrowser = known ?? {
        id: `ps_${++n}`,
        endpoint: input.endpoint,
        label: input.label || "Browser",
        createdAt: new Date().toISOString(),
        failures: 0,
      }
      browsers = [...browsers.filter((b) => b.endpoint !== input.endpoint), browser]
      return structuredClone(browser)
    },
    async unsubscribePush(id) {
      await delay()
      if (!browsers.some((b) => b.id === id)) throw new ApiError(404, "push: no such subscription")
      browsers = browsers.filter((b) => b.id !== id)
    },
    async testPush() {
      await delay(300)
      const sentAt = new Date().toISOString()
      browsers = browsers.map((b) => ({ ...b, sentAt }))
      return { sent: browsers.length, dropped: 0, failed: 0 }
    },
    async camera(id) {
      await delay()
      return structuredClone(cameraOf(id))
    },
    async setCamera(id, source) {
      await delay()
      const c: DeviceCamera = { ...cameraOf(id), source, file: undefined, mediaId: undefined }
      cameras.set(id, c)
      return structuredClone(c)
    },
    async uploadCamera(id, file) {
      await delay(300)
      if (!file.type.startsWith("image/") && !file.type.startsWith("video/"))
        throw new ApiError(415, "the camera takes an image/* or video/* file")
      const c: DeviceCamera = { ...cameraOf(id), source: "file", file: file.name, mediaId: `upload-${file.size}` }
      cameras.set(id, c)
      return structuredClone(c)
    },
  }
}
