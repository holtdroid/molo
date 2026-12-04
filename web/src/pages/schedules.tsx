import { CalendarClockIcon, CheckIcon, PauseIcon, PlayIcon, Trash2Icon } from "lucide-react"
import type { Schedule } from "@/api/types"
import { useScheduleAction, useSchedules } from "@/api/queries"
import { icon, Mono, Muted, PageHeader, Panel, Pill, QueryView, SectionLabel, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { describeSchedule, groupBySlug, paramsText, scheduleStateView, waitingForApproval } from "@/lib/agents"
import { errorMessage } from "@/lib/errors"
import { formatDateTime } from "@/lib/format"
import { runTone } from "@/lib/tasks"

function ScheduleCard({ s, approval }: { s: Schedule; approval?: boolean }) {
  const action = useScheduleAction()
  const state = scheduleStateView[s.state]
  const params = paramsText(s.params)
  const busy = action.isPending
  const run = (a: "approve" | "pause" | "resume" | "delete") => action.mutate({ id: s.id, rev: s.rev, action: a })
  return (
    <li className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <span className="font-semibold">
            {approval ? `${s.script || s.slug} · ` : ""}
            {describeSchedule(s)}
          </span>
          <span className="text-[13px] text-muted-foreground">
            Added by {s.createdBy} · {formatDateTime(s.createdAt)}
          </span>
        </div>
        <Pill tone={state.tone}>{state.label}</Pill>
      </div>
      {s.note && <p className="m-0 text-[15px]">{s.note}</p>}
      <dl className="m-0 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-[14px]">
        <dt className="text-muted-foreground">Script</dt>
        <dd className="m-0">
          <Mono>{s.slug}</Mono>
        </dd>
        {s.needs.length > 0 && (
          <>
            <dt className="text-muted-foreground">Needs</dt>
            <dd className="m-0 flex flex-wrap gap-1">
              {s.needs.map((n) => (
                <Pill key={n} tone="accent" className="font-mono">
                  {n}
                </Pill>
              ))}
            </dd>
          </>
        )}
        {s.secrets.length > 0 && (
          <>
            <dt className="text-muted-foreground">Secrets</dt>
            <dd className="m-0 font-mono text-[13px]">{s.secrets.join(", ")}</dd>
          </>
        )}
        {s.stages.length > 0 && (
          <>
            <dt className="text-muted-foreground">Stages</dt>
            <dd className="m-0 font-mono text-[13px]">{s.stages.join(", ")}</dd>
          </>
        )}
        {params && (
          <>
            <dt className="text-muted-foreground">Params</dt>
            <dd className="m-0 font-mono text-[13px] break-all">{params}</dd>
          </>
        )}
        {s.device && (
          <>
            <dt className="text-muted-foreground">Device</dt>
            <dd className="m-0">{s.device}</dd>
          </>
        )}
        {s.approvedRev && (
          <>
            <dt className="text-muted-foreground">Approved</dt>
            <dd className="m-0">
              <Mono>{s.approvedRev.slice(0, 12)}</Mono>
              {s.approvedAt ? ` · ${formatDateTime(s.approvedAt)}` : ""}
            </dd>
          </>
        )}
        {s.nextAt && (
          <>
            <dt className="text-muted-foreground">Next run</dt>
            <dd className="m-0">{formatDateTime(s.nextAt)}</dd>
          </>
        )}
        {s.lastAt && (
          <>
            <dt className="text-muted-foreground">Last</dt>
            <dd className="m-0 flex flex-wrap items-center gap-2">
              {formatDateTime(s.lastAt)}
              {s.lastStatus && <Pill tone={runTone[s.lastStatus]}>{s.lastStatus}</Pill>}
            </dd>
          </>
        )}
      </dl>
      {s.lastSkip && <Muted>Skipped: {s.lastSkip}</Muted>}
      {s.state === "needs_approval" && (
        <Muted>
          The script or a script it stages changed since you approved it. Review the change, then approve again.
        </Muted>
      )}
      <div className="flex flex-wrap gap-2">
        {(s.state === "pending" || s.state === "needs_approval") && (
          <Button className={tap} disabled={busy} onClick={() => run("approve")}>
            <CheckIcon {...icon} />
            Approve
          </Button>
        )}
        {s.state === "active" && (
          <Button variant="outline" className={tap} disabled={busy} onClick={() => run("pause")}>
            <PauseIcon {...icon} />
            Pause
          </Button>
        )}
        {s.state === "disabled" && (
          <Button variant="outline" className={tap} disabled={busy} onClick={() => run("resume")}>
            <PlayIcon {...icon} />
            Resume
          </Button>
        )}
        <Button variant="ghost" className={tap} disabled={busy} onClick={() => run("delete")}>
          <Trash2Icon {...icon} />
          {s.state === "pending" ? "Decline" : "Delete"}
        </Button>
      </div>
      {action.error && (
        <Muted role="alert" className="text-danger">
          {errorMessage(action.error)}
        </Muted>
      )}
    </li>
  )
}

export function SchedulesPage() {
  const schedules = useSchedules()
  const waiting = waitingForApproval(schedules.data ?? [])
  return (
    <>
      <PageHeader
        title="Schedules"
        subtitle={
          waiting.length > 0
            ? `${waiting.length} waiting for your approval`
            : "Scripts that agents asked to run on a schedule"
        }
      />
      <QueryView query={schedules}>
        {(list) =>
          list.length === 0 ? (
            <Panel className="flex items-center gap-3 text-[15px] text-muted-foreground">
              <CalendarClockIcon {...icon} />
              No schedules yet. Agents add them with molo_studio schedule.add; each one waits for your approval.
            </Panel>
          ) : (
            <div className="flex flex-col gap-7">
              {waiting.length > 0 && (
                <section aria-labelledby="approvals" className="flex flex-col gap-3">
                  <SectionLabel id="approvals">Waiting for approval</SectionLabel>
                  <Muted>
                    An approval is bound to the script as it is now. A new save of the script, or of a script it stages,
                    needs a new approval. Scheduled runs wait behind you, agents and manual runs, and skip a paused
                    device.
                  </Muted>
                  <ul className="m-0 flex list-none flex-col gap-3 p-0">
                    {waiting.map((s) => (
                      <ScheduleCard key={s.id} s={s} approval />
                    ))}
                  </ul>
                </section>
              )}
              {groupBySlug(list.filter((s) => !waiting.includes(s))).map((g) => (
                <section key={g.slug} aria-label={g.name} className="flex flex-col gap-3">
                  <SectionLabel>{g.name}</SectionLabel>
                  <ul className="m-0 flex list-none flex-col gap-3 p-0">
                    {g.schedules.map((s) => (
                      <ScheduleCard key={s.id} s={s} />
                    ))}
                  </ul>
                </section>
              ))}
            </div>
          )
        }
      </QueryView>
    </>
  )
}
