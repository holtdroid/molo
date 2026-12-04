import type { Meta, StoryObj } from "@storybook/react-vite"
import { fixtureAgentEvents, fixtureAgentTasks, runningTaskId } from "@/api/fixture-builtin-agent"
import type { AgentEvent, AgentTask } from "@/api/types"
import { HostList, TaskDetailView, TaskRow, TaskTimeline, ToolCall } from "@/components/agent-task"
import { Empty, Panel, QueryView } from "@/components/kit"
import { timeline } from "@/lib/agent"
import { Narrow, Stack, failed, many, pending, text } from "../sample"

const now = Date.parse("2026-12-04T12:00:00Z")
const tasks = fixtureAgentTasks(now)
const running = tasks[0] as AgentTask
const events = fixtureAgentEvents(runningTaskId, now)
const tools = timeline(events).filter((i) => i.kind === "tool")

const meta = { title: "Agent/Task", component: TaskDetailView, args: { task: running, events } } satisfies Meta<
  typeof TaskDetailView
>
export default meta
type Story = StoryObj<typeof meta>

export const Detail: Story = { args: { deviceName: "Pixel-ish 6.1″", onCancel: () => undefined } }

export const Finished: Story = { args: { task: tasks[3] as AgentTask, events: [] } }

export const Failed: Story = {
  args: { task: tasks[4] as AgentTask, events: events.slice(0, 4), cancelError: "agent: the task already ended" },
}

export const Structured: Story = { args: { task: tasks[7] as AgentTask, events: [] } }

export const LongText: Story = {
  render: () => (
    <Narrow>
      <TaskDetailView
        task={{
          ...running,
          id: text.word,
          title: text.long,
          prompt: `${text.long} ${text.word}`,
          context: `<untrusted source="script">\n${text.word}${text.long}\n</untrusted>`,
          error: text.long,
          code: "agent_turns",
          hosts: [{ host: `${text.word}.example.dev`, allowed: false, count: 3, last: running.createdAt }],
        }}
        events={[
          { ...events[3]!, text: text.long + text.word },
          { ...events[2]!, args: { note: text.long, id: text.word } },
        ]}
        onAllowHost={() => undefined}
      />
    </Narrow>
  ),
}

export const ShortAndEmpty: Story = {
  args: {
    task: { ...running, title: "", prompt: "", status: "queued", position: 1, hosts: [], capabilities: [], turns: 0 },
    events: [],
  },
}

export const Loading: Story = { render: () => <QueryView query={pending}>{() => null}</QueryView> }

export const LoadFailed: Story = { render: () => <QueryView query={failed}>{() => null}</QueryView> }

export const Rows: Story = {
  render: () => (
    <Panel className="flex max-w-3xl flex-col py-2">
      {tasks.map((t) => (
        <TaskRow key={t.id} task={t} onOpen={() => undefined} />
      ))}
    </Panel>
  ),
}

export const RowsNarrow: Story = {
  render: () => (
    <Narrow>
      <TaskRow task={{ ...running, title: text.long, requester: text.word }} onOpen={() => undefined} />
      <TaskRow task={{ ...running, title: text.short, device: undefined }} />
      <TaskRow task={{ ...running, title: "", prompt: "" }} />
    </Narrow>
  ),
}

export const ManyRows: Story = {
  render: () => (
    <Panel className="flex max-w-3xl flex-col py-2">
      {many(40, (i) => ({ ...tasks[i % tasks.length]!, id: `at_${i}` })).map((t) => (
        <TaskRow key={t.id} task={t} onOpen={() => undefined} />
      ))}
    </Panel>
  ),
}

export const NoRows: Story = {
  render: () => <Empty title="No tasks yet">Tasks from scripts, schedules and your questions are kept here.</Empty>,
}

export const Timeline: Story = { render: () => <TaskTimeline events={events} running /> }

export const TimelineMany: Story = {
  render: () => (
    <TaskTimeline
      events={many(40, (i): AgentEvent => ({
        ...events[i % events.length]!,
        seq: i + 1,
        toolId: `t${Math.floor(i / 2)}`,
      }))}
    />
  ),
}

export const TimelineEmpty: Story = {
  render: () => (
    <Stack>
      <TaskTimeline events={[]} running />
      <TaskTimeline events={[]} />
    </Stack>
  ),
}

export const ToolCalls: Story = {
  render: () => (
    <Stack>
      {tools.map((t) => (
        <ToolCall key={t.key} item={t} />
      ))}
      {tools.map((t) => (
        <ToolCall key={`c-${t.key}`} item={t} compact />
      ))}
      <ToolCall item={{ ...tools[0]!, result: undefined }} />
      <Narrow>
        <ToolCall item={{ ...tools[0]!, tool: text.word, args: { text: text.long } }} />
      </Narrow>
    </Stack>
  ),
}

export const Hosts: Story = {
  render: () => (
    <Stack>
      <HostList hosts={running.hosts} onAllow={() => undefined} />
      <HostList hosts={[]} />
      <HostList
        hosts={many(40, (i) => ({
          host: `h${i}.example.dev`,
          allowed: i % 3 !== 0,
          count: i,
          last: running.createdAt,
        }))}
        onAllow={() => undefined}
        allowing
      />
    </Stack>
  ),
}
