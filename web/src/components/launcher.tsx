import {
  ArrowDownIcon,
  ArrowUpIcon,
  EllipsisIcon,
  EyeIcon,
  FolderInputIcon,
  PlayIcon,
  PlusIcon,
  SearchIcon,
  Trash2Icon,
  XIcon,
} from "lucide-react"
import { useId, useState } from "react"
import type { LauncherApp, LauncherGroup, LauncherLayout, LauncherTask } from "@/api/types"
import { Empty, icon, Muted, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"

export function AppIcon({ label, src, size = 52 }: { label: string; src?: string; size?: number }) {
  const [broken, setBroken] = useState(false)
  const box = { width: size, height: size }
  if (src && !broken)
    return (
      <img
        src={src}
        alt=""
        style={box}
        className="flex-none rounded-[28%] squircle-strong object-cover"
        onError={() => setBroken(true)}
      />
    )
  return (
    <span
      aria-hidden="true"
      style={{ ...box, fontSize: Math.round(size * 0.42) }}
      className="flex flex-none items-center justify-center rounded-[28%] squircle-strong bg-surface-2 font-semibold text-muted-foreground"
    >
      {label.trim().charAt(0).toUpperCase() || "?"}
    </span>
  )
}

export function matchApps(groups: LauncherGroup[], query: string): LauncherGroup[] {
  const q = query.trim().toLowerCase()
  if (!q) return groups
  const seen = new Set<string>()
  const apps = groups
    .flatMap((g) => g.apps)
    .filter((a) => {
      if (seen.has(a.package)) return false
      seen.add(a.package)
      return a.label.toLowerCase().includes(q) || a.package.toLowerCase().includes(q)
    })
  return [{ name: "Results", kind: "rest", apps }]
}

type TileProps = {
  app: LauncherApp
  iconUrl: (pkg: string) => string
  sections: string[]
  current?: string
  disabled?: boolean
  onOpen: () => void
  onMove: (section: string | null) => void
  onUninstall: () => void
}

function AppTile({ app, iconUrl, sections, current, disabled, onOpen, onMove, onUninstall }: TileProps) {
  const [menu, setMenu] = useState(false)
  return (
    <li className="group relative flex min-w-0 flex-col items-center">
      <button
        type="button"
        title={`${app.label} · ${app.package}`}
        disabled={disabled}
        onClick={onOpen}
        onContextMenu={(e) => {
          e.preventDefault()
          setMenu(true)
        }}
        className="flex w-full min-w-0 flex-col items-center gap-1.5 rounded-2xl px-1 py-2 not-disabled:hover:bg-surface-2/70"
      >
        <span
          className={cn(
            "rounded-[28%] squircle-strong",
            app.new && "ring-2 ring-primary ring-offset-2 ring-offset-background",
          )}
        >
          <AppIcon label={app.label} src={iconUrl(app.package)} />
        </span>
        <span className="w-full truncate text-center text-[12px] leading-tight">{app.label}</span>
        {app.new && <span className="text-[10px] font-bold tracking-wide text-primary">NEW</span>}
      </button>
      <DropdownMenu open={menu} onOpenChange={setMenu}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={`More for ${app.label}`}
            className="absolute top-0.5 right-0.5 flex size-7 items-center justify-center rounded-full bg-card text-muted-foreground opacity-0 shadow-sm group-hover:opacity-100 focus-visible:opacity-100 aria-expanded:opacity-100"
          >
            <EllipsisIcon className="size-4" {...icon} />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="min-w-56">
          <div className="flex min-w-0 flex-col px-2 py-1.5">
            <span className="truncate text-[14px] font-semibold">{app.label}</span>
            <span className="truncate font-mono text-[12px] text-muted-foreground">{app.package}</span>
          </div>
          <DropdownMenuSeparator />
          <DropdownMenuItem className="min-h-11" onSelect={onOpen}>
            <PlayIcon {...icon} />
            Open
          </DropdownMenuItem>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger className="min-h-11">
              <FolderInputIcon {...icon} />
              Move to section
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent className="min-w-48">
              {sections.map((s) => (
                <DropdownMenuItem key={s} className="min-h-11" disabled={s === current} onSelect={() => onMove(s)}>
                  <span className="truncate">{s}</span>
                </DropdownMenuItem>
              ))}
              {sections.length > 0 && <DropdownMenuSeparator />}
              <DropdownMenuItem className="min-h-11" disabled={!current} onSelect={() => onMove(null)}>
                No section (A–Z)
              </DropdownMenuItem>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
          <DropdownMenuSeparator />
          <DropdownMenuItem className="min-h-11 text-danger" onSelect={onUninstall}>
            <Trash2Icon {...icon} />
            Uninstall
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </li>
  )
}

function TaskChip({
  task,
  iconUrl,
  disabled,
  onSwitch,
  onClose,
}: {
  task: LauncherTask
  iconUrl: (pkg: string) => string
  disabled?: boolean
  onSwitch: () => void
  onClose: () => void
}) {
  return (
    <li className="flex min-w-0 flex-none items-center gap-1 rounded-full border border-border bg-card py-1 pr-1 pl-1.5">
      <button
        type="button"
        disabled={disabled}
        onClick={onSwitch}
        title={`Switch to ${task.label}`}
        className="flex min-h-9 min-w-0 items-center gap-2 rounded-full pr-1"
      >
        <AppIcon label={task.label} src={iconUrl(task.package)} size={28} />
        <span className="max-w-[16ch] truncate text-[13px] font-medium">{task.label}</span>
      </button>
      <button
        type="button"
        aria-label={`Close ${task.label}`}
        disabled={disabled}
        onClick={onClose}
        className="flex size-9 flex-none items-center justify-center rounded-full text-muted-foreground not-disabled:hover:bg-surface-2"
      >
        <XIcon className="size-4" {...icon} />
      </button>
    </li>
  )
}

export type LauncherHomeProps = {
  groups?: LauncherGroup[]
  tasks: LauncherTask[]
  loading?: boolean
  error?: string
  busy?: boolean
  iconUrl: (pkg: string) => string
  onOpen: (pkg: string) => void
  onCloseTask: (task: LauncherTask) => void
  onMove: (pkg: string, section: string | null) => void
  onUninstall: (app: LauncherApp) => void
  onHide: () => void
}

export function LauncherHome({
  groups,
  tasks,
  loading,
  error,
  busy,
  iconUrl,
  onOpen,
  onCloseTask,
  onMove,
  onUninstall,
  onHide,
}: LauncherHomeProps) {
  const [query, setQuery] = useState("")
  const searchId = useId()
  const all = groups ?? []
  const shown = matchApps(all, query)
  const sections = all.filter((g) => g.kind === "section").map((g) => g.name)
  const sectionOf = new Map(
    all.filter((g) => g.kind === "section").flatMap((g) => g.apps.map((a) => [a.package, g.name])),
  )
  const count = new Set(all.flatMap((g) => g.apps.map((a) => a.package))).size
  return (
    <div className="flex h-full min-h-0 flex-col bg-background text-foreground">
      <div className="flex items-center gap-2 px-3 pt-3 pb-2">
        <label htmlFor={searchId} className="sr-only">
          Search apps
        </label>
        <div className="flex h-11 min-w-0 flex-1 items-center gap-2 rounded-full border border-border bg-card px-4">
          <SearchIcon className="size-4 flex-none text-muted-foreground" {...icon} />
          <input
            id={searchId}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={count ? `Search ${count} apps` : "Search apps"}
            className="h-full min-w-0 flex-1 bg-transparent text-[14px] outline-none placeholder:text-muted-foreground"
          />
        </div>
        <Button
          variant="ghost"
          size="icon"
          className="size-11 flex-none rounded-xl"
          aria-label="Show the device screen"
          title="Show the device screen"
          onClick={onHide}
        >
          <EyeIcon className="size-5" {...icon} />
        </Button>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-2.5 pb-4">
        {tasks.length > 0 && !query && (
          <section aria-label="Running" className="flex flex-col gap-1.5">
            <h2 className="m-0 px-1.5 text-[13px] font-semibold text-muted-foreground">Running</h2>
            <ul className="m-0 flex list-none gap-2 overflow-x-auto p-0 px-0.5 pb-1">
              {tasks.map((t) => (
                <TaskChip
                  key={t.id}
                  task={t}
                  iconUrl={iconUrl}
                  disabled={busy}
                  onSwitch={() => onOpen(t.package)}
                  onClose={() => onCloseTask(t)}
                />
              ))}
            </ul>
          </section>
        )}
        {loading ? (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(84px,1fr))] gap-2 px-1">
            {Array.from({ length: 12 }, (_, i) => (
              <Skeleton key={i} className="mx-auto size-[52px] rounded-[28%]" />
            ))}
          </div>
        ) : error ? (
          <Muted role="alert" className="px-1.5 text-[14px] text-danger [overflow-wrap:anywhere]">
            {error}
          </Muted>
        ) : (
          shown.map((g) => (
            <section key={`${g.kind}:${g.name}`} aria-label={g.name} className="flex flex-col gap-1">
              <div className="flex items-baseline justify-between gap-2 px-1.5">
                <h2 className="m-0 min-w-0 truncate text-[13px] font-semibold text-muted-foreground">{g.name}</h2>
                {g.kind === "rest" && g.apps.length > 0 && (
                  <span className="text-[12px] text-muted-foreground">A–Z</span>
                )}
              </div>
              {g.apps.length === 0 ? (
                <Muted className="px-1.5">
                  {query ? "No app matches." : g.kind === "rest" ? "No apps on this device yet." : "Nothing here yet."}
                </Muted>
              ) : (
                <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(84px,1fr))] gap-x-1 gap-y-1 p-0">
                  {g.apps.map((a) => (
                    <AppTile
                      key={a.package}
                      app={a}
                      iconUrl={iconUrl}
                      sections={sections}
                      current={sectionOf.get(a.package)}
                      disabled={busy}
                      onOpen={() => onOpen(a.package)}
                      onMove={(s) => onMove(a.package, s)}
                      onUninstall={() => onUninstall(a)}
                    />
                  ))}
                </ul>
              )}
            </section>
          ))
        )}
      </div>
    </div>
  )
}

