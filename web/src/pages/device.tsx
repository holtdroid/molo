import { Link } from "@tanstack/react-router"
import { HandIcon, LogOutIcon, MoonIcon, PauseIcon, PlayIcon, SquareIcon, SunIcon } from "lucide-react"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import type { Device } from "@/api/types"
import { mode } from "@/api"
import {
  useAgentControl,
  useDevice,
  useDeviceActivity,
  usePower,
  useSetAgentControl,
  useSettings,
  useSnapshotCopying,
  useUpdateDevice,
} from "@/api/queries"
import { AgentFeed } from "@/components/agent-feed"
import { AppBlocksPanel } from "@/components/app-blocks"
import { OwnerApprovals } from "@/components/approvals"
import { AppsTab } from "@/components/apps-tab"
import { HomeScreenTab } from "@/components/launcher-panel"
import { DeviceStage, type ControlMode } from "@/components/device-screen"
import { SnapshotsTab } from "@/components/snapshots-tab"
import { TrafficTab } from "@/components/traffic-tab"
import { icon, Muted, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { CameraTab } from "@/components/camera-tab"
import { currentTask, feedNotes } from "@/lib/activity"
import { actionLabel, queueView } from "@/lib/lease"
import {
  agentRunning,
  deviceSubtitle,
  idleLabel,
  idleNote,
  idleOptions,
  isAwake,
  retryNote,
  stateView,
} from "@/lib/device"
import { errorMessage } from "@/lib/errors"
import { devicePollMs, wakesOnOpen } from "@/lib/screen"
import { cn } from "@/lib/utils"

function ControlToggle({ value, onChange }: { value: ControlMode; onChange: (v: ControlMode) => void }) {
  const base = "min-h-11 rounded-[9px] px-4 text-sm font-semibold"
  return (
    <div role="group" aria-label="Control" className="flex items-center gap-1 rounded-xl bg-surface-2 p-1">
      <span className="px-2 text-[13px] text-muted-foreground">Control</span>
      <button
        type="button"
        aria-pressed={value === "you"}
        onClick={() => onChange("you")}
        className={cn(base, value === "you" ? "bg-card text-foreground shadow-sm" : "text-muted-foreground")}
      >
        You
      </button>
      <button
        type="button"
        aria-pressed={value === "agent"}
        onClick={() => onChange("agent")}
        className={cn(base, value === "agent" ? "bg-agent text-agent-foreground" : "text-muted-foreground")}
      >
        Agent
      </button>
    </div>
  )
}

const actionIcons = { pause: PauseIcon, resume: PlayIcon, takeover: HandIcon, release: LogOutIcon, stop: SquareIcon }

function QueueStrip({ device }: { device: Device }) {
  const stored = useAgentControl(device.id)
  const setControl = useSetAgentControl(device.id)
  if (!stored.data) return null
  const view = queueView(stored.data)
  return (
    <section aria-label="Device queue" className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[13px] font-semibold tracking-[0.06em] text-muted-foreground uppercase">Queue</span>
        <Pill tone={view.tone} dot>
          {view.status}
        </Pill>
      </div>
      <ol className="m-0 flex list-none flex-col gap-1.5 p-0">
        <li className="flex items-center justify-between gap-3">
          <span className="flex min-w-0 items-center gap-2">
            <span className="text-[13px] text-muted-foreground">Now</span>
            <span className="truncate text-[15px] font-medium">{view.holder?.who ?? "Nobody"}</span>
          </span>
          {view.holder && <Pill tone={view.holder.kind === "You" ? "accent" : "agent"}>{view.holder.kind}</Pill>}
        </li>
        {view.waiting.map((w, i) => (
          <li key={w.key} className="flex items-center justify-between gap-3">
            <span className="flex min-w-0 items-center gap-2">
              <span className="w-8 text-[13px] text-muted-foreground">{i + 1}.</span>
              <span className="truncate text-[15px]">{w.who}</span>
            </span>
            <Pill>{w.kind}</Pill>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-2">
        {view.actions.map((a) => {
          const Icon = actionIcons[a]
          return (
            <Button
              key={a}
              variant={a === "stop" ? "destructive" : "outline"}
              className={tap}
              disabled={setControl.isPending}
              onClick={() => setControl.mutate(a)}
            >
              <Icon {...icon} />
              {actionLabel[a]}
            </Button>
          )
        })}
      </div>
      {setControl.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(setControl.error)}
        </Muted>
      )}
    </section>
  )
}

function AgentTab({ device }: { device: Device }) {
  const events = useDeviceActivity(device.id)
  const notes = feedNotes(events)
  const task = currentTask(events)
  const agent = notes.at(-1)?.agent
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h3 className="m-0 text-[17px] font-semibold">{task ?? "Agent activity"}</h3>
        <Muted>{agent ? `by ${agent}` : "What MCP agents and scripts do here shows up live."}</Muted>
      </div>
      <OwnerApprovals deviceId={device.id} />
      <QueueStrip device={device} />
      {notes.length === 0 ? (
        <Muted className="text-[15px]">No agent has acted on this device since the server started.</Muted>
      ) : (
        <AgentFeed notes={notes} />
      )}
      <Muted>
        One executor drives the device at a time: you, then agents, then scripts. Pause and take over survive a restart;
        the activity feed does not.
      </Muted>
      <AppBlocksPanel device={device} />
    </div>
  )
}

function LocationTab() {
  return (
    <form className="flex flex-col gap-4" onSubmit={(e) => e.preventDefault()}>
      <div className="flex items-center justify-between gap-2">
        <h3 className="m-0 text-[17px] font-semibold">Simulated location</h3>
        <Pill tone="warn">Browser and MCP only</Pill>
      </div>
      <Muted className="text-[15px]">
        Apps on this device see this position instead of the server's. The mobile app never offers it; agents set it
        with <code className="font-mono">device.location</code>.
      </Muted>
      <div className="grid grid-cols-2 gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="lat">Latitude</Label>
          <Input id="lat" defaultValue="52.52003" inputMode="decimal" className="h-11 rounded-xl" />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="lon">Longitude</Label>
          <Input id="lon" defaultValue="13.40495" inputMode="decimal" className="h-11 rounded-xl" />
        </div>
      </div>
      <Label className="flex items-start gap-3 font-normal">
        <Checkbox className="mt-0.5" />
        <span className="flex flex-col gap-0.5">
          <span className="font-medium">Follow a route</span>
          <span className="text-[13px] text-muted-foreground">Walk between two points at a steady pace</span>
        </span>
      </Label>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" className={tap}>
          Apply location
        </Button>
        <Button type="button" variant="outline" className={tap}>
          Use server location
        </Button>
      </div>
    </form>
  )
}

function IdleSetting({ device }: { device: Device }) {
  const update = useUpdateDevice()
  if (device.mode !== "on-demand" || device.idleTimeout === undefined) return null
  const id = `idle-${device.id}`
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Label htmlFor={id} className="text-[13px] font-normal text-muted-foreground">
        Sleep when idle for
      </Label>
      <Select
        value={String(device.idleTimeout)}
        disabled={update.isPending}
        onValueChange={(v) => update.mutate({ id: device.id, idleTimeout: Number(v) })}
      >
        <SelectTrigger id={id} className="h-11 w-auto min-w-28 rounded-xl">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {idleOptions(device.idleTimeout).map((s) => (
            <SelectItem key={s} value={String(s)}>
              {idleLabel(s)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {update.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(update.error)}
        </Muted>
      )}
    </div>
  )
}

function ScreenOffSetting({ device }: { device: Device }) {
  const update = useUpdateDevice()
  const id = `screen-off-${device.id}`
  return (
    <div className="flex min-h-11 flex-wrap items-center gap-2">
      <Switch
        id={id}
        checked={device.screenOff}
        disabled={update.isPending}
        onCheckedChange={(on) => update.mutate({ id: device.id, screenOff: on })}
      />
      <Label htmlFor={id} className="text-[13px] font-normal text-muted-foreground">
        Screen off when nobody watches
      </Label>
      {update.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(update.error)}
        </Muted>
      )}
    </div>
  )
}

