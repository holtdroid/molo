import { AnimatePresence, LayoutGroup, MotionConfig, motion, type HTMLMotionProps } from "motion/react"
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from "react"
import { cn } from "@/lib/utils"
import { duration, ease, fade, spring, tickDirection } from "./tokens"

export function MotionProvider({ children }: { children: ReactNode }) {
  return (
    <MotionConfig reducedMotion="user" transition={spring.ui}>
      {children}
    </MotionConfig>
  )
}

export const presenceItem = {
  layout: "position",
  initial: { opacity: 0, scale: 0.98, y: 4 },
  animate: { opacity: 1, scale: 1, y: 0 },
  exit: { opacity: 0, scale: 0.98, transition: { duration: duration.fast, ease: ease.out } },
  transition: spring.ui,
} as const satisfies HTMLMotionProps<"div">

export function Presence({ children }: { children: ReactNode }) {
  return (
    <AnimatePresence initial={false} mode="popLayout">
      {children}
    </AnimatePresence>
  )
}

export function PresenceItem(props: HTMLMotionProps<"div">) {
  return <motion.div {...presenceItem} {...props} />
}

export function IndicatorGroup({ children }: { children: ReactNode }) {
  return <LayoutGroup id={useId()}>{children}</LayoutGroup>
}

export function Indicator({ className, id = "indicator" }: { className?: string; id?: string }) {
  return (
    <motion.span
      layoutId={id}
      aria-hidden
      transition={spring.ui}
      className={cn("pointer-events-none absolute inset-0 -z-10", className)}
    />
  )
}

export function Crossfade({
  stateKey,
  children,
  className,
}: {
  stateKey: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn("grid", className)}>
      <AnimatePresence initial={false}>
        <motion.div
          key={stateKey}
          className="col-start-1 row-start-1 min-w-0"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={fade}
        >
          {children}
        </motion.div>
      </AnimatePresence>
    </div>
  )
}

export function AutoHeight({ children, className }: { children: ReactNode; className?: string }) {
  const inner = useRef<HTMLDivElement>(null)
  const [height, setHeight] = useState<number | "auto">("auto")
  useLayoutEffect(() => {
    const el = inner.current
    if (!el || typeof ResizeObserver === "undefined") return undefined
    const ro = new ResizeObserver(() => setHeight(el.offsetHeight))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return (
    <motion.div
      className={cn("overflow-clip [overflow-clip-margin:8px]", className)}
      initial={false}
      animate={{ height }}
      transition={spring.ui}
    >
      <div ref={inner}>{children}</div>
    </motion.div>
  )
}

export function Collapse({ open, children, className }: { open: boolean; children: ReactNode; className?: string }) {
  return (
    <AnimatePresence initial={false}>
      {open && (
        <motion.div
          key="collapse"
          className={cn("overflow-clip [overflow-clip-margin:8px]", className)}
          initial={{ height: 0, opacity: 0 }}
          animate={{ height: "auto", opacity: 1 }}
          exit={{ height: 0, opacity: 0 }}
          transition={spring.ui}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  )
}

const tickVariants = {
  enter: (dir: number) => ({ opacity: 0, y: dir >= 0 ? "40%" : "-40%" }),
  center: { opacity: 1, y: "0%" },
  exit: (dir: number) => ({ opacity: 0, y: dir >= 0 ? "-40%" : "40%" }),
}

export function Tick({
  value,
  children,
  className,
}: {
  value: string | number
  children?: ReactNode
  className?: string
}) {
  const [seen, setSeen] = useState({ value, dir: 0 })
  if (seen.value !== value) setSeen({ value, dir: tickDirection(seen.value, value) })
  return (
    <span className={cn("inline-grid overflow-clip tabular-nums", className)}>
      <AnimatePresence initial={false} custom={seen.dir}>
        <motion.span
          key={String(value)}
          custom={seen.dir}
          variants={tickVariants}
          initial="enter"
          animate="center"
          exit="exit"
          transition={spring.snappy}
          className="col-start-1 row-start-1"
        >
          {children ?? value}
        </motion.span>
      </AnimatePresence>
    </span>
  )
}

export function Pop({ show, children, className }: { show: boolean; children: ReactNode; className?: string }) {
  return (
    <AnimatePresence initial={false}>
      {show && (
        <motion.span
          key="pop"
          className={cn("inline-flex", className)}
          initial={{ opacity: 0, scale: 0.6 }}
          animate={{ opacity: 1, scale: 1 }}
          exit={{ opacity: 0, scale: 0.6, transition: { duration: duration.fast } }}
          transition={spring.pop}
        >
          {children}
        </motion.span>
      )}
    </AnimatePresence>
  )
}

export function RouteTransition({
  routeKey,
  children,
  className,
}: {
  routeKey: string
  children: ReactNode
  className?: string
}) {
  const [firstKey, setFirstKey] = useState<string | null>(routeKey)
  if (firstKey !== null && firstKey !== routeKey) setFirstKey(null)
  return (
    <motion.div
      key={routeKey}
      className={className}
      initial={firstKey === null ? { opacity: 0, y: 6 } : false}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: duration.base, ease: ease.out }}
    >
      {children}
    </motion.div>
  )
}
