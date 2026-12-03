export type ApiMode = "fixtures" | "http"

export function apiMode(env: { DEV: boolean; VITE_MOLO_API?: string }): ApiMode {
  if (env.VITE_MOLO_API === "fixtures" || env.VITE_MOLO_API === "http") return env.VITE_MOLO_API
  return env.DEV ? "fixtures" : "http"
}
