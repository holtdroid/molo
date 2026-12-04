import { Link } from "@tanstack/react-router"
import { BotIcon, EllipsisIcon, MoonIcon, PencilIcon, PlusIcon, SmartphoneNfcIcon, Trash2Icon } from "lucide-react"
import { useState } from "react"
import { mode } from "@/api"
import type { Device, HostStats } from "@/api/types"
import {
  useActivity,
  useDeleteDevice,
  useDevices,
  useHost,
  usePower,
  useUpdateDevice,
  useServer,
  useSettings,
} from "@/api/queries"
import { icon, Meter, Mono, Muted, PageHeader, Panel, Pill, QueryView, SectionLabel, tap } from "@/components/kit"
import { Molo } from "@/components/molo"
import { Collapse, Presence, PresenceItem } from "@/components/motion"
import { OwnerApprovals } from "@/components/approvals"
import { OwnerPrompts } from "@/components/card-actions"
import { NewDeviceForm } from "@/components/new-device"
import { SupportCardSlot } from "@/components/support-card"
import { WidgetsArea } from "@/components/widgets-area"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { agentRunning, deviceSubtitle, isAwake, listPollMs, slotsLine, stateView, transitioning } from "@/lib/device"
import { errorMessage } from "@/lib/errors"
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

function RenameForm({ device, onDone }: { device: Device; onDone: () => void }) {
  const rename = useUpdateDevice()
  const [name, setName] = useState(device.name)
  return (
    <form
      className="flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        rename.mutate({ id: device.id, name: name.trim() }, { onSuccess: onDone })
      }}
    >
      <Label htmlFor={`rename-${device.id}`}>New name</Label>
      <Input
        id={`rename-${device.id}`}
        autoFocus
        required
        maxLength={64}
        value={name}
        onChange={(e) => setName(e.target.value)}
        className="h-11 rounded-xl"
      />
      {rename.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(rename.error)}
        </Muted>
      )}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={rename.isPending || !name.trim()}>
          Save
        </Button>
        <Button type="button" variant="outline" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function DeleteConfirm({ device, onDone }: { device: Device; onDone: () => void }) {
  const remove = useDeleteDevice()
  return (
    <div
      role="alertdialog"
      aria-labelledby={`delete-${device.id}`}
      className="flex flex-col gap-2 rounded-xl bg-danger-soft p-3.5"
    >
      <span id={`delete-${device.id}`} className="font-semibold text-danger">
        Delete {device.name}?
      </span>
      <Muted className="text-[15px] text-foreground">
        Its apps, accounts and files go away with it. This can&apos;t be undone.
      </Muted>
      {remove.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(remove.error)}
        </Muted>
      )}
      <div className="flex gap-2">
        <Button
          variant="destructive"
          className={tap}
          disabled={remove.isPending}
          onClick={() => remove.mutate(device.id, { onSuccess: onDone })}
        >
          {remove.isPending ? "Deleting…" : "Delete"}
        </Button>
        <Button variant="outline" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </div>
  )
}

export function DeviceCard({ device, slots }: { device: Device; slots?: number }) {
  const power = usePower()
  const [editing, setEditing] = useState<"rename" | "delete" | null>(null)
  const awake = isAwake(device.state)
  const busy = transitioning(device.state) || power.isPending
  const unread = device.unread ?? 0
  const state = stateView[device.state]
  const agent = agentRunning(device) ? device.agent : undefined
  const last = agent?.notes.at(-1)
  return (
    <article
      className={cn(
        "flex flex-1 flex-col gap-4 rounded-2xl bg-card p-5",
        agent ? "border-[1.5px] border-agent" : "border border-border",
      )}
    >
      <div className="flex items-start gap-4">
        <Thumb form={device.form} />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="m-0 truncate text-lg font-semibold">{device.name}</h3>
            <div className="flex items-center gap-1">
              {unread > 0 && <Pill tone="ink">{unread} unread</Pill>}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-11 rounded-xl"
                    aria-label={`More for ${device.name}`}
                  >
                    <EllipsisIcon className="size-5" {...icon} />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setEditing("rename")}>
                    <PencilIcon {...icon} />
                    Rename
                  </DropdownMenuItem>
                  <DropdownMenuItem variant="destructive" onSelect={() => setEditing("delete")}>
                    <Trash2Icon {...icon} />
                    Delete
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
          <span className="text-[13px] text-muted-foreground">{deviceSubtitle({ ...device, server: undefined })}</span>
          <div className="flex flex-wrap gap-1.5">
            <Pill tone={state.tone} dot={transitioning(device.state)}>
              {device.state === "stopped" && <MoonIcon className="size-3.5" {...icon} />}
              {state.label}
            </Pill>
            {agent && (
              <Pill tone="agent" dot>
                Agent working
              </Pill>
            )}
          </div>
          {device.state === "failed" && device.reason && (
            <span className="text-[13px] text-danger">{device.reason}</span>
          )}
        </div>
      </div>
      {agent && last && (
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
      )}
      {editing === "rename" && <RenameForm device={device} onDone={() => setEditing(null)} />}
      {editing === "delete" && <DeleteConfirm device={device} onDone={() => setEditing(null)} />}
      {power.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(power.error, slots)}
        </Muted>
      )}
      <div className="flex gap-2">
        <Button asChild className={cn(tap, "flex-1")}>
          <Link to="/devices/$deviceId" params={{ deviceId: device.id }}>
            Open
          </Link>
        </Button>
        {awake ? (
          <Button
            variant="outline"
            className={cn(tap, "flex-1 font-medium")}
            disabled={busy}
            onClick={() => power.mutate({ id: device.id, action: "sleep" })}
          >
            Sleep
          </Button>
        ) : (
          <Button
            variant="outline"
            className={cn(tap, "flex-1 font-medium")}
            disabled={busy}
            onClick={() => power.mutate({ id: device.id, action: "wake" })}
          >
            {device.state === "failed" ? "Try again" : "Wake"}
          </Button>
        )}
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

