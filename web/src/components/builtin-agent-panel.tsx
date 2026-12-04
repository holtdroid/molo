import { useEffect, useState } from "react"
import { toast } from "sonner"
import type { AgentBackendName, AgentSettings } from "@/api/types"
import { useAgentBackendAction, useAgentStatus, useDevices, usePutAgent } from "@/api/queries"
import { BuiltinAgentSettings } from "@/components/agent-settings"
import { ConfirmItsYou, needsRecentSignIn } from "@/components/confirm-its-you"
import { QueryView } from "@/components/kit"
import { backendLabel, type BackendAction } from "@/lib/agent"
import { errorMessage } from "@/lib/errors"

export function useNow(everyMs = 30_000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), everyMs)
    return () => clearInterval(t)
  }, [everyMs])
  return now
}

export function BuiltinAgentPanel() {
  const now = useNow()
  const status = useAgentStatus()
  const devices = (useDevices().data ?? []).map((d) => ({ id: d.id, name: d.name }))
  const put = usePutAgent()
  const action = useAgentBackendAction()
  const [attempt, setAttempt] = useState<AgentSettings>()
  const save = (settings: AgentSettings) => {
    setAttempt(settings)
    put.mutate(settings, { onSuccess: () => toast.success("Saved") })
  }
  const backend = (name: AgentBackendName, act: BackendAction, code?: string) =>
    action.mutate(
      { backend: name, action: act, code },
      {
        onSuccess: () => {
          if (act === "install") toast.success(`Installing ${backendLabel(name)}`)
          if (act === "code") toast.success(`Signed in to ${backendLabel(name)}`)
        },
      },
    )
  const reauth = put.error && needsRecentSignIn(put.error)
  return (
    <QueryView query={status}>
      {(s) => (
        <BuiltinAgentSettings
          status={s}
          now={now}
          devices={devices}
          saving={put.isPending}
          error={put.error && !reauth ? errorMessage(put.error) : undefined}
          reauth={
            reauth && attempt ? (
              <ConfirmItsYou purpose="change what the agent may do" onConfirmed={() => save(attempt)} />
            ) : undefined
          }
          backendBusy={action.isPending ? action.variables.backend : undefined}
          backendError={
            action.error && action.variables
              ? { backend: action.variables.backend, message: errorMessage(action.error) }
              : undefined
          }
          onToggle={(enabled) => save({ ...s.settings, enabled })}
          onSave={save}
          onBackend={backend}
        />
      )}
    </QueryView>
  )
}
