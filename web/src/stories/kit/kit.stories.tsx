import type { Meta, StoryObj } from "@storybook/react-vite"
import { PlusIcon } from "lucide-react"
import {
  Empty,
  EnvLock,
  icon,
  LoadError,
  Meter,
  Mono,
  Muted,
  PageHeader,
  Panel,
  Pill,
  QueryView,
  SectionLabel,
  tap,
  type Tone,
} from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Narrow, Stack, failed, loaded, many, pending, text } from "../sample"

const meta = { title: "Kit/Basics", component: Panel } satisfies Meta<typeof Panel>
export default meta
type Story = StoryObj<typeof meta>

const tones: Tone[] = ["neutral", "ok", "warn", "danger", "agent", "accent", "ink"]

export const Pills: Story = {
  render: () => (
    <Stack>
      <div className="flex flex-wrap gap-1.5">
        {tones.map((t) => (
          <Pill key={t} tone={t} dot>
            {t}
          </Pill>
        ))}
        <EnvLock />
      </div>
      <Narrow width={220}>
        <Pill tone="agent" dot>
          {text.long}
        </Pill>
        <Pill tone="accent">{text.word}</Pill>
        <Pill>{text.short}</Pill>
        <Pill>{""}</Pill>
      </Narrow>
      <div className="flex max-w-md flex-wrap gap-1.5">
        {many(30, (i) => (
          <Pill key={i} tone={tones[i % tones.length]}>
            state {i}
          </Pill>
        ))}
      </div>
    </Stack>
  ),
}

export const Meters: Story = {
  render: () => (
    <Narrow>
      {[0, 12, 61, 100, 140, -3, Number.NaN].map((v) => (
        <div key={String(v)} className="flex flex-col gap-1">
          <Muted>{String(v)}</Muted>
          <Meter value={v} label={`Disk ${v}`} tone={v > 90 ? "agent" : "accent"} />
        </div>
      ))}
    </Narrow>
  ),
}

export const Headers: Story = {
  render: () => (
    <Stack>
      <PageHeader
        title="Devices"
        subtitle={
          <>
            3 devices on <Mono>lab.example.dev</Mono>
          </>
        }
        actions={
          <Button className={tap}>
            <PlusIcon {...icon} />
            New device
          </Button>
        }
      />
      <Narrow>
        <PageHeader
          title={text.long}
          subtitle={text.word}
          actions={
            <>
              <Button variant="outline" className={tap}>
                Pair a phone
              </Button>
              <Button className={tap}>New device</Button>
            </>
          }
        />
        <PageHeader title={text.short} />
      </Narrow>
    </Stack>
  ),
}

export const Text: Story = {
  render: () => (
    <Narrow>
      <SectionLabel>On this server</SectionLabel>
      <SectionLabel>{text.long}</SectionLabel>
      <Muted>{text.long}</Muted>
      <Mono className="[overflow-wrap:anywhere]">{text.word}</Mono>
    </Narrow>
  ),
}

export const Panels: Story = {
  render: () => (
    <Narrow>
      <Panel>{text.short}</Panel>
      <Panel className="[overflow-wrap:anywhere]">{text.long}</Panel>
      <Panel className="[overflow-wrap:anywhere]">{text.word}</Panel>
      <Panel />
    </Narrow>
  ),
}

export const EmptyStates: Story = {
  render: () => (
    <Narrow width={420}>
      <Empty title="No snapshots yet" action={<Button variant="outline">Take a snapshot</Button>}>
        A snapshot keeps the whole device: apps, accounts and files.
      </Empty>
      <Empty title={text.long}>{text.word}</Empty>
      <Empty title="Nothing here" />
    </Narrow>
  ),
}

function Devices({ names }: { names: string[] }) {
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {names.map((n) => (
        <li key={n} className="truncate">
          {n}
        </li>
      ))}
    </ul>
  )
}

export const QueryStates: Story = {
  render: () => (
    <Narrow width={420}>
      <SectionLabel>Loading</SectionLabel>
      <QueryView query={pending}>{() => null}</QueryView>
      <SectionLabel>Error</SectionLabel>
      <QueryView query={failed}>{() => null}</QueryView>
      <LoadError error={new Error(text.word)} />
      <SectionLabel>Loaded</SectionLabel>
      <QueryView query={loaded(["Daily", "Tablet 11″", text.long])}>{(d) => <Devices names={d} />}</QueryView>
      <SectionLabel>Loaded, empty</SectionLabel>
      <QueryView query={loaded<string[]>([])}>
        {(d) => (d.length === 0 ? <Empty title="No devices" /> : <Devices names={d} />)}
      </QueryView>
    </Narrow>
  ),
}
