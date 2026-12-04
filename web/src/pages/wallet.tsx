import { ArrowLeftIcon, RefreshCwIcon, Trash2Icon } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { useDeleteWidget, useWidgets } from "@/api/queries"
import type { WidgetView } from "@/api/types"
import { ActionForm, appIconUrl, DevicePicker, EmptyCards, OwnerPrompts, useCardRun } from "@/components/card-actions"
import { icon, Muted, PageHeader, QueryView, tap } from "@/components/kit"
import { WalletFace, viewAssets } from "@/components/widget-view"
import { Button } from "@/components/ui/button"
import { errorMessage } from "@/lib/errors"
import { walletSpec } from "@/lib/widgets"

function updatedLine(v: WidgetView): string {
  if (!v.updatedAt) return "No data yet"
  const at = new Date(v.updatedAt).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })
  return v.updatedBy ? `Updated ${at} by ${v.updatedBy}` : `Updated ${at}`
}

function OpenCard({ view, onBack }: { view: WidgetView; onBack: () => void }) {
  const spec = walletSpec(view)
  const [device, setDevice] = useState("")
  const run = useCardRun(view, device)
  const remove = useDeleteWidget()
  const [deleting, setDeleting] = useState(false)
  const assets = viewAssets(view, appIconUrl)
  return (
    <div className="flex max-w-[560px] flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Button variant="ghost" className={tap} onClick={onBack}>
          <ArrowLeftIcon {...icon} />
          All cards
        </Button>
        <DevicePicker value={device} onChange={setDevice} />
      </div>
      <WalletFace spec={spec} data={view.data} assets={assets} large />
      <Muted>{updatedLine(view)}</Muted>
      {run.pending ? (
        <ActionForm
          pending={run.pending}
          busy={run.busy}
          onCancel={run.cancel}
          onStart={(input, image) => run.pending && run.start(run.pending, input, image)}
        />
      ) : null}
      <div className="flex flex-col gap-2">
        {(spec.actions ?? []).map((a, i) => (
          <Button key={i} className={tap} disabled={run.busy} onClick={() => run.trigger(i)}>
            {a.label}
          </Button>
        ))}
        {spec.refresh ? (
          <Button variant="outline" className={tap} disabled={run.busy} onClick={() => run.trigger(-1)}>
            <RefreshCwIcon {...icon} />
            Refresh now
          </Button>
        ) : null}
      </div>
      {deleting ? (
        <div className="flex flex-wrap items-center gap-2 rounded-2xl border border-danger/30 bg-danger-soft p-4">
          <span className="flex-1 text-[15px] text-danger">
            Remove {spec.program} and the data scripts saved for it?
          </span>
          <Button
            variant="destructive"
            className={tap}
            disabled={remove.isPending}
            onClick={() =>
              remove.mutate(
                { kind: view.kind, id: view.id },
                { onSuccess: onBack, onError: (e) => toast.error(errorMessage(e)) },
              )
            }
          >
            Remove
          </Button>
          <Button variant="ghost" className={tap} onClick={() => setDeleting(false)}>
            Keep
          </Button>
        </div>
      ) : (
        <div>
          <Button variant="ghost" className={tap} onClick={() => setDeleting(true)}>
            <Trash2Icon {...icon} />
            Remove card
          </Button>
        </div>
      )}
    </div>
  )
}

export function WalletPage() {
  const cards = useWidgets("wallet")
  const [open, setOpen] = useState<string>()
  const current = cards.data?.find((c) => c.id === open)
  return (
    <>
      <PageHeader
        title="Wallet"
        subtitle="Loyalty cards your agents keep up to date. Show the code at the till; actions run their scripts on a device."
      />
      <OwnerPrompts />
      <QueryView query={cards}>
        {(list) =>
          current ? (
            <OpenCard view={current} onBack={() => setOpen(undefined)} />
          ) : list.length === 0 ? (
            <EmptyCards>No cards yet. Ask an agent to add one with molo_studio wallet.save.</EmptyCards>
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
              {list.map((v) => (
                <button
                  key={v.id}
                  type="button"
                  aria-label={`Open ${v.title}`}
                  onClick={() => setOpen(v.id)}
                  className="rounded-2xl text-left focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
                >
                  <WalletFace spec={walletSpec(v)} data={v.data} assets={viewAssets(v, appIconUrl)} />
                </button>
              ))}
            </div>
          )
        }
      </QueryView>
    </>
  )
}