function EconomySetting({ device }: { device: Device }) {
  const update = useUpdateDevice()
  const id = `economy-${device.id}`
  return (
    <div className="flex min-h-11 flex-wrap items-center gap-2">
      <Switch
        id={id}
        checked={device.economy}
        disabled={update.isPending}
        onCheckedChange={(on) => update.mutate({ id: device.id, economy: on })}
      />
      <Label htmlFor={id} className="text-[13px] font-normal text-muted-foreground">
        Economy mode: 1.5 GB of memory from the next start, no system animations
      </Label>
      {update.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(update.error)}
        </Muted>
      )}
    </div>
  )
}

function Later({ what }: { what: string }) {
  return <Muted className="text-[15px]">{what} arrive with the device tools.</Muted>
}

function DeviceView({ device }: { device: Device }) {
  const power = usePower()
  const copying = useSnapshotCopying(device.id) || device.busy !== undefined
  const [control, setControl] = useState<ControlMode>(agentRunning(device) ? "agent" : "you")
  const awake = isAwake(device.state)
  const state = stateView[device.state]
  const wake = () => power.mutate({ id: device.id, action: "wake" })
  const [openWake] = useState(() => wakesOnOpen(device))
  const opened = useRef(false)
  const wakeOnOpen = useEffectEvent(() => {
    if (opened.current || !openWake) return
    opened.current = true
    wake()
  })
  useEffect(() => wakeOnOpen(), [])
  const waking = (power.isPending && power.variables.action === "wake") || (openWake && power.isIdle)
  const slots = useSettings().data?.devices?.slots.total
  const wakeError = power.isError && power.variables.action === "wake" ? errorMessage(power.error, slots) : undefined
  const sleepError = power.isError && power.variables.action === "sleep" ? errorMessage(power.error) : undefined
  return (
    <>
      <header className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 flex-col gap-1">
          <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-[13px] text-muted-foreground">
            <Link to="/devices">Devices</Link>
            <span aria-hidden="true">/</span>
            <span aria-current="page">{device.name}</span>
          </nav>
          <h1 className="m-0 flex items-center gap-3 text-2xl font-bold">
            {device.name}
            <Pill tone={state.tone}>
              {state.label}
              {device.streaming ? " · streaming" : ""}
            </Pill>
          </h1>
          <Muted>{deviceSubtitle(device)}</Muted>
          {idleNote(device) && <Muted>{idleNote(device)}</Muted>}
          {device.retry && <Muted className="text-danger">{retryNote(device)}</Muted>}
          {sleepError && (
            <Muted role="alert" className="text-danger">
              {sleepError}
            </Muted>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <Button
            variant="outline"
            className={tap}
            disabled={power.isPending || copying}
            onClick={() => power.mutate({ id: device.id, action: awake ? "sleep" : "wake" })}
          >
            {awake ? <MoonIcon {...icon} /> : <SunIcon {...icon} />}
            {awake ? "Sleep" : "Wake"}
          </Button>
          <ControlToggle value={control} onChange={setControl} />
          <IdleSetting device={device} />
          <ScreenOffSetting device={device} />
          <EconomySetting device={device} />
        </div>
      </header>
      <div className="flex flex-wrap gap-6">
        <div className="min-w-0 flex-[999_1_520px]">
          <DeviceStage
            device={device}
            control={control}
            stream={mode === "http"}
            wakePending={waking}
            wakeError={wakeError}
            onWake={wake}
          />
        </div>
        <aside className="min-w-0 flex-[1_1_360px]">
          <Tabs defaultValue="agent" className="rounded-2xl border border-border bg-card p-5">
            <TabsList aria-label="Device panel" className="flex h-auto w-full flex-wrap justify-start">
              {(mode === "fixtures"
                ? [
                    "Agent",
                    "Apps",
                    "Home screen",
                    "Snapshots",
                    "Traffic",
                    "Camera",
                    "Location",
                    "Sensors",
                    "Files",
                    "DevTools",
                    "Frida",
                  ]
                : ["Agent", "Apps", "Home screen", "Snapshots", "Traffic", "Camera"]
              ).map((t) => (
                <TabsTrigger key={t} value={t.toLowerCase().replace(" ", "-")} className="min-h-9 flex-none px-3">
                  {t}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value="agent" className="pt-4">
              <AgentTab device={device} />
            </TabsContent>
            <TabsContent value="apps" className="pt-4">
              <AppsTab device={device} />
            </TabsContent>
            <TabsContent value="home-screen" className="pt-4">
              <HomeScreenTab device={device} />
            </TabsContent>
            <TabsContent value="snapshots" className="pt-4">
              <SnapshotsTab device={device} />
            </TabsContent>
            <TabsContent value="traffic" className="pt-4">
              <TrafficTab device={device} />
            </TabsContent>
            <TabsContent value="camera" className="pt-4">
              <CameraTab device={device} />
            </TabsContent>
            <TabsContent value="location" className="pt-4">
              <LocationTab />
            </TabsContent>
            <TabsContent value="sensors" className="pt-4">
              <Later what="Sensor controls" />
            </TabsContent>
            <TabsContent value="files" className="pt-4">
              <Later what="File transfers" />
            </TabsContent>
            <TabsContent value="devtools" className="pt-4">
              <Later what="In-app browser DevTools" />
            </TabsContent>
            <TabsContent value="frida" className="pt-4">
              <Later what="Frida scripts" />
            </TabsContent>
          </Tabs>
        </aside>
      </div>
    </>
  )
}

export function DevicePage({ deviceId }: { deviceId: string }) {
  const device = useDevice(deviceId, devicePollMs)
  return <QueryView query={device}>{(d) => <DeviceView key={d.id} device={d} />}</QueryView>
}
