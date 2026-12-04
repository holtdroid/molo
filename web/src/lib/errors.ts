import { ApiError } from "@/api/api"

export type ErrorBody = {
  title?: string
  detail?: string
  errors?: readonly { message?: string; location?: string }[] | null
}

const unreachable = "Can't reach the server. Check your connection and try again."
const serverError = "The server hit an error. Check that molo provider is running and look at the server's logs."

const fallback: Record<number, string> = {
  0: unreachable,
  400: "The server didn't understand the request.",
  401: "Your sign-in has expired. Sign in again.",
  403: "This needs a fresh sign-in.",
  404: "It isn't there any more.",
  409: "That conflicts with the current state. Refresh and try again.",
  410: "This link has expired or was already used.",
  413: "That's too large.",
  422: "Some of the values aren't valid.",
  429: "Too many attempts. Wait a minute and try again.",
  500: serverError,
  501: "The device provider on this server can't keep devices. Point provider.url at molo provider.",
  502: "The server can't reach the device right now. Try again in a moment.",
  503: "The server is busy or restarting. Try again in a moment.",
  504: "The server took too long to answer. Try again in a moment.",
  507: "The server is running out of disk space for snapshots. Delete old snapshots or free space on the host, then try again.",
}

export const noSlotDetail = /no free slot/i
const notRunningDetail = /not running/i

export function noSlotMessage(total?: number): string {
  const slots =
    total === undefined ? "All slots are busy" : `All ${total} ${total === 1 ? "slot is" : "slots are"} busy`
  return `${slots} — put a device to sleep or raise MOLO_SLOTS.`
}

function sentence(text: string): string {
  const t = text
    .trim()
    .replace(/^[a-z]+: /, "")
    .replace(/^invalid device: /, "")
  if (!t) return t
  const s = t.charAt(0).toUpperCase() + t.slice(1)
  return /[.!?]$/.test(s) ? s : `${s}.`
}

function readable(text: string | undefined): string | undefined {
  if (!text) return undefined
  const t = text.trim()
  if (t.length > 240 || /^[[{<]/.test(t) || /^(internal server error|unexpected error occurred)$/i.test(t))
    return undefined
  return t
}

function field(location: string | undefined): string {
  const name = location?.split(".").at(-1) ?? ""
  return name ? `${name.charAt(0).toUpperCase()}${name.slice(1)}: ` : ""
}

export function apiMessage(status: number, body?: ErrorBody | string): string {
  const b = typeof body === "string" ? { detail: body } : (body ?? {})
  const detail = readable(b.detail)
  if (status === 409 && detail && noSlotDetail.test(detail)) return noSlotMessage()
  if (status === 409 && detail && notRunningDetail.test(detail)) return "The device is asleep. Wake it first."
  const first = status === 422 ? b.errors?.[0] : undefined
  if (first) {
    const message = readable(first.message)
    if (message) return sentence(`${field(first.location)}${message}`)
  }
  if (status >= 500 || status === 0) return fallback[status] ?? serverError
  if (detail && !/^(not found|conflict|bad request|forbidden|unauthorized|unprocessable entity)$/i.test(detail)) {
    return sentence(detail)
  }
  return fallback[status] ?? `The server answered ${status}.`
}

export function errorMessage(e: unknown, slots?: number): string {
  if (e instanceof ApiError) {
    if (slots !== undefined && e.status === 409 && e.message === noSlotMessage()) return noSlotMessage(slots)
    return e.message
  }
  if (e instanceof DOMException && e.name === "NotAllowedError") return "The passkey prompt was closed or timed out."
  if (e instanceof TypeError) return unreachable
  if (e instanceof Error && readable(e.message)) return sentence(e.message)
  return "Something went wrong. Try again."
}
