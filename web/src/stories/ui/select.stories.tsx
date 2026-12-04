import type { Meta, StoryObj } from "@storybook/react-vite"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Narrow, many, text } from "../sample"

const meta = { title: "UI/Select", component: Select } satisfies Meta<typeof Select>
export default meta
type Story = StoryObj<typeof meta>

function Sample({ items, value, disabled }: { items: string[]; value?: string; disabled?: boolean }) {
  return (
    <Select defaultValue={value} disabled={disabled}>
      <SelectTrigger aria-label="Device" className="w-full">
        <SelectValue placeholder="Pick a device" />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          <SelectLabel>Devices</SelectLabel>
          {items.map((i) => (
            <SelectItem key={i} value={i}>
              {i}
            </SelectItem>
          ))}
        </SelectGroup>
        <SelectSeparator />
        <SelectItem value="none" disabled>
          No more slots
        </SelectItem>
      </SelectContent>
    </Select>
  )
}

export const Default: Story = { render: () => <Sample items={["Daily", "Tablet 11″", text.name]} value="Daily" /> }

export const LongValue: Story = {
  render: () => (
    <Narrow>
      <Sample items={[text.long, text.word]} value={text.long} />
      <Sample items={[text.word]} value={text.word} />
    </Narrow>
  ),
}

export const Many: Story = { render: () => <Sample items={many(60, (i) => `Device ${i + 1}`)} /> }

export const Empty: Story = { render: () => <Sample items={[]} /> }

export const Disabled: Story = { render: () => <Sample items={["Daily"]} value="Daily" disabled /> }
