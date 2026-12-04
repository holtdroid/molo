import { motion } from "motion/react"
import { SendIcon } from "lucide-react"
import { useState } from "react"
import type { AgentEvent, AgentTask } from "@/api/types"
import { Empty, icon, Muted, Pill, tap } from "@/components/kit"
import { Presence, presenceItem } from "@/components/motion"
import { ToolCall, TaskStatusPill } from "@/components/agent-task"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { isActive, taskMeta, timeline } from "@/lib/agent"
import { cn } from "@/lib/utils"

export type ChatTurn = { task: AgentTask; events: AgentEvent[] }

const NONE = "none"

function Reply({ turn, onOpen }: { turn: ChatTurn; onOpen?: (id: string) => void }) {
  const { task, events } = turn
  const items = timeline(events).filter((i) => i.kind === "text" || i.kind === "tool" || i.kind === "error")
  const texts = items.filter((i) => i.kind === "text")
  const showAnswer = task.answer && !texts.some((i) => i.kind === "text" && i.text.trim() === task.answer?.trim())
  return (
    <div className="flex max-w-[min(100%,70ch)] min-w-0 flex-col gap-2 self-start rounded-2xl border border-border bg-card p-3 sm:p-4">
      <div className="flex flex-wrap items-center gap-2">
        <Pill tone="agent">Agent</Pill>
        {task.status !== "ok" && <TaskStatusPill status={task.status} position={task.position} />}
        {task.status === "queued" && !task.position && <Muted>Waiting in the queue…</Muted>}
        {task.status === "running" && items.length === 0 && <Muted>Thinking…</Muted>}
      </div>
      {items.map((item) =>
        item.kind === "tool" ? (
          <ToolCall key={item.key} item={item} compact />
        ) : (
          <p
            key={item.key}
            className={cn(
              "m-0 [overflow-wrap:anywhere] whitespace-pre-wrap",
              item.kind === "error" && "text-[14px] text-danger",
            )}
          >
            {item.text}
          </p>
        ),
      )}
      {showAnswer && <p className="m-0 [overflow-wrap:anywhere] whitespace-pre-wrap">{task.answer}</p>}
      {task.error && (
        <p role="alert" className="m-0 text-[14px] [overflow-wrap:anywhere] text-danger">
          {task.error}
        </p>
      )}
      {!isActive(task.status) && (
        <div className="flex flex-wrap items-center gap-2">
          <Muted>{taskMeta(task)}</Muted>
          {onOpen && (
            <Button variant="link" className="h-auto p-0 text-[13px]" onClick={() => onOpen(task.id)}>
              Details
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

export function AgentChat({
  turns,
  devices,
  device,
  onDevice,
  onSend,
  onOpen,
  onClear,
  sending = false,
  busy = false,
  error,
  disabledReason,
}: {
  turns: ChatTurn[]
  devices: { id: string; name: string }[]
  device: string | undefined
  onDevice: (id: string | undefined) => void
  onSend: (prompt: string) => void
  onOpen?: (id: string) => void
  onClear?: () => void
  sending?: boolean
  busy?: boolean
  error?: string
  disabledReason?: string
}) {
  const [prompt, setPrompt] = useState("")
  const blocked = Boolean(disabledReason) || sending || busy
  const send = () => {
    const p = prompt.trim()
    if (!p || blocked) return
    onSend(p)
    setPrompt("")
  }
  const name = devices.find((d) => d.id === device)?.name
  return (
    <div className="flex flex-col gap-4">
      {turns.length === 0 ? (
        <Empty title="Ask the built-in agent">
          Without a device it answers from what you write, with no tools. Pick a device and it can look at the screen
          and act through MCP, within the access set in Settings. Every step is in History.
        </Empty>
      ) : (
        <ol aria-label="Conversation" className="relative m-0 flex list-none flex-col gap-3 p-0">
          <Presence>
            {turns.map((t) => (
              <motion.li {...presenceItem} key={t.task.id} className="flex flex-col gap-3">
                <div className="flex max-w-[min(100%,70ch)] min-w-0 flex-col gap-1 self-end rounded-2xl bg-primary-soft p-3 sm:p-4">
                  <p className="m-0 [overflow-wrap:anywhere] whitespace-pre-wrap">{t.task.prompt}</p>
                  {t.task.device && (
                    <span className="text-[13px] text-muted-foreground">
                      on {devices.find((d) => d.id === t.task.device)?.name ?? t.task.device}
                    </span>
                  )}
                </div>
                <Reply turn={t} onOpen={onOpen} />
              </motion.li>
            ))}
          </Presence>
        </ol>
      )}
      <form
        className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-3 sm:p-4"
        onSubmit={(e) => {
          e.preventDefault()
          send()
        }}
      >
        <Label htmlFor="agent-prompt" className="sr-only">
          Message
        </Label>
        <Textarea
          id="agent-prompt"
          value={prompt}
          maxLength={8000}
          rows={2}
          placeholder={turns.length ? "Ask a follow-up…" : "Ask the agent…"}
          onChange={(e) => setPrompt(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault()
              send()
            }
          }}
          className="min-h-20 rounded-xl text-[15px]"
        />
        <div className="flex flex-wrap items-center gap-2">
          <Select value={device ?? NONE} onValueChange={(v) => onDevice(v === NONE ? undefined : v)}>
            <SelectTrigger aria-label="Device" className="h-11 min-w-0 flex-[1_1_200px] rounded-xl sm:flex-none">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>No device · answer only</SelectItem>
              {devices.map((d) => (
                <SelectItem key={d.id} value={d.id}>
                  Act on {d.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="ml-auto flex gap-2">
            {onClear && turns.length > 0 && (
              <Button type="button" variant="ghost" className={tap} onClick={onClear} disabled={busy}>
                New chat
              </Button>
            )}
            <Button type="submit" className={tap} disabled={blocked || prompt.trim() === ""}>
              <SendIcon {...icon} />
              Send
            </Button>
          </div>
        </div>
        {name && <Muted>The agent may tap, type and open apps on {name}. You can stop it from the Live tab.</Muted>}
        {busy && !sending && <Muted>Waiting for the answer before the next message.</Muted>}
        {disabledReason && <Muted>{disabledReason}</Muted>}
        {error && (
          <Muted role="alert" className="text-danger">
            {error}
          </Muted>
        )}
      </form>
    </div>
  )
}
