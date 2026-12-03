import { Link } from "@tanstack/react-router"
import {
  CameraIcon,
  ClipboardIcon,
  HandIcon,
  KeyboardIcon,
  MoonIcon,
  PauseIcon,
  PlayIcon,
  RotateCwIcon,
  SquareIcon,
  SunIcon,
  Volume2Icon,
} from "lucide-react"
import { useState } from "react"
import type { Device } from "@/api/types"
import { useAgentControl, useDevice, useDeviceActivity, usePower, useSetAgentControl } from "@/api/queries"
import { AgentFeed } from "@/components/agent-feed"
import { DeviceScreen, type ControlMode } from "@/components/device-screen"
import { icon, Muted, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { controlState, currentTask, feedNotes } from "@/lib/activity"
import { agentRunning, deviceSubtitle, isAwake, stateView } from "@/lib/device"
import { cn } from "@/lib/utils"

const defaultScreen = { width: 1080, height: 2400 }

const tools = [
  { label: "Rotate", Icon: RotateCwIcon },
  { label: "Volume", Icon: Volume2Icon },
  { label: "Screenshot", Icon: CameraIcon },
  { label: "Keyboard", Icon: KeyboardIcon },
  { label: "Clipboard", Icon: ClipboardIcon },
]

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
        className={cn(base, value === "agent" ? "bg-agent text-white" : "text-muted-foreground")}
      >
        Agent
      </button>
    </div>
  )
}

function Stage({ device, control }: { device: Device; control: ControlMode }) {
  const active = isAwake(device.state)
  const screen = device.screen ?? defaultScreen
  const agent = agentRunning(device) && control === "agent" ? device.agent : undefined
  return (
    <section
      aria-label="Device screen"
      className="relative flex min-h-[640px] flex-col gap-3 rounded-3xl bg-stage p-5 text-stage-foreground"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 text-[13px]">
        {agent ? (
          <span className="flex items-center gap-2 rounded-full bg-agent px-3 py-1 font-semibold text-white">
            Agent · {agent.agent} is tapping
          </span>
        ) : (
          <span className="text-stage-foreground/70">{active ? "You are in control" : "Asleep"}</span>
        )}
        <span className="font-mono text-stage-foreground/70">
          {screen.width}×{screen.height}
        </span>
      </div>
      <div className="flex flex-1 items-center justify-center gap-4">
        <DeviceScreen
          deviceId={device.id}
          width={screen.width}
          height={screen.height}
          control={control}
          active={active}
          className={device.form === "tablet" ? "w-full max-w-[640px]" : "h-[560px]"}
        />
        <div role="toolbar" aria-label="Device tools" aria-orientation="vertical" className="flex flex-col gap-2">
          {tools.map(({ label, Icon }) => (
            <button
              key={label}
              type="button"
              aria-label={label}
              disabled={!active}
              className="flex size-11 items-center justify-center rounded-xl bg-white/8 text-stage-foreground hover:bg-white/15 disabled:opacity-40"
            >
              <Icon className="size-5" {...icon} />
            </button>
          ))}
        </div>
      </div>
    </section>
  )
}

function AgentTab({ device }: { device: Device }) {
  const events = useDeviceActivity(device.id)
  const stored = useAgentControl(device.id)
  const setControl = useSetAgentControl(device.id)
  const state = controlState(events) ?? stored.data ?? "running"
  const notes = feedNotes(events)
  const task = currentTask(events)
  const agent = notes.at(-1)?.agent
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h3 className="m-0 text-[17px] font-semibold">{task ?? "Agent activity"}</h3>
          <Muted>{agent ? `by ${agent}` : "What MCP agents do here shows up live."}</Muted>
        </div>
        <Pill tone={state === "running" ? "agent" : "warn"} dot>
          {state === "running" ? "Agents allowed" : state === "paused" ? "Paused" : "Stopped"}
        </Pill>
      </div>
      {notes.length === 0 ? (
        <Muted className="text-[15px]">No agent has acted on this device since the server started.</Muted>
      ) : (
        <AgentFeed notes={notes} />
      )}
      <div className="flex flex-wrap gap-2">
        {state === "running" ? (
          <>
            <Button
              variant="outline"
              className={tap}
              disabled={setControl.isPending}
              onClick={() => setControl.mutate("pause")}
            >
              <PauseIcon {...icon} />
              Pause
            </Button>
            <Button
              variant="outline"
              className={tap}
              disabled={setControl.isPending}
              onClick={() => setControl.mutate("pause")}
            >
              <HandIcon {...icon} />
              Take over
            </Button>
          </>
        ) : (
          <Button
            variant="outline"
            className={tap}
            disabled={setControl.isPending}
            onClick={() => setControl.mutate("resume")}
          >
            <PlayIcon {...icon} />
            Resume
          </Button>
        )}
        <Button
          variant="destructive"
          className={tap}
          disabled={setControl.isPending || state === "stopped"}
          onClick={() => setControl.mutate("stop")}
        >
          <SquareIcon {...icon} />
          Stop
        </Button>
      </div>
      <Muted>Activity lives in the server&apos;s memory: a restart clears it and lets agents act again.</Muted>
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

function Later({ what }: { what: string }) {
  return <Muted className="text-[15px]">{what} arrive with the device tools.</Muted>
}

function DeviceView({ device }: { device: Device }) {
  const power = usePower()
  const [control, setControl] = useState<ControlMode>(agentRunning(device) ? "agent" : "you")
  const awake = isAwake(device.state)
  const state = stateView[device.state]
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
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <Button variant="outline" className={tap} disabled={!awake}>
            <CameraIcon {...icon} />
            Snapshot
          </Button>
          <Button
            variant="outline"
            className={tap}
            disabled={power.isPending}
            onClick={() => power.mutate({ id: device.id, action: awake ? "sleep" : "wake" })}
          >
            {awake ? <MoonIcon {...icon} /> : <SunIcon {...icon} />}
            {awake ? "Sleep" : "Wake"}
          </Button>
          <ControlToggle value={control} onChange={setControl} />
        </div>
      </header>
      <div className="flex flex-wrap gap-6">
        <div className="min-w-0 flex-[999_1_520px]">
          <Stage device={device} control={control} />
        </div>
        <aside className="min-w-0 flex-[1_1_360px]">
          <Tabs defaultValue="agent" className="rounded-2xl border border-border bg-card p-5">
            <TabsList aria-label="Device panel" className="flex h-auto w-full flex-wrap justify-start">
              {["Agent", "Location", "Sensors", "Files", "DevTools", "Frida"].map((t) => (
                <TabsTrigger key={t} value={t.toLowerCase()} className="min-h-9 flex-none px-3">
                  {t}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value="agent" className="pt-4">
              <AgentTab device={device} />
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
  const device = useDevice(deviceId)
  return <QueryView query={device}>{(d) => <DeviceView key={d.id} device={d} />}</QueryView>
}
