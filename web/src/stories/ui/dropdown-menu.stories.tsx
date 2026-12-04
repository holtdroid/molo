import type { Meta, StoryObj } from "@storybook/react-vite"
import { EllipsisIcon, PencilIcon, Trash2Icon } from "lucide-react"
import { icon } from "@/components/kit"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { many, text } from "../sample"

const meta = { title: "UI/Dropdown menu", component: DropdownMenu } satisfies Meta<typeof DropdownMenu>
export default meta
type Story = StoryObj<typeof meta>

function Sample({ items }: { items: string[] }) {
  return (
    <DropdownMenu defaultOpen modal={false}>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="size-11" aria-label="More">
          <EllipsisIcon {...icon} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuLabel>Device</DropdownMenuLabel>
        {items.map((i) => (
          <DropdownMenuItem key={i}>
            <PencilIcon {...icon} />
            {i}
          </DropdownMenuItem>
        ))}
        <DropdownMenuCheckboxItem checked>Keep awake</DropdownMenuCheckboxItem>
        <DropdownMenuItem disabled>Restore (no snapshots)</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive">
          <Trash2Icon {...icon} />
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export const Default: Story = { render: () => <Sample items={["Rename"]} /> }
export const LongItems: Story = { render: () => <Sample items={[text.long, text.word]} /> }
export const Many: Story = { render: () => <Sample items={many(30, (i) => `Action ${i + 1}`)} /> }
export const NoItems: Story = { render: () => <Sample items={[]} /> }
