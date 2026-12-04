import type { Meta, StoryObj } from "@storybook/react-vite"
import type { AgentNote } from "@/api/types"
import { Empty, Pill } from "@/components/kit"
import { Skeleton } from "@/components/ui/skeleton"
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { fixtures, many, text } from "../sample"

const meta = {
  title: "UI/Table",
  component: Table,
  loaders: [async () => ({ activity: await fixtures.activity() })],
} satisfies Meta<typeof Table>
export default meta
type Story = StoryObj<typeof meta>

function Activity({ rows }: { rows: AgentNote[] }) {
  return (
    <Table>
      <TableCaption>Recent agent activity</TableCaption>
      <TableHeader>
        <TableRow>
          {["Time", "Agent", "Device", "Note", "Action"].map((h) => (
            <TableHead key={h}>{h}</TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((n, i) => (
          <TableRow key={`${n.at}-${i}`}>
            <TableCell className="font-mono text-muted-foreground">{n.at}</TableCell>
            <TableCell className="max-w-40">
              <Pill tone="agent">{n.agent}</Pill>
            </TableCell>
            <TableCell className="max-w-40 truncate" title={n.device}>
              {n.device}
            </TableCell>
            <TableCell className="min-w-56 whitespace-normal [overflow-wrap:anywhere]">{n.note}</TableCell>
            <TableCell className="font-mono text-agent">{n.action}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

const rowsOf = (loaded: Record<string, unknown>) => (loaded.activity ?? []) as AgentNote[]

export const Fixtures: Story = { render: (_, { loaded }) => <Activity rows={rowsOf(loaded)} /> }

export const LongText: Story = {
  render: (_, { loaded }) => {
    const base = rowsOf(loaded)[0]
    if (!base) return <Activity rows={[]} />
    return <Activity rows={[{ ...base, agent: text.long, device: text.word, note: text.long, action: text.word }]} />
  },
}

export const Many: Story = {
  render: (_, { loaded }) => {
    const rows = rowsOf(loaded)
    return <Activity rows={many(80, (i) => rows[i % rows.length]).filter((r): r is AgentNote => r !== undefined)} />
  },
}

export const NoRows: Story = {
  render: () => <Empty title="No agent activity yet">Connect an agent over MCP and its steps show up here.</Empty>,
}

export const Loading: Story = {
  render: () => (
    <div className="flex flex-col gap-2">
      {many(5, (i) => (
        <Skeleton key={i} className="h-9 w-full" />
      ))}
    </div>
  ),
}
