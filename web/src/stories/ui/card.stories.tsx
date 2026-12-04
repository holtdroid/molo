import type { Meta, StoryObj } from "@storybook/react-vite"
import { EllipsisIcon } from "lucide-react"
import { icon } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Narrow, many, text } from "../sample"

const meta = { title: "UI/Card", component: Card } satisfies Meta<typeof Card>
export default meta
type Story = StoryObj<typeof meta>

function Sample({ title, description, body }: { title: string; description?: string; body?: string }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        {description !== undefined && <CardDescription>{description}</CardDescription>}
        <CardAction>
          <Button variant="ghost" size="icon" aria-label="More">
            <EllipsisIcon {...icon} />
          </Button>
        </CardAction>
      </CardHeader>
      {body !== undefined && <CardContent>{body}</CardContent>}
      <CardFooter>
        <Button variant="outline">Open</Button>
      </CardFooter>
    </Card>
  )
}

export const Default: Story = {
  render: () => <Sample title="Daily" description="Always on · home-box" body="5 unread notifications" />,
}

export const LongText: Story = {
  render: () => (
    <Narrow>
      <Sample title={text.long} description={text.word} body={text.long} />
    </Narrow>
  ),
}

export const Empty: Story = { render: () => <Sample title="" description="" /> }

export const ManyInGrid: Story = {
  render: () => (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
      {many(9, (i) => (
        <Sample key={i} title={`Device ${i + 1}`} description={i % 2 ? text.long : "Eco · online"} />
      ))}
    </div>
  ),
}

export const Loading: Story = {
  render: () => (
    <Card>
      <CardHeader>
        <Skeleton className="h-5 w-40" />
        <Skeleton className="h-4 w-24" />
      </CardHeader>
      <CardContent>
        <Skeleton className="h-16 w-full" />
      </CardContent>
    </Card>
  ),
}
