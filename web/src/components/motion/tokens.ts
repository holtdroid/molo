import type { Transition } from "motion/react"

export const duration = { instant: 0.08, fast: 0.14, base: 0.18, slow: 0.26 } as const

export const ease = {
  out: [0.2, 0, 0, 1],
  inOut: [0.4, 0, 0.2, 1],
} as const

export const spring = {
  ui: { type: "spring", duration: 0.28, bounce: 0 },
  snappy: { type: "spring", duration: 0.2, bounce: 0 },
  pop: { type: "spring", duration: 0.3, bounce: 0.18 },
} as const satisfies Record<string, Transition>

export const fade: Transition = { duration: duration.fast, ease: ease.out }

export const maxStagger = 0.15

export function stagger(index: number, count: number, step = 0.03): number {
  if (count <= 1 || index <= 0) return 0
  const each = Math.min(step, maxStagger / (count - 1))
  return Math.min(index, count - 1) * each
}

export function tickDirection(from: string | number, to: string | number): -1 | 0 | 1 {
  if (from === to) return 0
  const a = typeof from === "number" ? from : Number.parseFloat(from)
  const b = typeof to === "number" ? to : Number.parseFloat(to)
  if (Number.isNaN(a) || Number.isNaN(b)) return 1
  return b > a ? 1 : -1
}

const masterDetail = new Set(["skills", "tasks", "agent"])

export function routeKey(pathname: string): string {
  const parts = pathname.split("/").filter(Boolean)
  const head = parts[0] ?? ""
  return masterDetail.has(head) ? head : parts.join("/")
}
