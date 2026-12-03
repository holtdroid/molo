import type { ReactNode } from "react"
import { Molo, Wordmark } from "@/components/molo"

export function AuthLayout({
  title,
  subtitle,
  children,
}: {
  title: string
  subtitle?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="flex min-h-screen items-center justify-center bg-background px-4 py-12">
      <main className="flex w-full max-w-[420px] flex-col gap-6">
        <Wordmark className="self-center" />
        <div className="flex flex-col items-center gap-4 rounded-3xl border border-border bg-card px-8 py-8 shadow-float">
          <Molo pose="wave" size={88} />
          <div className="flex flex-col items-center gap-1 text-center">
            <h1 className="m-0 text-2xl font-bold">{title}</h1>
            {subtitle && <p className="m-0 text-[15px] text-muted-foreground">{subtitle}</p>}
          </div>
          <div className="flex w-full flex-col gap-4">{children}</div>
        </div>
      </main>
    </div>
  )
}
