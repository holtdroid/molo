import { Link } from "@tanstack/react-router"
import { CalendarClockIcon, FlaskConicalIcon, PlayIcon, PlusIcon } from "lucide-react"
import type { Skill, SkillRunStatus } from "@/api/types"
import { useDevices, useSkills } from "@/api/queries"
import { icon, Muted, Panel, Pill, QueryView, SectionLabel, tap, type Tone } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"

const runTone: Record<SkillRunStatus, Tone> = { ok: "ok", partial: "warn", failed: "danger", dry: "neutral" }

function SkillList({ skills, selected }: { skills: Skill[]; selected: string }) {
  return (
    <aside className="flex min-w-0 flex-[1_1_260px] flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="m-0 flex items-center gap-2 text-lg font-semibold">
          Skills <Pill>{skills.length}</Pill>
        </h2>
        <Button variant="outline" className={tap}>
          <PlusIcon {...icon} />
          New skill
        </Button>
      </div>
      <div className="flex flex-col gap-2">
        {skills.map((s) => (
          <Link
            key={s.id}
            to="/skills/$skillId"
            params={{ skillId: s.id }}
            aria-current={s.id === selected ? "page" : undefined}
            className={cn(
              "flex flex-col gap-1 rounded-2xl border bg-card p-4 text-foreground no-underline hover:text-foreground",
              s.id === selected ? "border-primary ring-1 ring-primary" : "border-border",
            )}
          >
            <span className="flex items-center justify-between gap-2 font-semibold">
              {s.name}
              <span className="font-mono text-[12px] text-muted-foreground">v{s.version}</span>
            </span>
            <span className="text-[13px] text-muted-foreground">{s.trigger}</span>
            {s.lastRun && (
              <span
                className={cn("text-[13px]", s.lastRun.status === "failed" ? "text-danger" : "text-muted-foreground")}
              >
                {s.lastRun.summary}
              </span>
            )}
          </Link>
        ))}
      </div>
      <Muted>
        Skills are JS scripts an agent writes for itself through MCP. You can read, edit and replay them here.
      </Muted>
    </aside>
  )
}

function Source({ skill }: { skill: Skill }) {
  const lines = skill.source.split("\n")
  return (
    <div className="overflow-hidden rounded-2xl border border-border bg-card">
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-2.5">
        <span className="font-mono text-[13px]">
          {skill.file}{" "}
          <span className="text-muted-foreground">
            · v{skill.version} · {lines.length} lines
          </span>
        </span>
        <div className="flex gap-1">
          <Button variant="ghost" className="h-9 rounded-lg">
            History
          </Button>
          <Button variant="ghost" className="h-9 rounded-lg">
            Edit
          </Button>
        </div>
      </div>
      <div className="flex overflow-x-auto font-mono text-[13px] leading-6">
        <div
          aria-hidden="true"
          className="flex-none bg-surface-2 px-3 py-3 text-right text-muted-foreground select-none"
        >
          <pre className="m-0 font-mono">{lines.map((_, i) => i + 1).join("\n")}</pre>
        </div>
        <pre className="m-0 px-4 py-3">{skill.source}</pre>
      </div>
    </div>
  )
}

