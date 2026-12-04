import type { ReactNode } from "react"
import { createFixtureApi } from "@/api/fixtures"

export const fixtures = createFixtureApi()

export const text = {
  short: "Ok",
  name: "Pixel-ish 6.1″",
  long: "Greenleaf Market: activate every weekly promotion, including the ones behind the loyalty card and the coupon tab, then report which still need a code",
  word: "molo1qx7v0s9y8k2w3h4j5n6m7p8r9t0u1v2w3x4y5z6a7b8c9d0e1f2g3h4",
}

export function many<T>(count: number, make: (i: number) => T): T[] {
  return Array.from({ length: count }, (_, i) => make(i))
}

export function Narrow({ width = 320, children }: { width?: number; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-3 border-r border-dashed border-border pr-3" style={{ width }}>
      {children}
    </div>
  )
}

export function Stack({ children }: { children: ReactNode }) {
  return <div className="flex flex-col items-start gap-4">{children}</div>
}

export const pending = { isPending: true, isError: false, error: null, data: undefined } as const
export const failed = {
  isPending: false,
  isError: true,
  error: new Error("Server answered 503: the provider is restarting"),
  data: undefined,
} as const
export function loaded<T>(data: T) {
  return { isPending: false, isError: false, error: null, data } as const
}