function FirstDevice() {
  return (
    <Panel className="flex flex-wrap items-start gap-8 p-6 sm:p-8">
      <div className="flex max-w-[40ch] flex-[1_1_260px] flex-col gap-3">
        <Molo pose="wave" size={96} />
        <h2 className="m-0 text-xl font-bold">Create your first device</h2>
        <p className="m-0 text-[15px] text-muted-foreground">
          A device is a phone that lives on this server. It keeps its apps, accounts and files between visits. Use it
          from any browser, or let an AI agent work on it while you watch.
        </p>
      </div>
      <div className="min-w-0 flex-[1_1_320px]">
        <NewDeviceForm submitLabel="Create and open" />
      </div>
    </Panel>
  )
}

export function DevicesPage() {
  const host = useHost()
  const server = useServer()
  const settings = useSettings().data
  const devices = useDevices(listPollMs)
  const [creating, setCreating] = useState(false)
  const list = devices.data ?? []
  const fixtures = mode === "fixtures"
  const slots = settings?.devices?.slots.total
  const busy = {
    ...idle,
    agentRunning: list.some(agentRunning),
    streaming: list.some((d) => d.streaming === true),
    onboarding: devices.isSuccess && list.length === 0,
    error: devices.isError,
  }
  const empty = devices.isSuccess && list.length === 0
  return (
    <>
      <PageHeader
        title="Devices"
        subtitle={
          server.data && (
            <>
              {list.length} {list.length === 1 ? "device" : "devices"} on <Mono>{server.data.name}</Mono>
              {settings?.devices && ` · ${slotsLine(settings.devices)}`}
              {host.data && ` · ${host.data.plan}, ${host.data.arch}`}
            </>
          )
        }
        actions={
          !empty && (
            <>
              {fixtures && (
                <Button variant="outline" className={tap}>
                  <SmartphoneNfcIcon {...icon} />
                  Pair a phone
                </Button>
              )}
              <Button className={tap} onClick={() => setCreating(true)} disabled={creating}>
                <PlusIcon {...icon} />
                New device
              </Button>
            </>
          )
        }
      />
      {host.data && <HostStrip host={host.data} />}
      <Collapse open={creating && !empty}>
        <Panel aria-label="New device" className="max-w-[560px]">
          <NewDeviceForm onCancel={() => setCreating(false)} />
        </Panel>
      </Collapse>
      <section aria-labelledby="devices-label" className="flex flex-col gap-3">
        <SectionLabel id="devices-label">On this server</SectionLabel>
        <QueryView query={devices}>
          {(items) =>
            items.length === 0 ? (
              <FirstDevice />
            ) : (
              <div className="relative grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
                <Presence>
                  {items.map((d) => (
                    <PresenceItem key={d.id} className="flex min-w-0 flex-col">
                      <DeviceCard device={d} slots={slots} />
                    </PresenceItem>
                  ))}
                </Presence>
              </div>
            )
          }
        </QueryView>
        <SupportCardSlot page="devices" busy={busy} />
      </section>
      <OwnerApprovals />
      <OwnerPrompts />
      <WidgetsArea />
      {fixtures && (
        <section aria-labelledby="activity-label" className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <SectionLabel id="activity-label">Recent agent activity</SectionLabel>
            <Link to="/activity" className="text-[15px] font-medium">
              View all
            </Link>
          </div>
          <ActivityTable limit={5} />
        </section>
      )}
    </>
  )
}
