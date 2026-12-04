import type { Meta, StoryObj } from "@storybook/react-vite"
import type { LauncherLayout, LauncherTask } from "@/api/types"
import { fixtureGroups, fixtureLabels } from "@/api/fixture-launcher"
import { LauncherEditor, LauncherHome } from "@/components/launcher"
import { Narrow, many, text } from "../sample"

const iconUrl = () => ""
const all = Object.keys(fixtureLabels)
const layout: LauncherLayout = {
  version: 3,
  newApps: "new",
  sections: [
    { name: "Pinned", packages: ["dev.example.greenleaf", "dev.example.chatterly", "com.android.camera2"] },
    { name: "Work", packages: ["dev.example.notewise"] },
  ],
}
const groups = fixtureGroups(
  layout,
  all,
  all.filter((p) => p !== "dev.example.parcelo"),
)
const tasks: LauncherTask[] = [
  { id: 31, package: "dev.example.chatterly", label: "Chatterly" },
  { id: 27, package: "com.android.settings", label: "Settings" },
]
const noop = () => {}
const handlers = { onOpen: noop, onCloseTask: noop, onMove: noop, onUninstall: noop, onHide: noop }

const frame = (node: React.ReactNode) => (
  <div className="relative h-[640px] w-[360px] overflow-hidden rounded-2xl border border-border">{node}</div>
)

const meta = {
  title: "Kit/Launcher",
  component: LauncherHome,
  args: { groups, tasks, iconUrl, ...handlers },
  render: (args) => frame(<LauncherHome {...args} />),
} satisfies Meta<typeof LauncherHome>
export default meta
type Story = StoryObj<typeof meta>

export const Home: Story = {}

export const NoTasks: Story = { args: { tasks: [] } }

export const Loading: Story = { args: { groups: undefined, loading: true } }

export const Failed: Story = { args: { groups: undefined, error: "the device is asleep" } }

export const Empty: Story = {
  args: { groups: fixtureGroups({ version: 0, newApps: "new", sections: [] }, [], []), tasks: [] },
}

export const Crowded: Story = {
  args: {
    groups: fixtureGroups(
      layout,
      many(60, (i) => `dev.example.app${i}`),
      [],
    ),
    tasks: many(12, (i) => ({ id: i + 1, package: `dev.example.app${i}`, label: `App${i}` })),
  },
}

export const LongLabels: Story = {
  args: {
    groups: [
      { name: text.long, kind: "section", apps: [{ package: "dev.example.long", label: text.long, new: false }] },
    ],
    tasks: [{ id: 1, package: "dev.example.long", label: text.long }],
  },
}

export const Editor: Story = {
  render: () => (
    <Narrow width={420}>
      <LauncherEditor layout={layout} groups={groups} iconUrl={iconUrl} onSave={noop} />
    </Narrow>
  ),
}

export const EditorEmpty: Story = {
  render: () => (
    <Narrow width={420}>
      <LauncherEditor
        layout={{ version: 0, newApps: "az", sections: [] }}
        groups={[]}
        iconUrl={iconUrl}
        onSave={noop}
      />
    </Narrow>
  ),
}

export const EditorError: Story = {
  render: () => (
    <Narrow width={420}>
      <LauncherEditor
        layout={layout}
        groups={groups}
        iconUrl={iconUrl}
        saving
        error="the home screen changed meanwhile; reload it and try again"
        onSave={noop}
      />
    </Narrow>
  ),
}
