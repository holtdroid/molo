import type { Meta, StoryObj } from "@storybook/react-vite"
import { Badge } from "@/components/ui/badge"
import { Narrow, Stack, many, text } from "../sample"

const meta = { title: "UI/Badge", component: Badge, args: { children: "Beta" } } satisfies Meta<typeof Badge>
export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Variants: Story = {
  render: () => (
    <div className="flex flex-wrap gap-2">
      {(["default", "secondary", "destructive", "outline", "ghost", "link"] as const).map((v) => (
        <Badge key={v} variant={v}>
          {v}
        </Badge>
      ))}
    </div>
  ),
}

export const LongAndShort: Story = {
  render: () => (
    <Narrow>
      <Badge title={text.long}>{text.long}</Badge>
      <Badge variant="outline">{text.word}</Badge>
      <Badge>{text.short}</Badge>
      <Badge>{""}</Badge>
    </Narrow>
  ),
}

export const Many: Story = {
  render: () => (
    <Stack>
      <div className="flex max-w-md flex-wrap gap-1.5">
        {many(40, (i) => (
          <Badge key={i} variant={i % 3 === 0 ? "secondary" : "outline"}>
            tag-{i}
          </Badge>
        ))}
      </div>
    </Stack>
  ),
}
