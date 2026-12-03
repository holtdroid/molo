import { PinIcon } from "lucide-react"
import { useStorage } from "@/api/queries"
import { icon, Meter, PageHeader, Panel, Pill, QueryView, SectionLabel } from "@/components/kit"
import { percent } from "@/lib/format"

export function StoragePage() {
  const storage = useStorage()
  return (
    <>
      <PageHeader title="Storage" subtitle="Device disks and snapshots on this server." />
      <QueryView query={storage}>
        {(s) => (
          <>
            <section aria-labelledby="disks-label" className="flex flex-col gap-3">
              <SectionLabel id="disks-label">Disks</SectionLabel>
              <div className="grid grid-cols-[repeat(auto-fit,minmax(min(280px,100%),1fr))] gap-4">
                <Panel className="flex flex-col gap-2.5">
                  <span className="font-semibold">Server disk</span>
                  <span className="text-[22px] font-semibold">
                    {s.diskGb.free} GB <span className="text-[15px] font-medium text-muted-foreground">free</span>
                  </span>
                  <Meter label="Server disk used" value={percent(s.diskGb.total - s.diskGb.free, s.diskGb.total)} />
                  <span className="text-[13px] text-muted-foreground">{s.reserveGb} GB kept in reserve</span>
                </Panel>
                {s.devices.map((d) => (
                  <Panel key={d.id} className="flex flex-col gap-2.5">
                    <span className="font-semibold">{d.name}</span>
                    <span className="text-[22px] font-semibold">
                      {d.usedGb}{" "}
                      <span className="text-[15px] font-medium text-muted-foreground">of {d.totalGb} GB used</span>
                    </span>
                    <Meter label={`${d.name} disk used`} value={percent(d.usedGb, d.totalGb)} />
                  </Panel>
                ))}
              </div>
            </section>
            <section aria-labelledby="snapshots-label" className="flex flex-col gap-3">
              <SectionLabel id="snapshots-label">Snapshots</SectionLabel>
              <div className="overflow-x-auto rounded-2xl border border-border bg-card">
                <table className="w-full border-collapse text-left text-[15px]">
                  <thead>
                    <tr className="border-b border-border text-[13px] text-muted-foreground">
                      {["Snapshot", "Device", "Taken", "Unique size", ""].map((h) => (
                        <th key={h} scope="col" className="px-4 py-3 font-semibold">
                          {h}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {s.snapshots.map((snap) => (
                      <tr key={snap.id} className="border-b border-border last:border-0">
                        <td className="px-4 py-3 font-medium">{snap.name}</td>
                        <td className="px-4 py-3">{snap.device}</td>
                        <td className="px-4 py-3 text-muted-foreground">{snap.at}</td>
                        <td className="px-4 py-3 font-mono text-[13px]">
                          {snap.sizeGb >= 1 ? `${snap.sizeGb} GB` : `${Math.round(snap.sizeGb * 1000)} MB`}
                        </td>
                        <td className="px-4 py-3 text-right">
                          {snap.pinned ? (
                            <Pill tone="accent">
                              <PinIcon className="size-3.5" {...icon} />
                              Pinned
                            </Pill>
                          ) : (
                            <Pill>{snap.kind}</Pill>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          </>
        )}
      </QueryView>
    </>
  )
}