export function moveApp(layout: LauncherLayout, pkg: string, section: string | null): LauncherLayout {
  return {
    ...layout,
    sections: layout.sections.map((s) => {
      const packages = s.packages.filter((p) => p !== pkg)
      return { ...s, packages: s.name === section ? [...packages, pkg] : packages }
    }),
  }
}

function swap<T>(list: T[], i: number, j: number): T[] {
  if (j < 0 || j >= list.length) return list
  const out = [...list]
  ;[out[i], out[j]] = [out[j]!, out[i]!]
  return out
}

export type LauncherEditorProps = {
  layout: LauncherLayout
  groups: LauncherGroup[]
  iconUrl: (pkg: string) => string
  saving?: boolean
  error?: string
  onSave: (layout: LauncherLayout) => void
}

export function LauncherEditor({ layout, groups, iconUrl, saving, error, onSave }: LauncherEditorProps) {
  const [draft, setDraft] = useState(layout)
  const [base, setBase] = useState(layout)
  if (base !== layout) {
    setBase(layout)
    setDraft(layout)
  }
  const newSectionId = useId()
  const [name, setName] = useState("")
  const apps = new Map<string, LauncherApp>()
  for (const g of groups) for (const a of g.apps) apps.set(a.package, a)
  const placed = new Set(draft.sections.flatMap((s) => s.packages))
  const loose = [...apps.values()]
    .filter((a) => !placed.has(a.package))
    .toSorted((a, b) => a.label.localeCompare(b.label))
  const dirty = JSON.stringify(draft) !== JSON.stringify(layout)
  const taken = draft.sections.some((s) => s.name.trim().toLowerCase() === name.trim().toLowerCase())
  const set = (sections: LauncherLayout["sections"]) => setDraft({ ...draft, sections })
  const label = (pkg: string) => apps.get(pkg)?.label ?? pkg

  const addSection = () => {
    const n = name.trim()
    if (!n || taken) return
    set([...draft.sections, { name: n, packages: [] }])
    setName("")
  }

  return (
    <div className="flex flex-col gap-5">
      <Muted className="text-[14px]">
        Every app stays on the home screen. Sections come first, in this order; apps in no section follow A–Z. Changes
        reach the device the next time its home screen opens.
      </Muted>
      {draft.sections.length === 0 && (
        <Empty title="No sections yet">Add one, like Pinned or Work, and put apps in it.</Empty>
      )}
      <ol className="m-0 flex list-none flex-col gap-3 p-0">
        {draft.sections.map((s, i) => (
          <li key={i} className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3 sm:p-4">
            <div className="flex items-center gap-1">
              <Input
                aria-label={`Name of section ${i + 1}`}
                value={s.name}
                maxLength={40}
                onChange={(e) => set(draft.sections.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))}
                className="h-11 min-w-0 flex-1 text-[15px] font-semibold"
              />
              <Button
                variant="ghost"
                size="icon"
                className="size-11 rounded-xl"
                aria-label={`Move ${s.name || "section"} up`}
                disabled={i === 0}
                onClick={() => set(swap(draft.sections, i, i - 1))}
              >
                <ArrowUpIcon className="size-5" {...icon} />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="size-11 rounded-xl"
                aria-label={`Move ${s.name || "section"} down`}
                disabled={i === draft.sections.length - 1}
                onClick={() => set(swap(draft.sections, i, i + 1))}
              >
                <ArrowDownIcon className="size-5" {...icon} />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                className="size-11 rounded-xl text-danger"
                aria-label={`Delete ${s.name || "section"}`}
                onClick={() => set(draft.sections.filter((_, j) => j !== i))}
              >
                <Trash2Icon className="size-5" {...icon} />
              </Button>
            </div>
            {s.packages.length === 0 ? (
              <Muted>Empty. Add apps from the list below.</Muted>
            ) : (
              <ul className="m-0 flex list-none flex-col p-0">
                {s.packages.map((p, k) => (
                  <li key={p} className="flex min-w-0 items-center gap-3 py-1">
                    <AppIcon label={label(p)} src={iconUrl(p)} size={32} />
                    <span className="min-w-0 flex-1 truncate text-[14px]" title={p}>
                      {label(p)}
                    </span>
                    <Button
                      variant="ghost"
                      size="icon"
                      className="size-11 rounded-xl"
                      aria-label={`Move ${label(p)} up`}
                      disabled={k === 0}
                      onClick={() =>
                        set(
                          draft.sections.map((x, j) => (j === i ? { ...x, packages: swap(x.packages, k, k - 1) } : x)),
                        )
                      }
                    >
                      <ArrowUpIcon className="size-4" {...icon} />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      className="size-11 rounded-xl"
                      aria-label={`Take ${label(p)} out of ${s.name}`}
                      onClick={() => setDraft(moveApp(draft, p, null))}
                    >
                      <XIcon className="size-4" {...icon} />
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap items-end gap-2">
        <div className="flex min-w-0 flex-[1_1_220px] flex-col gap-1.5">
          <Label htmlFor={newSectionId}>New section</Label>
          <Input
            id={newSectionId}
            value={name}
            maxLength={40}
            placeholder="Pinned, Work, Shopping…"
            aria-invalid={taken || undefined}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") addSection()
            }}
            className="h-11"
          />
        </div>
        <Button variant="outline" className={tap} disabled={!name.trim() || taken} onClick={addSection}>
          <PlusIcon {...icon} />
          Add section
        </Button>
      </div>
      {taken && <Muted className="text-danger">A section with this name exists.</Muted>}
      <div className="flex flex-col gap-1">
        <h3 className="m-0 text-[15px] font-semibold">Apps in no section</h3>
        {loose.length === 0 ? (
          <Muted>Every app is in a section.</Muted>
        ) : (
          <ul className="m-0 flex list-none flex-col p-0">
            {loose.map((a) => (
              <li key={a.package} className="flex min-w-0 items-center gap-3 py-1">
                <AppIcon label={a.label} src={iconUrl(a.package)} size={32} />
                <span className="min-w-0 flex-1 truncate text-[14px]" title={a.package}>
                  {a.label}
                </span>
                {draft.sections.length > 0 && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="outline" className="h-11 rounded-xl">
                        Add to…
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="min-w-48">
                      {draft.sections.map((s, i) => (
                        <DropdownMenuItem
                          key={i}
                          className="min-h-11"
                          onSelect={() => setDraft(moveApp(draft, a.package, s.name))}
                        >
                          <span className="truncate">{s.name || `Section ${i + 1}`}</span>
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
        <legend className="mb-1 text-[15px] font-semibold">New apps go to</legend>
        <RadioGroup
          value={draft.newApps ?? "new"}
          onValueChange={(v) => setDraft({ ...draft, newApps: v === "az" ? "az" : "new" })}
          className="gap-1"
        >
          {(
            [
              ["new", "A New section at the top, until opened"],
              ["az", "Straight into A–Z"],
            ] as const
          ).map(([v, text]) => (
            <label key={v} className="flex min-h-11 items-center gap-3 text-[14px]">
              <RadioGroupItem value={v} />
              {text}
            </label>
          ))}
        </RadioGroup>
      </fieldset>
      {error && (
        <Muted role="alert" className="text-danger [overflow-wrap:anywhere]">
          {error}
        </Muted>
      )}
      <div className="flex flex-wrap gap-2">
        <Button className={tap} disabled={!dirty || saving} onClick={() => onSave(draft)}>
          {saving ? "Saving…" : "Save"}
        </Button>
        <Button variant="outline" className={tap} disabled={!dirty || saving} onClick={() => setDraft(layout)}>
          Discard changes
        </Button>
      </div>
    </div>
  )
}
