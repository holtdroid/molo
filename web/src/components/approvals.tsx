import { ShieldAlertIcon } from "lucide-react"
import { toast } from "sonner"
import type { Approval } from "@/api/types"
import { useApprovals, useDecideApproval, useDevices } from "@/api/queries"
import { icon, Muted, SectionLabel, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { errorMessage } from "@/lib/errors"
import { formatDateTime } from "@/lib/format"

function ApprovalCard({ approval, device }: { approval: Approval; device?: string }) {
  const decide = useDecideApproval()
  const send = (approve: boolean) =>
    decide.mutate({ id: approval.id, approve }, { onError: (e) => toast.error(errorMessage(e)) })
  return (
    <li className="flex flex-col gap-3 rounded-2xl border border-agent/40 bg-card p-4">
      <div className="flex items-start gap-3">
        <ShieldAlertIcon className="mt-0.5 size-5 flex-none text-agent" {...icon} />
        <div className="flex min-w-0 flex-col gap-0.5">
          <span className="text-[15px] font-semibold">
            {approval.agent} wants to: {approval.text}
          </span>
          {approval.note && <Muted className="text-[15px] text-foreground">{approval.note}</Muted>}
          <Muted>
            {[approval.task, device ?? approval.device, `until ${formatDateTime(approval.expiresAt)}`]
              .filter(Boolean)
              .join(" · ")}
          </Muted>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button className={tap} disabled={decide.isPending} onClick={() => send(true)}>
          Allow
        </Button>
        <Button variant="outline" className={tap} disabled={decide.isPending} onClick={() => send(false)}>
          Deny
        </Button>
      </div>
    </li>
  )
}

export function OwnerApprovals({ deviceId }: { deviceId?: string }) {
  const all = useApprovals().data ?? []
  const names = Object.fromEntries((useDevices().data ?? []).map((d) => [d.id, d.name]))
  const list = deviceId ? all.filter((a) => a.device === deviceId) : all
  if (list.length === 0) return null
  return (
    <section aria-labelledby="approvals-label" className="flex flex-col gap-3">
      <SectionLabel id="approvals-label">Agents need your OK</SectionLabel>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {list.map((a) => (
          <ApprovalCard key={a.id} approval={a} device={names[a.device]} />
        ))}
      </ul>
      <Muted>Nothing happens until you answer. Without an answer the request is denied after 10 minutes.</Muted>
    </section>
  )
}
