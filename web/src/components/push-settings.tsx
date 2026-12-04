import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { BellRingIcon } from "lucide-react"
import { useEffect, useId } from "react"
import { toast } from "sonner"
import { api, ApiError } from "@/api"
import { keys, usePush } from "@/api/queries"
import type { PushState } from "@/api/types"
import { icon, Muted, Panel, Pill, QueryView, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { errorMessage } from "@/lib/errors"
import { formatDate } from "@/lib/format"
import {
  browserLabel,
  localSubscription,
  pushSupported,
  pushSync,
  subscribeBrowser,
  subscribeInput,
  unsubscribeBrowser,
} from "@/lib/push"

const label = () => browserLabel(navigator.userAgent)

async function syncPush(state: PushState, qc: QueryClient, ctl: { stop: boolean }) {
  const local = await localSubscription()
  const action = pushSync(state, local)
  if (ctl.stop || action === "none") return
  if (action === "register" && local) await api.subscribePush(subscribeInput(local, label()))
  if (action === "resubscribe" && Notification.permission === "granted")
    await api.subscribePush(subscribeInput(await subscribeBrowser(state.publicKey), label()))
  else if (action !== "register") await unsubscribeBrowser()
  await qc.invalidateQueries({ queryKey: keys.push })
}

export function usePushSync() {
  const state = usePush().data
  const qc = useQueryClient()
  useEffect(() => {
    const ctl = { stop: false }
    if (state && pushSupported()) void syncPush(state, qc, ctl).catch(() => undefined)
    return () => {
      ctl.stop = true
    }
  }, [state, qc])
}

export function PushSettings() {
  const push = usePush()
  const qc = useQueryClient()
  const supported = pushSupported()
  const local = useQuery({ queryKey: keys.pushLocal, queryFn: localSubscription, enabled: supported })
  const switchId = useId()
  const refresh = () => qc.invalidateQueries({ queryKey: keys.push })
  const toggle = useMutation({
    mutationFn: async ({ on, publicKey }: { on: boolean; publicKey: string }) => {
      if (on) {
        const sub = await subscribeBrowser(publicKey)
        await api.subscribePush(subscribeInput(sub, label()))
        return
      }
      const mine = push.data?.subscriptions.find((s) => s.endpoint === local.data?.endpoint)
      if (mine)
        await api
          .unsubscribePush(mine.id)
          .catch((e: unknown) => (e instanceof ApiError && e.status === 404 ? undefined : Promise.reject(e)))
      await unsubscribeBrowser()
    },
    onError: (e) => toast.error(errorMessage(e)),
    onSettled: () => Promise.all([refresh(), qc.invalidateQueries({ queryKey: keys.pushLocal })]),
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.unsubscribePush(id),
    onError: (e) => toast.error(errorMessage(e)),
    onSettled: refresh,
  })
  const test = useMutation({
    mutationFn: () => api.testPush(),
    onSuccess: (r) =>
      r.sent > 0
        ? toast.success(`Sent to ${r.sent} ${r.sent === 1 ? "browser" : "browsers"}`)
        : toast.error(r.dropped > 0 ? "The push services no longer know these browsers" : "Nothing was delivered"),
    onError: (e) => toast.error(errorMessage(e)),
    onSettled: refresh,
  })

  return (
    <QueryView query={push}>
      {(state) => {
        const here = local.data?.endpoint
        const on = Boolean(here && state.subscriptions.some((s) => s.endpoint === here))
        const denied = supported && Notification.permission === "denied"
        return (
          <Panel className="flex flex-col gap-1 p-4">
            <div className="flex items-center justify-between gap-4 py-3">
              <div className="flex flex-col gap-0.5">
                <span id={switchId} className="font-medium">
                  Notifications on this browser
                </span>
                <span className="text-[13px] text-muted-foreground">
                  {!supported
                    ? "This browser can't receive push. On iPhone and iPad, add Molo to the home screen first."
                    : denied
                      ? "The browser blocks notifications for this site. Allow them in its site settings."
                      : "Approvals, agents' notifications and scripts' questions, even with the panel closed."}
                </span>
              </div>
              <Switch
                aria-labelledby={switchId}
                checked={on}
                disabled={!supported || denied || toggle.isPending}
                onCheckedChange={(v) => toggle.mutate({ on: v, publicKey: state.publicKey })}
              />
            </div>
            {!state.persistent && (
              <Muted className="text-[13px]">
                The database is in memory: after a restart the server has a new key, and each browser subscribes again
                when it opens the panel.
              </Muted>
            )}
            {state.subscriptions.map((s) => (
              <div
                key={s.id}
                className="flex flex-wrap items-center justify-between gap-3 border-b border-border py-3 last:border-0"
              >
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span className="flex items-center gap-2 font-medium">
                    {s.label}
                    {s.endpoint === here && <Pill tone="accent">This browser</Pill>}
                  </span>
                  <span className="text-[13px] text-muted-foreground">
                    {`Added ${formatDate(s.createdAt)}`}
                    {s.sentAt && ` · last push ${formatDate(s.sentAt)}`}
                    {s.failures > 0 && ` · ${s.failures} failed in a row`}
                  </span>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  className={tap}
                  disabled={remove.isPending}
                  onClick={() => remove.mutate(s.id)}
                >
                  Remove
                </Button>
              </div>
            ))}
            <div className="flex flex-wrap gap-2 pt-3">
              <Button
                type="button"
                variant="outline"
                className={tap}
                disabled={state.subscriptions.length === 0 || test.isPending}
                onClick={() => test.mutate()}
              >
                <BellRingIcon {...icon} />
                Send a test
              </Button>
            </div>
          </Panel>
        )
      }}
    </QueryView>
  )
}
