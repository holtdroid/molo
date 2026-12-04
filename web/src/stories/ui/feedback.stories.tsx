import type { Meta, StoryObj } from "@storybook/react-vite"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import { Toaster } from "@/components/ui/sonner"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { Narrow, Stack, text } from "../sample"

const meta = { title: "UI/Feedback", component: Progress } satisfies Meta<typeof Progress>
export default meta
type Story = StoryObj<typeof meta>

export const ProgressValues: Story = {
  render: () => (
    <Narrow>
      {[0, 3, 50, 97, 100, Number.NaN].map((v) => (
        <Progress key={String(v)} value={v} aria-label={`Progress ${v}`} />
      ))}
    </Narrow>
  ),
}

export const Skeletons: Story = {
  render: () => (
    <Narrow>
      <Skeleton className="h-6 w-40" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-24 w-full rounded-2xl" />
    </Narrow>
  ),
}

export const Separators: Story = {
  render: () => (
    <Stack>
      <div className="w-64">
        Above
        <Separator className="my-3" />
        Below
      </div>
      <div className="flex h-6 items-center gap-3">
        Left
        <Separator orientation="vertical" />
        Right
      </div>
    </Stack>
  ),
}

export const Tooltips: Story = {
  render: () => (
    <div className="flex flex-wrap gap-6 pt-16">
      {[text.short, "Copies the MCP endpoint", text.long, text.word].map((t) => (
        <Tooltip key={t} defaultOpen>
          <TooltipTrigger asChild>
            <Button variant="outline">Hover</Button>
          </TooltipTrigger>
          <TooltipContent>{t}</TooltipContent>
        </Tooltip>
      ))}
    </div>
  ),
}

export const Toasts: Story = {
  render: () => (
    <Stack>
      <Toaster />
      <Button onClick={() => toast.success("Snapshot saved")}>Short toast</Button>
      <Button variant="outline" onClick={() => toast.error(text.long)}>
        Long toast
      </Button>
      <Button variant="outline" onClick={() => toast(text.word)}>
        Unbroken toast
      </Button>
    </Stack>
  ),
}
