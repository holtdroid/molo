import { describe, expect, test } from "bun:test"
import {
  browserLabel,
  bytesToUrlBase64,
  pushSync,
  subscribeInput,
  urlBase64ToBytes,
  type LocalSubscription,
} from "./push"

const key = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"

test("base64url round trip", () => {
  const bytes = urlBase64ToBytes(key)
  expect(bytes.length).toBe(65)
  expect(bytes[0]).toBe(4)
  expect(bytesToUrlBase64(bytes.buffer)).toBe(key)
  expect(bytesToUrlBase64(null)).toBe("")
})

describe("browserLabel", () => {
  test.each([
    ["Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0", "Firefox on Linux"],
    [
      "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1",
      "Safari on iOS",
    ],
    [
      "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36",
      "Chrome on a phone",
    ],
    [
      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0",
      "Edge on Windows",
    ],
    ["curl/8", "Browser"],
  ])("%s", (ua, want) => expect(browserLabel(ua)).toBe(want))
})

describe("pushSync", () => {
  const local: LocalSubscription = { endpoint: "https://push.example.dev/a", key, p256dh: "p", auth: "a" }
  const sub = { id: "ps_1", endpoint: local.endpoint, label: "x", createdAt: "2026-12-04T00:00:00Z", failures: 0 }
  test.each<[string, Parameters<typeof pushSync>[0], LocalSubscription | null, string]>([
    ["no local subscription", { publicKey: key, persistent: true, subscriptions: [] }, null, "none"],
    ["known", { publicKey: key, persistent: true, subscriptions: [sub] }, local, "none"],
    ["new server key", { publicKey: "other", persistent: true, subscriptions: [sub] }, local, "resubscribe"],
    ["removed elsewhere", { publicKey: key, persistent: true, subscriptions: [] }, local, "drop"],
    ["memory restart", { publicKey: key, persistent: false, subscriptions: [] }, local, "register"],
  ])("%s", (_, state, l, want) => expect(pushSync(state, l)).toBe(want as never))
})

test("subscribeInput", () => {
  expect(
    subscribeInput({ endpoint: "https://push.example.dev/a", key, p256dh: "p", auth: "a" }, "Firefox on Linux"),
  ).toEqual({
    endpoint: "https://push.example.dev/a",
    keys: { p256dh: "p", auth: "a" },
    label: "Firefox on Linux",
  })
})
