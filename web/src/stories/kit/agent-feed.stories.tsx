import type { Meta, StoryObj } from "@storybook/react-vite"
import { useState } from "react"
import type { AgentNote } from "@/api/types"
import { AgentFeed } from "@/components/agent-feed"
import { Empty } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Narrow, many, text } from "../sample"

const notes: AgentNote[] = [
  "Opening Greenleaf Market",
  "Found 7 promotions on Offers tab",
  "Activating 'Double points on dairy'",
  "6 of 7 activated, 1 needs a coupon code",
  "Opening loyalty card to read the barcode",
].map((note, i) => ({
  at: `10:4${i}`,
  agent: "Claude via MCP",
  device: "Daily",
  note,
  action: `tap text="Offers ${i}"`,
}))

const meta = { title: "Kit/Agent feed", component: AgentFeed, args: { notes } } satisfies Meta<typeof AgentFeed>
export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Current: Story = { args: { current: 3 } }

export const LongText: Story = {
  render: () => (
    <Narrow>
      <AgentFeed notes={[{ ...notes[0]!, note: text.long, action: text.word }]} />
    </Narrow>
  ),
}

export const Many: Story = { args: { notes: many(40, (i) => ({ ...notes[i % notes.length]!, at: `11:${i}` })) } }

export const NoNotes: Story = {
  render: () => <Empty title="The agent hasn't started">Its steps appear here as it works.</Empty>,
}

function Live() {
  const [list, setList] = useState(notes.slice(0, 2))
  return (
    <div className="flex max-w-md flex-col gap-4">
      <div className="flex gap-2">
        <Button onClick={() => setList((l) => [...l, { ...notes[l.length % notes.length]!, at: `12:${l.length}` }])}>
          Add a note
        </Button>
        <Button variant="outline" onClick={() => setList((l) => l.slice(0, -1))}>
          Remove last
        </Button>
      </div>
      <AgentFeed notes={list} />
    </div>
  )
}

export const Adding: Story = { render: () => <Live /> }
