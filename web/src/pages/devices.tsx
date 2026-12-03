import { Link } from "@tanstack/react-router"
import { BotIcon, MoonIcon, PlusIcon, SmartphoneNfcIcon } from "lucide-react"
import type { Device, HostStats } from "@/api/types"
import { useActivity, useDevices, useHost, usePower, useServer } from "@/api/queries"
import { icon, Meter, Mono, PageHeader, Pill, QueryView, SectionLabel, tap } from "@/components/kit"
import { SupportCardSlot } from "@/components/support-card"
import { Button } from "@/components/ui/button"
import { agentRunning, deviceSubtitle, isAwake, stateView } from "@/lib/device"
import { formatUptime, percent } from "@/lib/format"
import { idle } from "@/lib/support-card"
import { cn } from "@/lib/utils"

function HostStrip({ host }: { host: HostStats }) {
  const uptime = formatUptime(host.uptimeSeconds)
  const stat = "flex flex-col gap-2.5 rounded-2xl border border-border bg-card px-[18px] py-4"
  const label = "text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase"
  const value = "text-[22px] font-semibold"
  const unit = "text-[15px] font-medium text-muted-foreground"
  return (
    <section aria-label="Host" className="grid grid-cols-[repeat(auto-fit,minmax(min(200px,100%),1fr))] gap-3">
      <div className={stat}>
        <span className={label}>CPU</span>
        <span className={value}>
          {host.cpu.used} <span className={unit}>/ {host.cpu.total} cores</span>
        </span>
        <Meter label="CPU load" value={percent(host.cpu.used, host.cpu.total)} />
      </div>
      <div className={stat}>
        <span className={label}>RAM</span>
        <span className={value}>
          {host.ramGb.used} <span className={unit}>/ {host.ramGb.total} GB</span>
        </span>
        <Meter label="Memory used" value={percent(host.ramGb.used, host.ramGb.total)} />
      </div>
      <div className={stat}>
        <span className={label}>Disk</span>
        <span className={value}>
          {host.diskGb.free} GB <span className={unit}>free</span>
        </span>
        <Meter label="Disk used" value={percent(host.diskGb.total - host.diskGb.free, host.diskGb.total)} />
      </div>
      <div className={stat}>
        <span className={label}>Uptime</span>
        <span className={value}>
          {uptime.main} <span className={unit}>{uptime.rest}</span>
        </span>
        <span className={cn("flex items-center gap-1.5 text-[13px]", host.healthy ? "text-ok" : "text-danger")}>
          <span className={cn("size-2 rounded-full", host.healthy ? "bg-ok" : "bg-danger")} />
          {host.healthy ? "Server healthy" : "Needs attention"}
        </span>
      </div>
    </section>
  )
}

function Thumb({ form }: { form?: Device["form"] }) {
  const tablet = form === "tablet"
  return (
    <div
      aria-hidden="true"
      className={cn(
        "flex flex-none items-center justify-center rounded-[14px] border border-border bg-surface-2",
        tablet ? "h-[72px] w-24" : "h-[108px] w-16",
      )}
    >
      <div
        className={cn("rounded-[10px] border border-border bg-background", tablet ? "h-14 w-20" : "h-[88px] w-12")}
      />
    </div>
  )
}

export function DeviceCard({ device }: { device: Device }) {
  const power = usePower()
  const awake = isAwake(device.state)
  const unread = device.unread ?? 0
  const state = stateView[device.state]
  const agent = agentRunning(device) ? device.agent : undefined
  const last = agent?.notes.at(-1)
  return (
    <article
      className={cn(
        "flex flex-col gap-4 rounded-2xl bg-card p-5",
        agent ? "border-[1.5px] border-agent" : "border border-border",
      )}
    >
      <div className="flex items-start gap-4">
        <Thumb form={device.form} />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="m-0 truncate text-lg font-semibold">{device.name}</h3>
            {unread > 0 && <Pill tone="ink">{unread} unread</Pill>}
          </div>
          <span className="text-[13px] text-muted-foreground">{deviceSubtitle({ ...device, server: undefined })}</span>
          <div className="flex flex-wrap gap-1.5">
            <Pill tone={state.tone}>
              {device.state === "stopped" && <MoonIcon className="size-3.5" {...icon} />}
              {state.label}
            </Pill>
            {agent && (
              <Pill tone="agent" dot>
                Agent working
              </Pill>
            )}
          </div>
          <span className="text-[13px] text-muted-foreground">
            {device.ramGb !== undefined && `RAM ${device.ramGb} GB · `}
            {awake ? "encoder on while watched" : "starts in about 10 s"}
          </span>
        </div>
      </div>
      {agent && last ? (
        <div className="flex flex-col gap-1.5 rounded-xl bg-agent-soft px-3.5 py-3">
          <div className="flex items-center justify-between gap-2 text-[13px] font-semibold text-agent">
            <span className="flex items-center gap-1.5">
              <BotIcon className="size-4" {...icon} />
              {agent.agent}
            </span>
            {agent.skill && <span className="font-medium">{agent.skill}</span>}
          </div>
          <p className="m-0 text-[15px]">{last.note}</p>
          <code className="font-mono text-[13px] text-agent">{last.action}</code>
        </div>
      ) : (
        <p className="m-0 text-[13px] text-muted-foreground">
          {device.lastUsedAt ? `Last used ${device.lastUsedAt}` : "Idle"} ·{" "}
          {unread > 0 ? `${unread} unread notifications` : "No unread notifications"}
        </p>
      )}
      <div className="flex gap-2">
        <Button asChild className={cn(tap, "flex-1")}>
          <Link to="/devices/$deviceId" params={{ deviceId: device.id }}>
            Open
          </Link>
        </Button>
        <Button
          variant="outline"
          className={cn(tap, "flex-1 font-medium")}
          disabled={awake || power.isPending}
          onClick={() => power.mutate({ id: device.id, action: "wake" })}
        >
          Wake
        </Button>
        <Button
          variant="outline"
          className={cn(tap, "flex-1 font-medium")}
          disabled={!awake || power.isPending}
          onClick={() => power.mutate({ id: device.id, action: "sleep" })}
        >
          Sleep
        </Button>
      </div>
    </article>
  )
}

