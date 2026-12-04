import { parsePayload, safePath } from "@/lib/push-payload"

type Client = { url: string; focus(): Promise<unknown>; navigate(url: string): Promise<unknown> }
type ExtendableEvent = Event & { waitUntil(p: Promise<unknown>): void }
type PushEvent = ExtendableEvent & { data: { text(): string } | null }
type NotificationEvent = ExtendableEvent & { notification: { data: unknown; close(): void } }
type Scope = {
  location: Location
  registration: { showNotification(title: string, options: Record<string, unknown>): Promise<void> }
  clients: {
    matchAll(o: { type: "window"; includeUncontrolled: boolean }): Promise<Client[]>
    openWindow(url: string): Promise<unknown>
    claim(): Promise<void>
  }
  skipWaiting(): Promise<void>
  addEventListener(type: string, listener: (e: never) => void): void
}

const sw = globalThis as unknown as Scope

sw.addEventListener("install", () => void sw.skipWaiting())
sw.addEventListener("activate", (e: ExtendableEvent) => e.waitUntil(sw.clients.claim()))

sw.addEventListener("push", (e: PushEvent) => {
  const m = parsePayload(e.data?.text())
  e.waitUntil(
    sw.registration.showNotification(m.title, {
      body: m.body,
      tag: m.tag,
      icon: "/favicon.svg",
      data: { url: m.url },
      requireInteraction: m.kind === "approval" || m.kind === "prompt",
    }),
  )
})

sw.addEventListener("notificationclick", (e: NotificationEvent) => {
  e.notification.close()
  const data = e.notification.data as { url?: unknown } | null
  const url = new URL(safePath(data?.url), sw.location.origin).href
  e.waitUntil(
    sw.clients.matchAll({ type: "window", includeUncontrolled: true }).then(async (list) => {
      const open = list.find((c) => new URL(c.url).origin === sw.location.origin)
      const shown = open
        ? await open
            .focus()
            .then(() => open.navigate(url))
            .then(
              () => true,
              () => false,
            )
        : false
      if (!shown) await sw.clients.openWindow(url)
    }),
  )
})
