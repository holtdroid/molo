import type { Meta, StoryObj } from "@storybook/react-vite"
import { fixtureAgentStatus } from "@/api/fixture-builtin-agent"
import type { AgentBackend, AgentStatus } from "@/api/types"
import { AgentAccessForm, BackendRow, BuiltinAgentSettings, SignInFlow } from "@/components/agent-settings"
import { Muted, QueryView } from "@/components/kit"
import { Narrow, Stack, failed, many, pending, text } from "../sample"

const now = Date.parse("2026-12-04T12:00:00Z")
const status = fixtureAgentStatus(now)
const devices = [
  { id: "pixel-ish", name: "Pixel-ish 6.1″" },
  { id: "tablet", name: "Tablet 11″" },
]
const noop = () => undefined
const login = (b: string, needsCode: boolean, userCode?: string): AgentBackend["login"] => ({
  url: `https://auth.example.dev/${b}/device`,
  needsCode,
  userCode,
  startedAt: new Date(now).toISOString(),
  expiresAt: new Date(now + 9 * 60_000).toISOString(),
})
const withBackends = (patch: (b: AgentBackend) => AgentBackend): AgentStatus => ({
  ...status,
  daemon: status.daemon && { ...status.daemon, backends: status.daemon.backends.map(patch) },
})

const meta = {
  title: "Agent/Settings",
  component: BuiltinAgentSettings,
  args: { status, devices, now, onToggle: noop, onSave: noop, onBackend: noop },
} satisfies Meta<typeof BuiltinAgentSettings>
export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Off: Story = {
  args: {
    status: {
      ...status,
      settings: { ...status.settings, enabled: false },
      daemon: undefined,
      container: undefined,
      hosts: [],
    },
  },
}

export const NotAvailable: Story = {
  args: { status: { ...status, mode: "none", settings: { ...status.settings, enabled: false }, daemon: undefined } },
}

export const Manual: Story = { args: { status: { ...status, mode: "manual" } } }

export const SigningIn: Story = {
  args: {
    status: withBackends((b) =>
      b.name === "codex"
        ? { ...b, login: login("codex", false, "WXYZ-1234") }
        : b.name === "claude"
          ? { ...b, loggedIn: false, login: login("claude", true) }
          : b,
    ),
  },
}

export const Installing: Story = {
  args: {
    status: { ...withBackends((b) => (b.name === "agy" ? { ...b, installing: true } : b)), installing: ["agy"] },
    backendBusy: "agy",
  },
}

export const Errors: Story = {
  args: {
    error: 'agent: invalid settings: egress host "10.0.0.1" is not a domain name',
    backendError: { backend: "codex", message: "agent_login: the sign-in expired; start it again" },
    reauth: <Muted className="rounded-xl bg-surface-2 p-4">Confirm it's you (rendered by the container)</Muted>,
    status: {
      ...withBackends((b) => (b.name === "claude" ? { ...b, error: "claude: the CLI exited with 1" } : b)),
      container: { exists: true, running: false, error: "the container exited: OOM", oomKilled: true },
    },
  },
}

export const Saving: Story = { args: { saving: true } }

export const ManyHosts: Story = {
  args: {
    status: {
      ...status,
      allowlist: many(40, (i) => `h${i}.example.dev`),
      hosts: many(40, (i) => ({
        host: `h${i}.example.dev`,
        allowed: i % 4 !== 0,
        count: i + 1,
        last: status.hosts[0]!.last,
      })),
    },
  },
}

export const NoHosts: Story = { args: { status: { ...status, allowlist: [], hosts: [] } } }

export const LongText: Story = {
  render: () => (
    <Narrow>
      <BuiltinAgentSettings
        status={{
          ...withBackends((b) => ({ ...b, account: text.word, error: text.long })),
          allowlist: [`${text.word}.example.dev`],
          hosts: [{ host: `${text.word}.example.dev`, allowed: false, count: 1, last: status.hosts[0]!.last }],
        }}
        devices={[{ id: "long", name: text.long }]}
        now={now}
        error={text.long}
        onToggle={noop}
        onSave={noop}
        onBackend={noop}
      />
    </Narrow>
  ),
}

export const Loading: Story = { render: () => <QueryView query={pending}>{() => null}</QueryView> }

export const LoadFailed: Story = { render: () => <QueryView query={failed}>{() => null}</QueryView> }

export const SignIn: Story = {
  render: () => (
    <Stack>
      <SignInFlow
        backend={{ ...status.daemon!.backends[0]!, login: login("claude", true) }}
        now={now}
        onCode={noop}
        onCancel={noop}
      />
      <SignInFlow
        backend={{ ...status.daemon!.backends[1]!, login: login("codex", false, "WXYZ-1234") }}
        now={now}
        onCode={noop}
        onCancel={noop}
      />
      <SignInFlow
        backend={{
          ...status.daemon!.backends[0]!,
          login: { ...login("claude", true)!, error: "agent_login: the code was not accepted" },
        }}
        now={now}
        busy
        onCode={noop}
        onCancel={noop}
      />
      <Narrow>
        <SignInFlow
          backend={{
            ...status.daemon!.backends[0]!,
            login: { ...login("claude", true)!, url: `https://auth.example.dev/${text.word}` },
          }}
          now={now}
          onCode={noop}
          onCancel={noop}
        />
      </Narrow>
    </Stack>
  ),
}

export const Backends: Story = {
  render: () => (
    <Stack>
      {status.daemon!.backends.map((b, i) => (
        <BackendRow
          key={b.name}
          name={b.name as "claude"}
          backend={b}
          selected={i === 0}
          daemon
          now={now}
          onSelect={noop}
          onAction={noop}
        />
      ))}
      <BackendRow name="fake" selected={false} daemon={false} now={now} onAction={noop} />
      <BackendRow name="claude" backend={status.daemon!.backends[0]} selected daemon busy now={now} onAction={noop} />
    </Stack>
  ),
}

export const AccessForm: Story = {
  render: () => <AgentAccessForm settings={status.settings} devices={devices} onSave={noop} />,
}

export const AccessFormRisky: Story = {
  render: () => (
    <AgentAccessForm
      settings={{ ...status.settings, capabilities: ["screen", "studio.write", "web.eval"], devices: [], egress: [] }}
      devices={[]}
      saving
      onSave={noop}
    />
  ),
}

export const AccessFormInvalid: Story = {
  render: () => (
    <Stack>
      <Muted>Clear every capability or type 0 turns to see the problem line.</Muted>
      <AgentAccessForm settings={{ ...status.settings, maxTurns: 0 }} devices={devices} onSave={noop} />
    </Stack>
  ),
}