function SkillDetail({ skill }: { skill: Skill }) {
  const devices = useDevices().data ?? []
  return (
    <>
      <section className="flex min-w-0 flex-[999_1_480px] flex-col gap-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex flex-col gap-1.5">
            <h1 className="m-0 flex items-center gap-2 text-2xl font-bold">
              {skill.name}{" "}
              <span className="font-mono text-[13px] font-medium text-muted-foreground">v{skill.version}</span>
            </h1>
            <span className="flex items-center gap-2 text-[13px] text-muted-foreground">
              <Pill tone="agent">Agent</Pill>
              Written by {skill.author} · edited {skill.editedAt}
            </span>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" className={tap}>
              <FlaskConicalIcon {...icon} />
              Dry run
            </Button>
            <Button variant="outline" className={tap}>
              <CalendarClockIcon {...icon} />
              Schedule
            </Button>
            <Button className={tap}>
              <PlayIcon {...icon} />
              Run
            </Button>
          </div>
        </div>
        <div className="flex flex-col gap-2">
          <SectionLabel>Capabilities</SectionLabel>
          <div className="flex flex-wrap gap-1.5">
            {skill.capabilities.map((c) => (
              <Pill
                key={c.name}
                tone={c.risky ? "warn" : "accent"}
                className={cn("font-mono", !c.required && "line-through opacity-70")}
              >
                {c.name}
              </Pill>
            ))}
          </div>
          {skill.capabilities.some((c) => !c.required) && (
            <Muted>
              {skill.capabilities
                .filter((c) => !c.required)
                .map((c) => c.name)
                .join(" and ")}{" "}
              not required
            </Muted>
          )}
        </div>
        <div className="flex flex-col gap-3">
          <SectionLabel>Parameters</SectionLabel>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(240px,100%),1fr))] gap-4">
            {skill.params.map((p) => (
              <div key={p.name} className="flex flex-col gap-1.5">
                <Label htmlFor={`skill-${p.name}`}>{p.label}</Label>
                {p.type === "device" ? (
                  <Select defaultValue={p.value}>
                    <SelectTrigger id={`skill-${p.name}`} className="h-11 w-full rounded-xl">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {[{ id: "daily", name: "Daily", server: "home-box" }, ...devices].map((d) => (
                        <SelectItem key={d.id} value={d.id}>
                          {d.name} ({d.server})
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                ) : (
                  <Input
                    id={`skill-${p.name}`}
                    type={p.type === "number" ? "number" : "text"}
                    defaultValue={p.value}
                    className="h-11 rounded-xl"
                  />
                )}
                <Muted>{p.hint}</Muted>
              </div>
            ))}
          </div>
        </div>
        <Source skill={skill} />
      </section>
      <aside className="flex min-w-0 flex-[1_1_300px] flex-col gap-5">
        {skill.output && (
          <Panel className="flex flex-col gap-3">
            <div className="flex items-center justify-between">
              <SectionLabel>Last output</SectionLabel>
              <Muted>{skill.output.at}</Muted>
            </div>
            <p className="m-0 text-lg font-semibold">{skill.output.title}</p>
            <ul className="m-0 flex flex-col gap-1 pl-5 text-[15px]">
              {skill.output.items.map((i) => (
                <li key={i}>{i}</li>
              ))}
            </ul>
            {skill.output.barcode && (
              <div role="img" aria-label="Loyalty card barcode" className="rounded-xl bg-surface-2 p-3 text-center">
                <div
                  aria-hidden="true"
                  className="mx-auto h-12 w-full max-w-[220px] bg-[repeating-linear-gradient(90deg,var(--foreground)_0_2px,transparent_2px_4px,var(--foreground)_4px_5px,transparent_5px_8px)]"
                />
                <span className="font-mono text-[13px]">{skill.output.barcode}</span>
              </div>
            )}
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" className={tap}>
                Send to my phone
              </Button>
              <Button variant="ghost" className={tap}>
                Open run
              </Button>
            </div>
          </Panel>
        )}
        <Panel className="flex flex-col gap-3">
          <SectionLabel>Runs</SectionLabel>
          <table className="w-full border-collapse text-left text-[14px]">
            <thead>
              <tr className="text-[13px] text-muted-foreground">
                {["Time", "Trigger", "Status", "Took"].map((h) => (
                  <th key={h} scope="col" className="pb-2 font-semibold">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {skill.runs.map((r) => (
                <tr key={`${r.at}-${r.trigger}`} className="border-t border-border">
                  <td className="py-2">{r.at}</td>
                  <td className="py-2 text-muted-foreground">{r.trigger}</td>
                  <td className="py-2">
                    <Pill tone={runTone[r.status]}>{r.status}</Pill>
                  </td>
                  <td className="py-2 font-mono text-[13px]">{formatDuration(r.tookSeconds)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {skill.note && <Muted>{skill.note}</Muted>}
        </Panel>
      </aside>
    </>
  )
}

export function SkillsPage({ skillId }: { skillId?: string }) {
  const skills = useSkills()
  return (
    <QueryView query={skills}>
      {(list) => {
        const selected = list.find((s) => s.id === skillId) ?? list[0]
        if (!selected) return <Muted className="text-[15px]">No skills yet. Agents write them through MCP.</Muted>
        return (
          <div className="flex flex-wrap items-start gap-6">
            <SkillList skills={list} selected={selected.id} />
            <SkillDetail skill={selected} />
          </div>
        )
      }}
    </QueryView>
  )
}
