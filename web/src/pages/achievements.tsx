import { Link } from "@tanstack/react-router"
import { CopyIcon, LockIcon, TrophyIcon } from "lucide-react"
import { useState } from "react"
import type { Achievement, AchievementCategory, AchievementsView } from "@/api/types"
import { useAchievements } from "@/api/queries"
import { EnvLock, icon, Meter, Muted, PageHeader, Panel, QueryView, SectionLabel } from "@/components/kit"
import { Molo } from "@/components/molo"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { sortLabels, viewAchievements, type AchievementSort } from "@/lib/achievements"
import { formatDate, formatNumber, percent, shortId } from "@/lib/format"
import { cn } from "@/lib/utils"

function AchievementCard({ a, categoryLabel }: { a: Achievement; categoryLabel: string }) {
  const unlocked = a.unlockedAt !== undefined
  return (
    <article
      className={cn(
        "flex flex-col gap-2 rounded-2xl border bg-card p-4",
        unlocked ? "border-border" : "border-dashed border-border bg-card/60",
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-[13px] text-muted-foreground">{a.hidden ? "Hidden achievement" : categoryLabel}</span>
        <span
          aria-hidden="true"
          className={cn(
            "flex size-9 items-center justify-center rounded-xl",
            unlocked ? "bg-primary-soft text-primary" : "bg-surface-2 text-muted-foreground",
          )}
        >
          {unlocked ? <TrophyIcon className="size-5" {...icon} /> : <LockIcon className="size-4" {...icon} />}
        </span>
      </div>
      <h3 className="m-0 text-[17px] font-semibold">{a.title}</h3>
      <p className="m-0 text-[14px] text-muted-foreground">{a.description}</p>
      {a.progress && !unlocked && (
        <div className="flex flex-col gap-1.5">
          <div className="flex justify-between text-[13px]">
            <span className="text-muted-foreground">{a.progress.label}</span>
            <span className="font-mono">
              {formatNumber(a.progress.current)} / {formatNumber(a.progress.target)}
            </span>
          </div>
          <Meter label={`${a.title} progress`} value={percent(a.progress.current, a.progress.target)} />
        </div>
      )}
      <div className="mt-auto flex items-center justify-between gap-2 pt-1 text-[13px] text-muted-foreground">
        <span>
          {unlocked ? `Unlocked ${formatDate(a.unlockedAt ?? "")}` : a.hidden ? "Keep using Molo to reveal it" : ""}
        </span>
        <span>{a.rarity}% of servers</span>
      </div>
    </article>
  )
}

function Full({ view }: { view: AchievementsView }) {
  const [category, setCategory] = useState<AchievementCategory | "all">("all")
  const [sort, setSort] = useState<AchievementSort>("closest")
  const [copied, setCopied] = useState(false)
  const label = (c: AchievementCategory) => view.categories.find((x) => x.id === c)?.label ?? c
  const items = viewAchievements(view.items, category, sort)
  const id = view.id
  return (
    <>
      <PageHeader
        title="Achievements"
        subtitle="Earned by every server that shares your Molo ID. New ones show up with updates."
        actions={
          id && (
            <div className="flex items-center gap-2 rounded-xl border border-border bg-card px-3 py-1.5 text-[13px]">
              <span className="text-muted-foreground">Molo ID</span>
              <span title={id} className="font-mono">
                {shortId(id)}
              </span>
              <button
                type="button"
                aria-label="Copy Molo ID"
                onClick={() => {
                  void navigator.clipboard.writeText(id).then(() => setCopied(true))
                }}
                className="flex min-h-9 items-center gap-1 rounded-lg px-2 hover:bg-surface-2"
              >
                <CopyIcon className="size-4" {...icon} />
                {copied ? "Copied" : "Copy"}
              </button>
              <Link to="/settings/identity" className="px-1 font-medium">
                Manage ID
              </Link>
            </div>
          )
        }
      />
      <section aria-label="Progress" className="grid grid-cols-[repeat(auto-fit,minmax(min(220px,100%),1fr))] gap-3">
        <Panel className="flex flex-col gap-2.5">
          <span className="text-[22px] font-semibold">
            {view.unlocked}{" "}
            <span className="text-[15px] font-medium text-muted-foreground">of {view.total} unlocked</span>
          </span>
          <Meter label="Achievements unlocked" value={percent(view.unlocked, view.total)} />
          <Muted>
            Last synced {view.lastSyncedAt ? formatDate(view.lastSyncedAt) : "never"} · {view.servers}{" "}
            {view.servers === 1 ? "server" : "servers"} on this ID
          </Muted>
        </Panel>
        <Panel className="flex flex-col gap-1">
          <span className="text-[13px] text-muted-foreground">This week</span>
          <span className="text-[22px] font-semibold">+{view.thisWeek} unlocked</span>
        </Panel>
        {view.rarest && (
          <Panel className="flex flex-col gap-1">
            <span className="text-[13px] text-muted-foreground">Rarest you have</span>
            <span className="text-[17px] font-semibold">{view.rarest.title}</span>
            <Muted>{view.rarest.rarity}% of servers</Muted>
          </Panel>
        )}
        {view.closest && (
          <Panel className="flex flex-col gap-1">
            <span className="text-[13px] text-muted-foreground">Closest next</span>
            <span className="text-[17px] font-semibold">{view.closest.title}</span>
            <Muted>{view.closest.left}</Muted>
          </Panel>
        )}
      </section>
      {view.moloSays && (
        <div className="flex items-center gap-4 rounded-2xl bg-primary-soft px-5 py-3">
          <Molo pose="wave" size={48} />
          <p className="m-0 text-[15px]">
            <strong>Molo says:</strong> {view.moloSays}
          </p>
        </div>
      )}
      <div role="tablist" aria-label="Categories" className="flex flex-wrap gap-2">
        {view.categories.map((c) => (
          <button
            key={c.id}
            type="button"
            role="tab"
            aria-selected={category === c.id}
            onClick={() => setCategory(c.id)}
            className={cn(
              "flex min-h-11 items-center gap-2 rounded-full border px-4 text-[14px] font-medium",
              category === c.id
                ? "border-primary bg-primary-soft text-primary"
                : "border-border bg-card text-foreground hover:bg-surface-2",
            )}
          >
            {c.label}
            <span className="text-[13px] text-muted-foreground">{c.count}</span>
          </button>
        ))}
      </div>
      {category === "all" && view.recent.length > 0 && (
        <section aria-labelledby="recent-label" className="flex flex-col gap-3">
          <SectionLabel id="recent-label">Recently unlocked</SectionLabel>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(280px,100%),1fr))] gap-4">
            {view.recent.map((a) => (
              <AchievementCard key={a.id} a={a} categoryLabel={label(a.category)} />
            ))}
          </div>
        </section>
      )}
      <section aria-labelledby="all-label" className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <SectionLabel id="all-label">
            {category === "all" ? `All achievements · ${view.total}` : label(category)}
          </SectionLabel>
          <div className="flex items-center gap-2">
            <label htmlFor="ach-sort" className="text-[13px] text-muted-foreground">
              Sort by
            </label>
            <Select value={sort} onValueChange={(v) => setSort(v as AchievementSort)}>
              <SelectTrigger id="ach-sort" className="h-11 w-52 rounded-xl">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.entries(sortLabels).map(([value, text]) => (
                  <SelectItem key={value} value={value}>
                    {text}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(260px,100%),1fr))] gap-4">
          {items.map((a) => (
            <AchievementCard key={a.id} a={a} categoryLabel={label(a.category)} />
          ))}
        </div>
      </section>
      <footer className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-4">
        <Muted>Achievements come from anonymous counters only. No app names, no screens, no contents.</Muted>
        <Link to="/settings/identity" className="text-[13px] font-medium">
          What we collect →
        </Link>
      </footer>
    </>
  )
}

