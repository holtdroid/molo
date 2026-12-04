import type { Meta, StoryObj } from "@storybook/react-vite"
import { useState } from "react"
import { ThemeCycleButton, ThemeSwitch } from "@/components/theme-switch"
import type { ThemeChoice } from "@/lib/theme"
import { Narrow } from "../sample"

const meta = {
  title: "Kit/Theme switch",
  component: ThemeSwitch,
  args: { value: "system", onChange: () => {} },
} satisfies Meta<typeof ThemeSwitch>
export default meta
type Story = StoryObj<typeof meta>

function Interactive() {
  const [v, setV] = useState<ThemeChoice>("system")
  return (
    <div className="flex flex-col items-start gap-4">
      <ThemeSwitch value={v} onChange={setV} className="w-full max-w-[420px]" />
      <ThemeCycleButton value={v} onChange={setV} />
    </div>
  )
}

export const Default: Story = { render: () => <Interactive /> }
export const Dark: Story = { args: { value: "dark" } }
export const Narrowed: Story = {
  render: (args) => (
    <Narrow width={240}>
      <ThemeSwitch {...args} className="w-full" />
    </Narrow>
  ),
}
