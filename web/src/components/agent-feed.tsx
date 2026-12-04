import { motion } from "motion/react"
import type { AgentNote } from "@/api/types"
import { Presence, presenceItem } from "@/components/motion"
import { cn } from "@/lib/utils"

export function AgentFeed({ notes, current }: { notes: AgentNote[]; current?: number }) {
  const active = current ?? notes.length
  return (
    <ol aria-label="Agent activity" className="relative m-0 flex list-none flex-col gap-3 p-0">
      <Presence>
        {notes.map((n, i) => {
          const step = i + 1
          const now = step === active
          return (
            <motion.li {...presenceItem} key={`${n.at}-${step}`} className="flex gap-3">
              <span
                className={cn(
                  "flex size-6 flex-none items-center justify-center rounded-full text-[12px] font-semibold",
                  now ? "bg-agent text-agent-foreground" : "bg-agent-soft text-agent",
                )}
              >
                {step}
              </span>
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <div className="flex items-baseline justify-between gap-2">
                  <span className="min-w-0 text-[15px] break-words">{n.note}</span>
                  <span className="flex-none font-mono text-[12px] text-muted-foreground">{now ? "now" : n.at}</span>
                </div>
                <code className="font-mono text-[13px] break-words text-agent">{n.action}</code>
              </div>
            </motion.li>
          )
        })}
      </Presence>
    </ol>
  )
}