function Off() {
  return (
    <>
      <PageHeader
        title="Achievements"
        subtitle="Third-party integrations are off on this server"
        actions={<EnvLock />}
      />
      <section
        aria-labelledby="off-title"
        className="mx-auto flex max-w-[560px] flex-col items-center gap-4 rounded-3xl border border-border bg-card px-8 py-10 text-center"
      >
        <Molo pose="sad" size={104} muted />
        <h2 id="off-title" className="m-0 text-xl font-semibold">
          Achievements are switched off
        </h2>
        <p className="m-0 text-[15px] text-muted-foreground">
          Shame you opted out of this wonderful feature. Your devices don't mind, though.
        </p>
        <code className="rounded-lg bg-surface-2 px-3 py-1.5 font-mono text-[14px]">MOLO_INTEGRATIONS=off</code>
        <Muted>Set by your server's environment. Remove it and restart to turn achievements back on.</Muted>
        <Muted>
          Nothing leaves this server: no statistics, no Molo ID, no push relay. Web Push still works, straight from your
          browser's vendor.
        </Muted>
      </section>
    </>
  )
}

function Paused() {
  return (
    <>
      <PageHeader title="Achievements" />
      <Panel className="flex items-center gap-4 bg-surface-2 text-muted-foreground">
        <Molo pose="sleepy" size={56} muted />
        <p className="m-0 text-[15px]">
          Achievements are paused. Turn them back on in <Link to="/settings/identity">Settings → Integrations</Link>.
        </p>
      </Panel>
    </>
  )
}

function NeedsPersistence() {
  return (
    <>
      <PageHeader title="Achievements" />
      <Panel className="flex items-center gap-4">
        <Molo pose="sleepy" size={56} />
        <p className="m-0 text-[15px] text-muted-foreground">
          Molo ID needs a persistent database or <span className="font-mono">MOLO_IDENTITY</span>. See{" "}
          <Link to="/settings/identity">Molo ID &amp; integrations</Link>.
        </p>
      </Panel>
    </>
  )
}

export function AchievementsPage() {
  const view = useAchievements()
  return (
    <QueryView query={view}>
      {(v) => {
        switch (v.state) {
          case "off":
            return <Off />
          case "paused":
            return <Paused />
          case "needs-persistence":
            return <NeedsPersistence />
          case "on":
            return <Full view={v} />
        }
      }}
    </QueryView>
  )
}
