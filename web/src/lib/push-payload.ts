export type PushPayload = { kind: string; title: string; body: string; url: string; tag?: string }

export function safePath(url: unknown): string {
  if (typeof url !== "string" || !url.startsWith("/") || url.startsWith("//") || url.includes("\\")) return "/"
  const base = "https://molo.invalid"
  return new URL(url, base).origin === base ? url : "/"
}

export function parsePayload(text: string | null | undefined): PushPayload {
  let raw: Record<string, unknown> = {}
  try {
    const v: unknown = JSON.parse(text ?? "")
    if (v && typeof v === "object") raw = v as Record<string, unknown>
  } catch {
    raw = {}
  }
  const str = (v: unknown) => (typeof v === "string" ? v : "")
  return {
    kind: str(raw.kind) || "notification",
    title: str(raw.title) || "Molo",
    body: str(raw.body),
    url: safePath(raw.url),
    tag: str(raw.tag) || undefined,
  }
}
