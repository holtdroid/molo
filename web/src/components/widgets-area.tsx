import { RefreshCwIcon } from "lucide-react"
import { useState } from "react"
import { useWidgets } from "@/api/queries"
import type { WidgetView } from "@/api/types"
import { ActionForm, appIconUrl, DevicePicker, useCardRun } from "@/components/card-actions"
import { icon, SectionLabel } from "@/components/kit"
import { WidgetCard, viewAssets } from "@/components/widget-view"
import { widgetSpec } from "@/lib/widgets"

function WidgetTile({ view, device }: { view: WidgetView; device: string }) {
  const spec = widgetSpec(view)
  const run = useCardRun(view, device)
  return (
    <div className="flex flex-col gap-2">
      <WidgetCard
        spec={spec}
        data={view.data}
        assets={viewAssets(view, appIconUrl)}
        actions={{ onButton: run.trigger, busy: run.busy }}
        className="max-w-none"
        headerAction={
          spec.refresh ? (
            <button
              type="button"
              aria-label={`Refresh ${spec.title}`}
              disabled={run.busy}
              onClick={() => run.trigger(-1)}
              className="-my-2 -mr-2 flex size-11 flex-none items-center justify-center rounded-xl text-muted-foreground hover:bg-surface-2 hover:text-foreground"
            >
              <RefreshCwIcon className="size-5" {...icon} />
            </button>
          ) : undefined
        }
      />
      {run.pending ? (
        <ActionForm
          pending={run.pending}
          busy={run.busy}
          onCancel={run.cancel}
          onStart={(input, image) => run.pending && run.start(run.pending, input, image)}
        />
      ) : null}
    </div>
  )
}

const span = { s: "", m: "sm:col-span-2", l: "sm:col-span-3" }

export function WidgetsArea() {
  const widgets = useWidgets("widget")
  const [device, setDevice] = useState("")
  const list = widgets.data ?? []
  if (list.length === 0) return null
  return (
    <section aria-labelledby="widgets-label" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <SectionLabel id="widgets-label">Widgets</SectionLabel>
        <DevicePicker value={device} onChange={setDevice} />
      </div>
      <div className="grid grid-flow-dense grid-cols-[repeat(auto-fill,minmax(min(200px,100%),1fr))] gap-4">
        {list.map((v) => (
          <div key={v.id} className={span[widgetSpec(v).size] ?? ""}>
            <WidgetTile view={v} device={device} />
          </div>
        ))}
      </div>
    </section>
  )
}
