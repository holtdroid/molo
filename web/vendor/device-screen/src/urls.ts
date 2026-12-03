export type ScreenStream = "scrcpy" | "audio"

type Origin = { protocol: string; host: string }

export function agentSocketURL(agentBase: string, stream: ScreenStream, origin: Origin) {
  const url = new URL(`${agentBase.replace(/\/+$/, "")}/display/${stream}`, `${origin.protocol}//${origin.host}`)
  if (url.protocol === "https:") url.protocol = "wss:"
  else if (url.protocol === "http:") url.protocol = "ws:"
  return url.toString()
}

export function agentHTTPURL(agentBase: string, path: string) {
  return `${agentBase.replace(/\/+$/, "")}${path}`
}

export function authHeaders(token: string | undefined): Record<string, string> {
  return token ? { Authorization: `Bearer ${token}` } : {}
}
