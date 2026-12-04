import type { Meta, StoryObj } from "@storybook/react-vite"
import { useState } from "react"
import { Empty, LoadError, Panel, Pill } from "@/components/kit"
import {
  AutoHeight,
  Collapse,
  Crossfade,
  Indicator,
  IndicatorGroup,
  Pop,
  Presence,
  PresenceItem,
  Tick,
} from "@/components/motion"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { text } from "./sample"

const meta = { title: "Motion/Primitives" } satisfies Meta
export default meta
type Story = StoryObj

function List() {
  const [items, setItems] = useState([1, 2, 3])
  const [next, setNext] = useState(4)
  return (
    <div className="flex max-w-xl flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        <Button
          onClick={() => {
            setItems((l) => [next, ...l])
            setNext(next + 1)
          }}
        >
          Add
        </Button>
        <Button variant="outline" onClick={() => setItems((l) => l.slice(1))}>
          Remove first
        </Button>
        <Button variant="outline" onClick={() => setItems((l) => l.toReversed())}>
          Reverse
        </Button>
      </div>
      <div className="relative grid grid-cols-[repeat(auto-fill,minmax(160px,1fr))] gap-3">
        <Presence>
          {items.map((i) => (
            <PresenceItem key={i}>
              <Panel>Device {i}</Panel>
            </PresenceItem>
          ))}
        </Presence>
      </div>
      {items.length === 0 && <Empty title="No devices" />}
    </div>
  )
}

export const ListPresence: Story = { render: () => <List /> }

function Segments() {
  const options = ["Day", "Week", "Month", text.short]
  const [on, setOn] = useState("Day")
  return (
    <IndicatorGroup>
      <div role="radiogroup" aria-label="Range" className="inline-flex gap-1 rounded-xl bg-surface-2 p-1">
        {options.map((o) => (
          <button
            key={o}
            type="button"
            role="radio"
            aria-checked={o === on}
            onClick={() => setOn(o)}
            className="relative isolate min-h-10 rounded-lg px-3 font-medium"
          >
            {o === on && <Indicator className="rounded-[inherit] bg-card shadow-xs" />}
            {o}
          </button>
        ))}
      </div>
    </IndicatorGroup>
  )
}

export const SlidingIndicator: Story = { render: () => <Segments /> }

const states = ["loading", "content", "empty", "error"] as const

function States() {
  const [s, setS] = useState<(typeof states)[number]>("loading")
  return (
    <div className="flex max-w-md flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        {states.map((x) => (
          <Button key={x} variant={x === s ? "default" : "outline"} onClick={() => setS(x)}>
            {x}
          </Button>
        ))}
      </div>
      <AutoHeight>
        <Crossfade stateKey={s}>
          {s === "loading" && <Skeleton className="h-24 w-full rounded-2xl" />}
          {s === "content" && <Panel className="[overflow-wrap:anywhere]">{text.long}</Panel>}
          {s === "empty" && <Empty title="Nothing yet" />}
          {s === "error" && <LoadError error={new Error("Server answered 503")} />}
        </Crossfade>
      </AutoHeight>
      <p className="m-0 text-muted-foreground">This line moves smoothly, never jumps.</p>
    </div>
  )
}

export const StateCrossfade: Story = { render: () => <States /> }

function Values() {
  const [n, setN] = useState(7)
  const [open, setOpen] = useState(false)
  return (
    <div className="flex max-w-md flex-col items-start gap-3">
      <div className="flex gap-2">
        <Button onClick={() => setN(n + 1)}>+1</Button>
        <Button variant="outline" onClick={() => setN(Math.max(0, n - 1))}>
          −1
        </Button>
        <Button variant="outline" onClick={() => setOpen(!open)}>
          {open ? "Hide" : "Show"} details
        </Button>
      </div>
      <p className="m-0 text-2xl font-bold">
        <Tick value={n} /> unread
      </p>
      <Pop show={n > 0}>
        <Pill tone="ink">
          <Tick value={n} />
        </Pill>
      </Pop>
      <Collapse open={open} className="w-full">
        <Panel>{text.long}</Panel>
      </Collapse>
    </div>
  )
}

export const TickPopCollapse: Story = { render: () => <Values /> }