export function ActivityTable({ limit }: { limit?: number }) {
  const activity = useActivity()
  return (
    <QueryView query={activity}>
      {(notes) => (
        <div className="overflow-x-auto rounded-2xl border border-border bg-card">
          <table className="w-full border-collapse text-left text-[15px]">
            <thead>
              <tr className="border-b border-border text-[13px] text-muted-foreground">
                {["Time", "Agent", "Device", "Note", "Action"].map((h) => (
                  <th key={h} scope="col" className="px-4 py-3 font-semibold">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {notes.slice(0, limit).map((n) => (
                <tr key={`${n.at}-${n.action}`} className="border-b border-border last:border-0">
                  <td className="px-4 py-3 font-mono text-[13px] text-muted-foreground">{n.at}</td>
                  <td className="px-4 py-3">
                    <Pill tone="agent">{n.agent}</Pill>
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap">{n.device}</td>
                  <td className="px-4 py-3">{n.note}</td>
                  <td className="px-4 py-3 font-mono text-[13px] text-agent">{n.action}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </QueryView>
  )
}

export function DevicesPage() {
  const host = useHost()
  const server = useServer()
  const devices = useDevices()
  const list = devices.data ?? []
  const busy = {
    ...idle,
    agentRunning: list.some(agentRunning),
    streaming: list.some((d) => d.streaming === true),
    onboarding: devices.isSuccess && list.length === 0,
    error: devices.isError,
  }
  return (
    <>
      <PageHeader
        title="Devices"
        subtitle={
          server.data && (
            <>
              {list.length} {list.length === 1 ? "device" : "devices"} on <Mono>{server.data.name}</Mono>
              {host.data && ` · ${host.data.plan}, ${host.data.arch}`}
            </>
          )
        }
        actions={
          <>
            <Button variant="outline" className={tap}>
              <SmartphoneNfcIcon {...icon} />
              Pair a phone
            </Button>
            <Button className={tap}>
              <PlusIcon {...icon} />
              New device
            </Button>
          </>
        }
      />
      {host.data && <HostStrip host={host.data} />}
      <section aria-labelledby="devices-label" className="flex flex-col gap-3">
        <SectionLabel id="devices-label">On this server</SectionLabel>
        <QueryView query={devices}>
          {(items) => (
            <div className="grid grid-cols-[repeat(auto-fit,minmax(min(280px,100%),1fr))] gap-4">
              {items.map((d) => (
                <DeviceCard key={d.id} device={d} />
              ))}
              <button
                type="button"
                className="flex min-h-48 flex-col items-center justify-center gap-2 rounded-2xl border-[1.5px] border-dashed border-border bg-transparent p-5 text-foreground hover:bg-card"
              >
                <span className="flex size-11 items-center justify-center rounded-xl bg-primary-soft text-primary">
                  <PlusIcon className="size-5" {...icon} />
                </span>
                <span className="font-semibold">New device</span>
                {host.data && (
                  <span className="text-[13px] text-muted-foreground">
                    Room for about {host.data.roomForDevices} more at 2 GB each
                  </span>
                )}
              </button>
            </div>
          )}
        </QueryView>
        <SupportCardSlot page="devices" busy={busy} />
      </section>
      <section aria-labelledby="activity-label" className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <SectionLabel id="activity-label">Recent agent activity</SectionLabel>
          <Link to="/activity" className="text-[15px] font-medium">
            View all
          </Link>
        </div>
        <ActivityTable limit={5} />
      </section>
    </>
  )
}
