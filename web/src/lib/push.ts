import type { PushState, PushSubscribeInput } from "@/api/types"

export type PushSync = "none" | "register" | "resubscribe" | "drop"

export function urlBase64ToBytes(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s
    .replace(/-/g, "+")
    .replace(/_/g, "/")
    .padEnd(Math.ceil(s.length / 4) * 4, "=")
  const bin = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(bin.length))
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export function bytesToUrlBase64(b: ArrayBuffer | null | undefined): string {
  if (!b) return ""
  let bin = ""
  for (const c of new Uint8Array(b)) bin += String.fromCharCode(c)
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")
}

export function browserLabel(ua: string): string {
  const browser = /Edg\//.test(ua)
    ? "Edge"
    : /Firefox\//.test(ua)
      ? "Firefox"
      : /Chrome\//.test(ua)
        ? "Chrome"
        : /Safari\//.test(ua)
          ? "Safari"
          : "Browser"
  const system = /iPhone|iPad/.test(ua)
    ? "iOS"
    : /Mobile/.test(ua)
      ? "a phone"
      : /Mac OS X/.test(ua)
        ? "macOS"
        : /Windows/.test(ua)
          ? "Windows"
          : /Linux/.test(ua)
            ? "Linux"
            : ""
  return system ? `${browser} on ${system}` : browser
}

export type LocalSubscription = { endpoint: string; key: string; p256dh: string; auth: string }

export function pushSync(
  state: Pick<PushState, "publicKey" | "persistent" | "subscriptions">,
  local: LocalSubscription | null,
): PushSync {
  if (!local) return "none"
  if (local.key !== state.publicKey) return "resubscribe"
  if (!state.subscriptions.some((s) => s.endpoint === local.endpoint)) return state.persistent ? "drop" : "register"
  return "none"
}

export function subscribeInput(local: LocalSubscription, label: string): PushSubscribeInput {
  return { endpoint: local.endpoint, keys: { p256dh: local.p256dh, auth: local.auth }, label }
}

export function pushSupported(): boolean {
  return (
    typeof navigator !== "undefined" &&
    "serviceWorker" in navigator &&
    typeof window !== "undefined" &&
    "PushManager" in window &&
    "Notification" in window
  )
}

function toLocal(sub: PushSubscription): LocalSubscription {
  return {
    endpoint: sub.endpoint,
    key: bytesToUrlBase64(sub.options.applicationServerKey),
    p256dh: bytesToUrlBase64(sub.getKey("p256dh")),
    auth: bytesToUrlBase64(sub.getKey("auth")),
  }
}

async function registration(): Promise<ServiceWorkerRegistration> {
  await navigator.serviceWorker.register("/sw.js", { scope: "/" })
  return navigator.serviceWorker.ready
}

export async function localSubscription(): Promise<LocalSubscription | null> {
  if (!pushSupported()) return null
  const reg = await navigator.serviceWorker.getRegistration("/")
  const sub = await reg?.pushManager.getSubscription()
  return sub ? toLocal(sub) : null
}

export async function subscribeBrowser(publicKey: string): Promise<LocalSubscription> {
  if ((await Notification.requestPermission()) !== "granted") {
    throw new Error("The browser blocks notifications for this site. Allow them in its site settings.")
  }
  const reg = await registration()
  const existing = await reg.pushManager.getSubscription()
  if (existing && bytesToUrlBase64(existing.options.applicationServerKey) === publicKey) return toLocal(existing)
  await existing?.unsubscribe()
  const sub = await reg.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: urlBase64ToBytes(publicKey),
  })
  return toLocal(sub)
}

export async function unsubscribeBrowser(): Promise<void> {
  if (!pushSupported()) return
  const reg = await navigator.serviceWorker.getRegistration("/")
  await (await reg?.pushManager.getSubscription())?.unsubscribe()
}
