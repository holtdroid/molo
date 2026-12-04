import type { Meta, StoryObj } from "@storybook/react-vite"
import { fixtureAgentEvents, fixtureAgentStatus, fixtureAgentTasks, runningTaskId } from "@/api/fixture-builtin-agent"
import type { AgentTask } from "@/api/types"
import { AgentQueue, AgentStatusStrip, RunningTask, StopAgentButton } from "@/components/agent-live"
import { QueryView } from "@/components/kit"
import { Narrow, Stack, failed, many, pending, text } from "../sample"

const now = Date.parse("2026-12-04T12:00:00Z")
const status = fixtureAgentStatus(now)
const tasks = fixtureAgentTasks(now)
const queued = tasks.filter((t) => t.status === "queued")
const stop = <StopAgentButton queue={2} running onStop={() => undefined} />

const meta = { title: "Agent/Live", component: AgentStatusStrip, args: { status, now } } satisfies Meta<
  typeof AgentStatusStrip
>
export default meta
type Story = StoryObj<typeof meta>

export const Strip: Story = { args: { actions: stop } }

export const Off: Story = {
  args: {
    status: {
      ...status,
      settings: { ...status.settings, enabled: false },
      container: undefined,
      daemon: undefined,
      running: undefined,
      queue: 0,
      usage: { month: "2026-12", tasks: 0, minutes: 0, turns: 0 },
    },
    actions: <StopAgentButton queue={0} running={false} disabled onStop={() => undefined} />,
  },
}

export const ContainerFailed: Story = {
  args: {
    status: {
      ...status,
      container: { exists: true, running: false, error: "pull ghcr.io/holtdroid/molo-agent: manifest unknown" },
    },
  },
}

export const NotAvailable: Story = { args: { status: { ...status, mode: "none", daemon: undefined } } }

export const ApiKey: Story = {
  args: { status: { ...status, settings: { ...status.settings, apiKeySecret: "AGENT_KEY" } } },
}

export const LongText: Story = {
  render: () => (
    <Narrow>
      <AgentStatusStrip
        now={now}
        status={{ ...status, daemonError: text.long, container: { exists: true, running: false, error: text.word } }}
        actions={stop}
      />
    </Narrow>
  ),
}

export const Stop: Story = {
  render: () => (
    <Stack>
      {stop}
      <StopAgentButton queue={0} running={false} onStop={() => undefined} />
      <StopAgentButton queue={5} running pending onStop={() => undefined} />
    </Stack>
  ),
}

export const Running: Story = {
  render: () => (
    <RunningTask
      task={tasks[0] as AgentTask}
      events={fixtureAgentEvents(runningTaskId, now)}
      deviceName="Pixel-ish 6.1″"
      onOpen={() => undefined}
      onCancel={() => undefined}
    />
  ),
}

export const RunningLong: Story = {
  render: () => (
    <Narrow>
      <RunningTask task={{ ...(tasks[0] as AgentTask), title: text.long, requester: text.word }} events={[]} />
    </Narrow>
  ),
}

export const Queue: Story = {
  render: () => (
    <AgentQueue
      tasks={queued}
      deviceNames={{ tablet: "Tablet 11″" }}
      onOpen={() => undefined}
      onCancel={() => undefined}
    />
  ),
}

export const QueueMany: Story = {
  render: () => (
    <AgentQueue
      tasks={many(40, (i) => ({ ...queued[i % queued.length]!, id: `q${i}`, position: i + 1 }))}
      onCancel={() => undefined}
    />
  ),
}

export const QueueEmpty: Story = { render: () => <AgentQueue tasks={[]} /> }

export const QueueLoading: Story = { render: () => <QueryView query={pending}>{() => null}</QueryView> }

export const QueueFailed: Story = { render: () => <QueryView query={failed}>{() => null}</QueryView> }
