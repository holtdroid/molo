import type { Meta, StoryObj } from "@storybook/react-vite"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Narrow, many, text } from "../sample"

const meta = { title: "UI/Tabs", component: Tabs } satisfies Meta<typeof Tabs>
export default meta
type Story = StoryObj<typeof meta>

function Sample({ tabs, variant, wrap }: { tabs: string[]; variant?: "default" | "line"; wrap?: boolean }) {
  return (
    <Tabs defaultValue={tabs[0]}>
      <TabsList
        variant={variant}
        aria-label="Panel"
        className={wrap ? "flex h-auto w-full flex-wrap justify-start" : undefined}
      >
        {tabs.map((t) => (
          <TabsTrigger key={t} value={t} className={wrap ? "min-h-9 max-w-full min-w-0 flex-none px-3" : undefined}>
            <span className="truncate">{t}</span>
          </TabsTrigger>
        ))}
        <TabsTrigger value="disabled" disabled>
          Frida
        </TabsTrigger>
      </TabsList>
      {tabs.map((t) => (
        <TabsContent key={t} value={t} className="pt-3 [overflow-wrap:anywhere]">
          {t} content
        </TabsContent>
      ))}
    </Tabs>
  )
}

const device = ["Agent", "Apps", "Snapshots", "Traffic"]

export const Default: Story = { render: () => <Sample tabs={device} /> }
export const Line: Story = { render: () => <Sample tabs={device} variant="line" /> }
export const ManyWrapping: Story = {
  render: () => (
    <Narrow width={360}>
      <Sample tabs={many(12, (i) => `Tab ${i + 1}`)} wrap />
    </Narrow>
  ),
}
export const LongLabels: Story = {
  render: () => (
    <Narrow>
      <Sample tabs={[text.long, text.short]} wrap />
    </Narrow>
  ),
}
