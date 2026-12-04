import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { TriangleAlertIcon } from "lucide-react"
import { useState } from "react"
import { api } from "@/api"
import { keys, useAuth } from "@/api/queries"
import type { McpPreset, OAuthParams, OAuthRequest } from "@/api/types"
import { AuthLayout } from "@/components/auth-layout"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { errorMessage } from "@/lib/errors"
import { capabilityLabel, defaultCapabilities, oauthParams, optInCapabilities } from "@/lib/oauth"
import { presetInfo } from "@/lib/tokens"
import { cn } from "@/lib/utils"

type GrantPreset = Exclude<McpPreset, "custom">

const grantPresets: GrantPreset[] = ["assistant", "automation", "viewer"]
const presetLabel = (p: GrantPreset) => `${presetInfo[p].label}: ${presetInfo[p].hint}`

const toggle = (list: string[], v: string, on: boolean) => (on ? [...list, v] : list.filter((x) => x !== v))

export function OAuthPage() {
  const [params] = useState(() => oauthParams(globalThis.location?.search ?? ""))
  const auth = useAuth()
  const request = useQuery({
    queryKey: ["oauth-request", params],
    queryFn: () => api.oauthRequest(params),
    retry: false,
  })
  const qc = useQueryClient()

  if (request.isError) {
    return (
      <AuthLayout title="Can't connect" subtitle="The app that sent you here made a request Molo can't accept.">
        <Muted role="alert" className="text-center text-danger">
          {errorMessage(request.error)}
        </Muted>
      </AuthLayout>
    )
  }
  if (!request.data || !auth.data) {
    return <AuthLayout title="Connect an app">{null}</AuthLayout>
  }
  const client = request.data.client
  if (auth.data.setupRequired) {
    return (
      <AuthLayout title="Molo isn't set up yet">
        <Muted className="text-center">
          Open the setup link from the server log first, then add the connector again.
        </Muted>
      </AuthLayout>
    )
  }
  if (!auth.data.signedIn) {
    return (
      <AuthLayout title={`Connect ${client}`} subtitle="Sign in to your Molo server first.">
        <ConfirmItsYou
          purpose={`connect ${client}`}
          onConfirmed={() => qc.invalidateQueries({ queryKey: keys.auth })}
        />
      </AuthLayout>
    )
  }
  return <Consent params={params} request={request.data} />
}

function Consent({ params, request }: { params: OAuthParams; request: OAuthRequest }) {
  const [preset, setPreset] = useState<GrantPreset>(request.requested.includes("input") ? "assistant" : "viewer")
  const presetCaps = request.presets[preset] ?? []
  const [picked, setPicked] = useState<Record<string, string[]>>({})
  const caps = picked[preset] ?? defaultCapabilities(presetCaps, request.requested)
  const [allDevices, setAllDevices] = useState(true)
  const [chosen, setChosen] = useState<string[]>([])
  const devices = useQuery({ queryKey: keys.devices, queryFn: () => api.devices() })
  const decide = useMutation({
    mutationFn: (approve: boolean) =>
      api.decideOAuth({
        request: params,
        approve,
        ...(approve && { preset, capabilities: caps, devices: allDevices ? [] : chosen }),
      }),
    onSuccess: (to) => globalThis.location.assign(to),
  })
  const reauth = decide.error && needsRecentSignIn(decide.error)
  const ready = caps.length > 0 && (allDevices || chosen.length > 0)

  return (
    <AuthLayout
      title={`Connect ${request.client}`}
      subtitle={
        <>
          It will go back to <span className="font-mono text-foreground">{request.redirectHost}</span> with access to
          your devices.
        </>
      }
    >
      {request.loopback && (
        <div role="note" className="flex gap-2 rounded-xl bg-warn-soft p-3 text-[14px] text-warn">
          <TriangleAlertIcon {...icon} className="mt-0.5 shrink-0" />
          It goes back to a program on this computer. Approve only if you just added Molo in an app here.
        </div>
      )}
      <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
        <legend className="mb-2 font-semibold">Access</legend>
        <RadioGroup value={preset} onValueChange={(v) => setPreset(v as GrantPreset)}>
          {grantPresets.map((p) => (
            <div key={p} className="flex min-h-11 items-center gap-3">
              <RadioGroupItem id={`preset-${p}`} value={p} />
              <Label htmlFor={`preset-${p}`}>{presetLabel(p)}</Label>
            </div>
          ))}
        </RadioGroup>
        <div className="flex flex-col gap-1 rounded-xl bg-surface-2 p-3">
          {presetCaps.map((c) => (
            <div key={c} className="flex min-h-9 items-center gap-3">
              <Checkbox
                id={`cap-${c}`}
                checked={caps.includes(c)}
                onCheckedChange={(on) => setPicked({ ...picked, [preset]: toggle(caps, c, on === true) })}
              />
              <Label htmlFor={`cap-${c}`} className="font-normal">
                {capabilityLabel(c)}
                {optInCapabilities.includes(c) && (
                  <span className="block text-[13px] text-warn">
                    Off unless you tick it: request bodies can hold the apps' session tokens.
                  </span>
                )}
              </Label>
            </div>
          ))}
        </div>
      </fieldset>
      <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
        <legend className="mb-2 font-semibold">Devices</legend>
        <div className="flex min-h-11 items-center gap-3">
          <Checkbox id="all-devices" checked={allDevices} onCheckedChange={(on) => setAllDevices(on === true)} />
          <Label htmlFor="all-devices">Every device, including new ones</Label>
        </div>
        {!allDevices && (
          <div className="flex flex-col gap-1 rounded-xl bg-surface-2 p-3">
            {devices.data?.length === 0 && <Muted>No devices yet.</Muted>}
            {devices.data?.map((d) => (
              <div key={d.id} className="flex min-h-9 items-center gap-3">
                <Checkbox
                  id={`device-${d.id}`}
                  checked={chosen.includes(d.id)}
                  onCheckedChange={(on) => setChosen(toggle(chosen, d.id, on === true))}
                />
                <Label htmlFor={`device-${d.id}`} className="font-normal">
                  {d.name}
                </Label>
              </div>
            ))}
          </div>
        )}
      </fieldset>
      {reauth ? (
        <ConfirmItsYou purpose={`connect ${request.client}`} onConfirmed={() => decide.mutate(true)} />
      ) : (
        decide.error && (
          <Muted role="alert" className="text-center text-danger">
            {errorMessage(decide.error)}
          </Muted>
        )
      )}
      <div className="flex flex-col gap-2">
        <Button className={cn(tap, "w-full")} disabled={!ready || decide.isPending} onClick={() => decide.mutate(true)}>
          Allow
        </Button>
        <Button
          variant="outline"
          className={cn(tap, "w-full")}
          disabled={decide.isPending}
          onClick={() => decide.mutate(false)}
        >
          Deny
        </Button>
      </div>
      <Muted className="text-center">
        The app gets a token that renews itself. See or revoke it in Settings, MCP access.
      </Muted>
    </AuthLayout>
  )
}
