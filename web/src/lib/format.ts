export function shortId(id: string): string {
  if (id.length <= 16) return id
  return `${id.slice(0, 9)}…${id.slice(-5)}`
}

export function formatUptime(seconds: number): { main: string; rest: string } {
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return { main: `${days} ${days === 1 ? "day" : "days"}`, rest: `${hours} h` }
  if (hours > 0) return { main: `${hours} h`, rest: `${minutes} min` }
  return { main: `${minutes} min`, rest: "" }
}

export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds))
  if (s < 60) return `${s} s`
  const m = Math.floor(s / 60)
  return `${m} m ${String(s % 60).padStart(2, "0")} s`
}

export function clampPercent(value: number): number {
  return Number.isFinite(value) ? Math.min(100, Math.max(0, value)) : 0
}

export function percent(current: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((current / total) * 100)))
}

export function formatNumber(n: number): string {
  return n.toLocaleString("en-US")
}

export function formatDate(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" })
}

const two = (n: number) => String(n).padStart(2, "0")

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return `${formatDate(iso)}, ${two(d.getUTCHours())}:${two(d.getUTCMinutes())} UTC`
}

export function formatBytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"]
  let i = 0
  let v = n
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${i === 0 || v >= 10 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}
