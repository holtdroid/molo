import type { Meta, StoryObj } from "@storybook/react-vite"
import { PlusIcon, Trash2Icon } from "lucide-react"
import { icon, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Narrow, Stack, text } from "../sample"

const meta = {
  title: "UI/Button",
  component: Button,
  args: { children: "New device" },
} satisfies Meta<typeof Button>
export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Variants: Story = {
  render: () => (
    <Stack>
      {(["default", "outline", "secondary", "ghost", "destructive", "link"] as const).map((v) => (
        <div key={v} className="flex flex-wrap items-center gap-2">
          <Button variant={v} className={tap}>
            <PlusIcon {...icon} />
            {v}
          </Button>
          <Button variant={v} className={tap} disabled>
            Disabled
          </Button>
          <Button variant={v} size="icon" className="size-11" aria-label="Delete">
            <Trash2Icon {...icon} />
          </Button>
        </div>
      ))}
    </Stack>
  ),
}

export const LongLabel: Story = {
  render: () => (
    <Narrow>
      <Button className={tap}>
        <PlusIcon {...icon} />
        <span className="truncate" title={text.long}>
          {text.long}
        </span>
      </Button>
      <Button variant="outline" className={tap}>
        <span className="truncate">{text.word}</span>
      </Button>
    </Narrow>
  ),
}

export const ShortLabel: Story = { args: { children: text.short, className: tap } }

export const Loading: Story = { args: { children: "Creating…", disabled: true, className: tap } }
