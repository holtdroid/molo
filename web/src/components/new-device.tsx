import { useNavigate } from "@tanstack/react-router"
import { useId, useState } from "react"
import type { DeviceMode } from "@/api/types"
import { useCreateDevice, useDevices, useSettings } from "@/api/queries"
import { Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { defaultDeviceName, modeHint, modeLabel, slotsLine, versionLabel } from "@/lib/device"
import { errorMessage } from "@/lib/errors"
import { cn } from "@/lib/utils"

const modes: DeviceMode[] = ["always-on", "on-demand"]

export function NewDeviceForm({
  onCancel,
  submitLabel = "Create device",
}: {
  onCancel?: () => void
  submitLabel?: string
}) {
  const navigate = useNavigate()
  const settings = useSettings().data
  const existing = useDevices().data ?? []
  const create = useCreateDevice()
  const id = useId()
  const [name, setName] = useState<string | null>(null)
  const [mode, setMode] = useState<DeviceMode>("on-demand")
  const [version, setVersion] = useState<string | null>(null)
  const [economyChoice, setEconomy] = useState<boolean | null>(null)
  const info = settings?.devices
  const economy = economyChoice ?? info?.constrained ?? false
  const versions = info?.versions ?? []
  const chosen = version ?? info?.defaultVersion ?? ""
  const value = name ?? defaultDeviceName(existing)
  const unavailable =
    settings?.devicesError === "unsupported"
      ? "The device provider on this server can't keep devices. Point provider.url at molo provider."
      : settings?.devicesError === "unreachable"
        ? "The server can't reach its device provider right now. Check that molo provider is running."
        : undefined

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(
          { name: value.trim(), mode, android: versions.length > 1 && chosen ? chosen : undefined, economy },
          { onSuccess: (d) => void navigate({ to: "/devices/$deviceId", params: { deviceId: d.id } }) },
        )
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>Name</Label>
        <Input
          id={`${id}-name`}
          required
          maxLength={64}
          value={value}
          onChange={(e) => setName(e.target.value)}
          className="h-11 rounded-xl"
        />
      </div>
      <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
        <legend className="mb-2 text-sm font-medium">When it runs</legend>
        <RadioGroup value={mode} onValueChange={(v) => setMode(v as DeviceMode)} className="gap-2">
          {modes.map((m) => (
            <Label
              key={m}
              htmlFor={`${id}-${m}`}
              className={cn(
                "flex cursor-pointer items-start gap-3 rounded-xl border p-3 font-normal",
                mode === m ? "border-primary bg-primary-soft" : "border-border",
              )}
            >
              <RadioGroupItem id={`${id}-${m}`} value={m} className="mt-1" />
              <span className="flex flex-col gap-0.5">
                <span className="font-semibold">{modeLabel[m]}</span>
                <span className="text-[13px] text-muted-foreground">{modeHint[m]}</span>
              </span>
            </Label>
          ))}
        </RadioGroup>
      </fieldset>
      {versions.length > 1 && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-version`}>System version</Label>
          <Select value={chosen} onValueChange={setVersion}>
            <SelectTrigger id={`${id}-version`} className="h-11 w-full rounded-xl">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {versions.map((v) => (
                <SelectItem key={v} value={v}>
                  {versionLabel(v, { versions })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <div className="flex items-start gap-3">
        <Switch id={`${id}-economy`} checked={economy} onCheckedChange={setEconomy} className="mt-0.5" />
        <Label
          htmlFor={`${id}-economy`}
          className="flex min-w-0 cursor-pointer flex-col items-start gap-0.5 font-normal"
        >
          <span className="font-semibold">Economy mode</span>
          <span className="text-[13px] text-muted-foreground">
            1.5 GB of memory and no system animations.
            {info?.constrained && ` Recommended here: ${info.constrainedReason}.`}
          </span>
        </Label>
      </div>
      {info && <Muted>{slotsLine(info)}. A running device holds one slot.</Muted>}
      {unavailable && (
        <Muted role="alert" className="text-warn">
          {unavailable}
        </Muted>
      )}
      {create.isError && (
        <Muted role="alert" className="text-danger">
          {errorMessage(create.error, info?.slots.total)}
        </Muted>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" className={tap} disabled={create.isPending || !value.trim()}>
          {create.isPending ? "Creating…" : submitLabel}
        </Button>
        {onCancel && (
          <Button type="button" variant="outline" className={tap} onClick={onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  )
}
