import type { Meta, StoryObj } from "@storybook/react-vite"
import { useState } from "react"
import { fixtureAgentEvents, fixtureAgentTasks } from "@/api/fixture-builtin-agent"
import type { AgentTask } from "@/api/types"
import { AgentChat, type ChatTurn } from "@/components/agent-chat"
import { Narrow, many, text } from "../sample"

const now = Date.parse("2026-12-04T12:00:00Z")
const tasks = fixtureAgentTasks(now)
const devices = [
  { id: "pixel-ish", name: "Pixel-ish 6.1″" },
  { id: "tablet", name: "Tablet 11″" },
]
const answered: ChatTurn = { task: tasks[3] as AgentTask, events: [] }
const acting: ChatTurn = {
  task: { ...(tasks[0] as AgentTask), kind: "owner", requestedBy: "owner", requester: "owner" },
  events: fixtureAgentEvents(tasks[0]!.id, now),
}
const queued: ChatTurn = { task: tasks[2] as AgentTask, events: [] }

const noop = () => undefined
const base = { devices, device: undefined, onDevice: noop, onSend: noop, onOpen: noop, onClear: noop }

const meta = { title: "Agent/Chat", component: AgentChat, args: { ...base, turns: [answered, acting] } } satisfies Meta<
  typeof AgentChat
>
export default meta
type Story = StoryObj<typeof meta>

export const Conversation: Story = { args: { busy: true } }

export const Empty: Story = { args: { turns: [] } }

export const Queued: Story = { args: { turns: [answered, queued], busy: true } }

export const Failed: Story = {
  args: {
    turns: [{ task: tasks[4] as AgentTask, events: [] }],
    error: "agent_budget: the server's monthly budget is used up",
  },
}

export const Off: Story = {
  args: { turns: [], disabledReason: "The built-in agent is off. Switch it on in Settings → AI." },
}

export const LongText: Story = {
  render: () => (
    <Narrow>
      <AgentChat
        {...base}
        turns={[
          {
            task: {
              ...(tasks[3] as AgentTask),
              prompt: `${text.long} ${text.word}`,
              answer: `${text.word} ${text.long}`,
            },
            events: [],
          },
          { task: { ...(tasks[3] as AgentTask), id: "short", prompt: text.short, answer: text.short }, events: [] },
        ]}
      />
    </Narrow>
  ),
}

export const ManyTurns: Story = {
  args: { turns: many(40, (i) => ({ ...answered, task: { ...answered.task, id: `c${i}`, prompt: `Question ${i}` } })) },
}

function Interactive() {
  const [device, setDevice] = useState<string | undefined>()
  const [turns, setTurns] = useState<ChatTurn[]>([])
  return (
    <AgentChat
      {...base}
      device={device}
      onDevice={setDevice}
      turns={turns}
      onClear={() => setTurns([])}
      onSend={(prompt) =>
        setTurns((t) => [...t, { task: { ...answered.task, id: `i${t.length}`, prompt, device }, events: [] }])
      }
    />
  )
}

export const Typing: Story = { render: () => <Interactive /> }
