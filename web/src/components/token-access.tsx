import { useId, useState } from "react"
import type { McpCapability, McpToken, McpTokenOptions } from "@/api/types"
import { useDevices, useSetMcpTokenAccess } from "@/api/queries"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Label } from "@/components/ui/label"
import { errorMessage } from "@/lib/errors"
import { capabilityInfo, grantOptions, ordered, presetFor, presetInfo, toggle } from "@/lib/tokens"

export function CapabilityPicker({
  options,
  value,
  onChange,
}: {
  options: McpTokenOptions
  value: McpCapability[]
  onChange: (caps: McpCapability[]) => void
}) {
  const legend = useId()
  const preset = presetFor(value, options)
  return (
    <fieldset aria-labelledby={legend} className="m-0 flex flex-col gap-1 border-0 p-0">
      <span id={legend} className="text-[13px] font-semibold">
        Capabilities · {presetInfo[preset].label}
      </span>
      {options.capabilities.map((c) => (
        <Label key={c} className="flex min-h-11 items-start gap-2.5 py-1 font-normal">
          <Checkbox
            className="mt-1"
            checked={value.includes(c)}
            onCheckedChange={(v) => onChange(ordered(toggle(value, c, v === true), options))}
          />
          <span className="flex flex-col">
            <span className="text-[15px] font-semibold">
              {capabilityInfo[c].label} <span className="font-mono text-[13px] text-muted-foreground">{c}</span>
            </span>
            <span className="text-[13px] text-muted-foreground">{capabilityInfo[c].hint}</span>
          </span>
        </Label>
      ))}
    </fieldset>
  )
}

export function DeviceScopePicker({ value, onChange }: { value: string[]; onChange: (ids: string[]) => void }) {
  const legend = useId()
  const devices = useDevices().data ?? []
  return (
    <fieldset aria-labelledby={legend} className="m-0 flex flex-col gap-1 border-0 p-0">
      <span id={legend} className="text-[13px] font-semibold">
        Devices
      </span>
      <Label className="flex min-h-11 items-center gap-2.5 font-normal">
        <Checkbox checked={value.length === 0} onCheckedChange={(v) => v === true && onChange([])} />
        Every device, including new ones
      </Label>
      {devices.map((d) => (
        <Label key={d.id} className="flex min-h-11 items-center gap-2.5 font-normal">
          <Checkbox checked={value.includes(d.id)} onCheckedChange={(v) => onChange(toggle(value, d.id, v === true))} />
          {d.name}
        </Label>
      ))}
    </fieldset>
  )
}

export function TokenAccessForm({
  token,
  options,
  onDone,
}: {
  token: McpToken
  options: McpTokenOptions
  onDone: () => void
}) {
  const save = useSetMcpTokenAccess()
  const [caps, setCaps] = useState<McpCapability[]>(token.capabilities)
  const [devices, setDevices] = useState<string[]>(token.devices)
  const submit = () => save.mutate({ id: token.id, access: { capabilities: caps, devices } }, { onSuccess: onDone })
  const allowed = grantOptions(token, options)
  return (
    <form
      className="flex flex-col gap-3 rounded-xl bg-surface-2 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <CapabilityPicker options={allowed} value={caps} onChange={setCaps} />
      <DeviceScopePicker value={devices} onChange={setDevices} />
      <Muted>
        The agent gets the new access at its next call.
        {token.kind === "oauth" && " A connector keeps to the preset you approved it with."}
      </Muted>
      {save.error &&
        (needsRecentSignIn(save.error) ? (
          <ConfirmItsYou purpose="change the token's access" onConfirmed={submit} />
        ) : (
          <Muted role="alert" className="text-danger">
            {errorMessage(save.error)}
          </Muted>
        ))}
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={caps.length === 0 || save.isPending}>
          Save access
        </Button>
        <Button type="button" variant="outline" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
