import { PageHeader } from "@/components/kit"
import { ActivityTable } from "@/pages/devices"

export function ActivityPage() {
  return (
    <>
      <PageHeader
        title="Agent activity"
        subtitle="Every action an AI agent takes on your devices, with the note it left for you."
      />
      <ActivityTable />
    </>
  )
}
