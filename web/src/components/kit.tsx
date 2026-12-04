import type { UseQueryResult } from "@tanstack/react-query"
import { LockIcon } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import { errorMessage } from "@/lib/errors"

export const tap = "h-11 rounded-xl px-[18px] text-[15px] font-semibold gap-2 [&_svg:not([class*='size-'])]:size-5"
export const icon = { strokeWidth: 1.75, "aria-hidden": true } as const

export function SectionLabel({ className, ...props }: ComponentProps<"h2">) {
  return (
    <h2
      className={cn("m-0 text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase", className)}
      {...props}
    />
  )
}

export function Panel({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("rounded-2xl border border-border bg-card p-4 sm:p-5", className)} {...props} />
}

export type Tone = "neutral" | "ok" | "warn" | "danger" | "agent" | "accent" | "ink"

const tones: Record<Tone, string> = {
  neutral: "bg-surface-2 text-muted-foreground",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
  agent: "bg-agent-soft text-agent",
  accent: "bg-primary-soft text-primary",
  ink: "bg-foreground text-background font-semibold",
}

const dots: Record<Tone, string> = {
  neutral: "bg-muted-foreground",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  agent: "bg-agent",
  accent: "bg-primary",
  ink: "bg-background",
}

export function Pill({
  tone = "neutral",
  dot = false,
  className,
  children,
  ...props
}: ComponentProps<"span"> & { tone?: Tone; dot?: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2.5 py-[3px] text-[13px] font-medium whitespace-nowrap",
        tones[tone],
        className,
      )}
      {...props}
    >
      {dot && <span className={cn("size-1.5 rounded-full", dots[tone])} />}
      {children}
    </span>
  )
}

export function Meter({ value, tone = "accent", label }: { value: number; tone?: "accent" | "agent"; label: string }) {
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value)}
      className="h-1.5 rounded-full bg-surface-2"
    >
      <div
        className={cn("h-1.5 rounded-full", tone === "agent" ? "bg-agent" : "bg-primary")}
        style={{ width: `${Math.min(100, Math.max(0, value))}%` }}
      />
    </div>
  )
}

export function PageHeader({
  title,
  subtitle,
  actions,
  breadcrumb,
}: {
  title: ReactNode
  subtitle?: ReactNode
  actions?: ReactNode
  breadcrumb?: ReactNode
}) {
  return (
    <header className="flex flex-wrap items-center justify-between gap-4">
      <div className="flex min-w-0 flex-col gap-1">
        {breadcrumb}
        <h1 className="m-0 text-2xl font-bold">{title}</h1>
        {subtitle && <p className="m-0 text-[13px] text-muted-foreground">{subtitle}</p>}
      </div>
      {actions && <div className="flex flex-wrap gap-2.5">{actions}</div>}
    </header>
  )
}

export function Mono({ className, ...props }: ComponentProps<"span">) {
  return <span className={cn("font-mono", className)} {...props} />
}

export function EnvLock({ children = "Set by environment" }: { children?: ReactNode }) {
  return (
    <Pill tone="neutral">
      <LockIcon className="size-3.5" {...icon} />
      {children}
    </Pill>
  )
}

export function Muted({ className, ...props }: ComponentProps<"p">) {
  return <p className={cn("m-0 text-[13px] text-muted-foreground", className)} {...props} />
}

export function QueryView<T>({
  query,
  children,
  fallback,
}: {
  query: UseQueryResult<T>
  children: (data: T) => ReactNode
  fallback?: ReactNode
}) {
  if (query.isPending) return fallback ?? <Skeleton className="h-40 w-full rounded-2xl" />
  if (query.isError) {
    return (
      <Panel role="alert" className="border-danger/30 bg-danger-soft text-danger">
        Couldn't load this. {errorMessage(query.error)}
      </Panel>
    )
  }
  return <>{children(query.data)}</>
}
