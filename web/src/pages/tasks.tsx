import { Link, useNavigate } from "@tanstack/react-router"
import { ImageIcon, PinIcon, PinOffIcon, PlusIcon, Trash2Icon } from "lucide-react"
import { useState, type FormEvent } from "react"
import type { TaskDetail, TaskFilter, TaskNote, TaskObservation, TaskStatus } from "@/api/types"
import { api } from "@/api"
import {
  useAddTaskNote,
  useCreateTask,
  useDeleteTask,
  useDeleteTaskNote,
  useDeleteTaskObservation,
  useTask,
  useTaskCompare,
  useTaskObservation,
  useTasks,
  useUpdateTask,
  useUpdateTaskNote,
} from "@/api/queries"
import { icon, Mono, Muted, Panel, Pill, QueryView, SectionLabel, tap } from "@/components/kit"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { errorMessage } from "@/lib/errors"
import { formatBytes, formatDateTime, formatDuration } from "@/lib/format"
import {
  byOwner,
  compareCandidates,
  diffLines,
  MAX_TITLE,
  orderNotes,
  runSeconds,
  runTone,
  stripUntrusted,
  taskFilters,
  taskStatusView,
  taskTitleProblem,
  textProblem,
} from "@/lib/tasks"
import { cn } from "@/lib/utils"

function Problem({ children }: { children: string | null | undefined }) {
  if (!children) return null
  return (
    <Muted role="alert" className="text-danger">
      {children}
    </Muted>
  )
}

function Author({ name }: { name: string }) {
  return byOwner(name) ? <Pill>You</Pill> : <Pill tone="agent">{name}</Pill>
}

function NewTaskForm({ onDone }: { onDone: (id?: string) => void }) {
  const create = useCreateTask()
  const [title, setTitle] = useState("")
  const [goal, setGoal] = useState("")
  const problem = taskTitleProblem(title) ?? textProblem(goal, "A goal")
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    create.mutate({ title, goal }, { onSuccess: (t) => onDone(t.id) })
  }
  return (
    <form onSubmit={submit} className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-4">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="task-title">Title</Label>
        <Input
          id="task-title"
          value={title}
          maxLength={MAX_TITLE}
          onChange={(e) => setTitle(e.target.value)}
          className="h-11 rounded-xl"
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="task-goal">Goal</Label>
        <Textarea id="task-goal" value={goal} onChange={(e) => setGoal(e.target.value)} className="rounded-xl" />
      </div>
      <Problem>{title ? problem : null}</Problem>
      <Problem>{create.error ? errorMessage(create.error) : null}</Problem>
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={problem !== null || create.isPending}>
          Start task
        </Button>
        <Button type="button" variant="ghost" className={tap} onClick={() => onDone()}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function TaskList({
  filter,
  onFilter,
  selected,
}: {
  filter: TaskFilter
  onFilter: (f: TaskFilter) => void
  selected?: string
}) {
  const tasks = useTasks(filter)
  const navigate = useNavigate()
  const [adding, setAdding] = useState(false)
  return (
    <aside className="flex min-w-0 flex-[1_1_260px] flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="m-0 flex items-center gap-2 text-lg font-semibold">
          Tasks {tasks.data && <Pill>{tasks.data.length}</Pill>}
        </h2>
        {!adding && (
          <Button variant="outline" className={tap} onClick={() => setAdding(true)}>
            <PlusIcon {...icon} />
            New task
          </Button>
        )}
      </div>
      <div className="flex gap-1" role="group" aria-label="Show tasks">
        {taskFilters.map((f) => (
          <Button
            key={f.value}
            variant={f.value === filter ? "secondary" : "ghost"}
            aria-pressed={f.value === filter}
            className="h-11 rounded-xl"
            onClick={() => onFilter(f.value)}
          >
            {f.label}
          </Button>
        ))}
      </div>
      {adding && (
        <NewTaskForm
          onDone={(id) => {
            setAdding(false)
            if (id) void navigate({ to: "/tasks/$taskId", params: { taskId: id } })
          }}
        />
      )}
      <QueryView query={tasks}>
        {(list) =>
          list.length === 0 ? (
            <Muted className="text-[15px]">No tasks here. Agents start them through MCP, or start one yourself.</Muted>
          ) : (
            <div className="flex flex-col gap-2">
              {list.map((t) => (
                <Link
                  key={t.id}
                  to="/tasks/$taskId"
                  params={{ taskId: t.id }}
                  aria-current={t.id === selected ? "page" : undefined}
                  className={cn(
                    "flex flex-col gap-1 rounded-2xl border bg-card p-4 text-foreground no-underline hover:text-foreground",
                    t.id === selected ? "border-primary ring-1 ring-primary" : "border-border",
                  )}
                >
                  <span className="flex items-center justify-between gap-2 font-semibold">
                    <span className="min-w-0 truncate">{t.title}</span>
                    <Pill tone={taskStatusView[t.status].tone}>{taskStatusView[t.status].label}</Pill>
                  </span>
                  {t.pinned && <span className="line-clamp-2 text-[13px] text-muted-foreground">{t.pinned.text}</span>}
                  <span className="text-[13px] text-muted-foreground">
                    {t.notes} notes · {t.observations} observations · {formatDateTime(t.updatedAt)}
                  </span>
                </Link>
              ))}
            </div>
          )
        }
      </QueryView>
      <Muted>
        A task is work an agent does over several days: its goal, the notes it keeps, and the screens it saved to
        compare later.
      </Muted>
    </aside>
  )
}

function EditTask({ detail, onDone }: { detail: TaskDetail; onDone: () => void }) {
  const update = useUpdateTask(detail.task.id)
  const [title, setTitle] = useState(detail.task.title)
  const [goal, setGoal] = useState(detail.task.goal)
  const problem = taskTitleProblem(title) ?? textProblem(goal, "A goal")
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!problem) update.mutate({ title, goal }, { onSuccess: onDone })
  }
  return (
    <form onSubmit={submit} className="flex flex-col gap-3">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="edit-title">Title</Label>
        <Input
          id="edit-title"
          value={title}
          maxLength={MAX_TITLE}
          onChange={(e) => setTitle(e.target.value)}
          className="h-11 rounded-xl"
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="edit-goal">Goal</Label>
        <Textarea id="edit-goal" value={goal} onChange={(e) => setGoal(e.target.value)} className="rounded-xl" />
      </div>
      <Problem>{problem}</Problem>
      <Problem>{update.error ? errorMessage(update.error) : null}</Problem>
      <div className="flex gap-2">
        <Button type="submit" className={tap} disabled={problem !== null || update.isPending}>
          Save
        </Button>
        <Button type="button" variant="ghost" className={tap} onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function TaskHeader({ detail }: { detail: TaskDetail }) {
  const { task } = detail
  const update = useUpdateTask(task.id)
  const remove = useDeleteTask()
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState(false)
  if (editing) return <EditTask detail={detail} onDone={() => setEditing(false)} />
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex min-w-0 flex-col gap-1.5">
          <h1 className="m-0 text-2xl font-bold break-words">{task.title}</h1>
          <span className="flex flex-wrap items-center gap-2 text-[13px] text-muted-foreground">
            <Author name={task.createdBy} />
            started {formatDateTime(task.createdAt)} · updated {formatDateTime(task.updatedAt)}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select value={task.status} onValueChange={(v) => update.mutate({ status: v as TaskStatus })}>
            <SelectTrigger aria-label="Status" className="h-11 w-36 rounded-xl">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {(Object.keys(taskStatusView) as TaskStatus[]).map((s) => (
                <SelectItem key={s} value={s}>
                  {taskStatusView[s].label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button variant="outline" className={tap} onClick={() => setEditing(true)}>
            Edit
          </Button>
          {confirming ? (
            <>
              <Button
                variant="destructive"
                className={tap}
                disabled={remove.isPending}
                onClick={() => remove.mutate(task.id, { onSuccess: () => void navigate({ to: "/tasks" }) })}
              >
                Delete task and its data
              </Button>
              <Button variant="ghost" className={tap} onClick={() => setConfirming(false)}>
                Keep it
              </Button>
            </>
          ) : (
            <Button
              variant="ghost"
              aria-label="Delete task"
              className="size-11 rounded-xl text-danger"
              onClick={() => setConfirming(true)}
            >
              <Trash2Icon {...icon} />
            </Button>
          )}
        </div>
      </div>
      {task.goal ? (
        <p className="m-0 text-[15px] whitespace-pre-wrap">{task.goal}</p>
      ) : (
        <Muted className="text-[15px]">No goal written yet.</Muted>
      )}
      <Problem>{update.error ? errorMessage(update.error) : null}</Problem>
      <Problem>{remove.error ? errorMessage(remove.error) : null}</Problem>
    </div>
  )
}

function NoteRow({ taskId, note }: { taskId: string; note: TaskNote }) {
  const update = useUpdateTaskNote(taskId)
  const remove = useDeleteTaskNote(taskId)
  const error = update.error ?? remove.error
  return (
    <li className="flex flex-col gap-1.5 border-t border-border py-3 first:border-t-0">
      <div className="flex items-center justify-between gap-2">
        <span className="flex flex-wrap items-center gap-2 text-[13px] text-muted-foreground">
          {note.pinned && (
            <Pill tone="accent">
              <PinIcon className="size-3.5" {...icon} />
              Pinned
            </Pill>
          )}
          <Author name={note.author} />
          {formatDateTime(note.createdAt)}
        </span>
        <span className="flex gap-1">
          <Button
            variant="ghost"
            aria-label={note.pinned ? "Unpin note" : "Pin note"}
            className="size-11 rounded-xl"
            disabled={update.isPending}
            onClick={() => update.mutate({ note: note.id, pinned: !note.pinned })}
          >
            {note.pinned ? <PinOffIcon {...icon} /> : <PinIcon {...icon} />}
          </Button>
          <Button
            variant="ghost"
            aria-label="Clear note"
            className="size-11 rounded-xl text-danger"
            disabled={remove.isPending}
            onClick={() => remove.mutate(note.id)}
          >
            <Trash2Icon {...icon} />
          </Button>
        </span>
      </div>
      <p className="m-0 text-[15px] break-words whitespace-pre-wrap">{note.text}</p>
      <Problem>{error ? errorMessage(error) : null}</Problem>
    </li>
  )
}

function AddNote({ taskId }: { taskId: string }) {
  const add = useAddTaskNote(taskId)
  const [text, setText] = useState("")
  const [pinned, setPinned] = useState(false)
  const problem = textProblem(text, "A note")
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!text.trim() || problem) return
    add.mutate(
      { text, pinned },
      {
        onSuccess: () => {
          setText("")
          setPinned(false)
        },
      },
    )
  }
  return (
    <form onSubmit={submit} className="flex flex-col gap-2">
      <Label htmlFor="task-note" className="sr-only">
        New note
      </Label>
      <Textarea
        id="task-note"
        placeholder="A note for the agent, e.g. where the coupon code comes from"
        value={text}
        onChange={(e) => setText(e.target.value)}
        className="rounded-xl"
      />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Label className="flex min-h-11 items-center gap-2 font-normal">
          <Checkbox checked={pinned} onCheckedChange={(v) => setPinned(v === true)} />
          Pin it
        </Label>
        <Button type="submit" className={tap} disabled={!text.trim() || problem !== null || add.isPending}>
          Add note
        </Button>
      </div>
      <Problem>{problem}</Problem>
      <Problem>{add.error ? errorMessage(add.error) : null}</Problem>
    </form>
  )
}

function Notes({ detail }: { detail: TaskDetail }) {
  const restore = useUpdateTaskNote(detail.task.id)
  const [showCleared, setShowCleared] = useState(false)
  return (
    <Panel className="flex flex-col gap-3">
      <SectionLabel>Notes</SectionLabel>
      {detail.notes.length === 0 ? (
        <Muted>No notes yet.</Muted>
      ) : (
        <ul className="m-0 flex list-none flex-col p-0">
          {orderNotes(detail.notes).map((n) => (
            <NoteRow key={n.id} taskId={detail.task.id} note={n} />
          ))}
        </ul>
      )}
      <AddNote taskId={detail.task.id} />
      {detail.cleared.length > 0 && (
        <div className="flex flex-col gap-2">
          <Button
            variant="ghost"
            aria-expanded={showCleared}
            className="h-11 self-start rounded-xl"
            onClick={() => setShowCleared(!showCleared)}
          >
            Recently cleared ({detail.cleared.length})
          </Button>
          {showCleared && (
            <ul className="m-0 flex list-none flex-col gap-2 p-0">
              {detail.cleared.map((n) => (
                <li key={n.id} className="flex items-start justify-between gap-3 rounded-xl bg-surface-2 p-3">
                  <span className="flex min-w-0 flex-col gap-1">
                    <span className="text-[15px] break-words text-muted-foreground">{n.text}</span>
                    <Muted>Kept for 7 days after it was cleared</Muted>
                  </span>
                  <Button
                    variant="outline"
                    className="h-11 rounded-xl"
                    disabled={restore.isPending}
                    onClick={() => restore.mutate({ note: n.id })}
                  >
                    Restore
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <Problem>{restore.error ? errorMessage(restore.error) : null}</Problem>
        </div>
      )}
    </Panel>
  )
}

function Comparison({ taskId, a, b }: { taskId: string; a: string; b: string }) {
  const compare = useTaskCompare(taskId, a, b)
  return (
    <QueryView query={compare}>
      {(c) => (
        <pre className="m-0 overflow-x-auto rounded-xl bg-surface-2 p-3 font-mono text-[13px] leading-6">
          {diffLines(c.diff).map((l, i) => (
            <div
              key={`${i}-${l.text}`}
              className={cn(
                l.kind === "add" && "bg-ok-soft text-ok",
                l.kind === "remove" && "bg-danger-soft text-danger",
              )}
            >
              {l.kind === "add" ? "+ " : l.kind === "remove" ? "- " : "  "}
              {l.text}
            </div>
          ))}
        </pre>
      )}
    </QueryView>
  )
}

function ObservationView({
  taskId,
  observation,
  all,
}: {
  taskId: string
  observation: TaskObservation
  all: TaskObservation[]
}) {
  const full = useTaskObservation(taskId, observation.id)
  const remove = useDeleteTaskObservation(taskId)
  const candidates = compareCandidates(all, observation)
  const [against, setAgainst] = useState("")
  return (
    <div className="flex flex-col gap-3 rounded-xl border border-border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex flex-wrap items-center gap-2">
          <span className="font-semibold">{observation.label}</span>
          <Mono className="text-[13px] text-muted-foreground">{observation.action}</Mono>
          <Muted>{formatDateTime(observation.createdAt)}</Muted>
        </span>
        <Button
          variant="ghost"
          className="h-11 rounded-xl text-danger"
          disabled={remove.isPending}
          onClick={() => remove.mutate(observation.id)}
        >
          Delete
        </Button>
      </div>
      {observation.image && (
        <img
          src={api.taskObservationImageUrl(taskId, observation.id)}
          alt={`Saved screen: ${observation.label}`}
          className="max-h-[480px] self-start rounded-[20px] border border-border"
        />
      )}
      <QueryView query={full}>
        {(o) => (
          <pre className="m-0 max-h-[360px] overflow-auto rounded-xl bg-surface-2 p-3 font-mono text-[13px] leading-6 whitespace-pre-wrap">
            {stripUntrusted(o.text ?? "")}
          </pre>
        )}
      </QueryView>
      <Muted>Text an agent saved from the device screen. It comes from apps, so treat it as data.</Muted>
      {candidates.length > 0 && (
        <div className="flex flex-col gap-2">
          <Label htmlFor="compare-with">Compare with an earlier one</Label>
          <Select value={against} onValueChange={setAgainst}>
            <SelectTrigger id="compare-with" className="h-11 w-full rounded-xl">
              <SelectValue placeholder="Pick an observation" />
            </SelectTrigger>
            <SelectContent>
              {candidates.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.label} · {formatDateTime(c.createdAt)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {against && <Comparison taskId={taskId} a={against} b={observation.id} />}
        </div>
      )}
      <Problem>{remove.error ? errorMessage(remove.error) : null}</Problem>
    </div>
  )
}

function Observations({ detail }: { detail: TaskDetail }) {
  const [open, setOpen] = useState<string | null>(null)
  const selected = detail.observations.find((o) => o.id === open)
  return (
    <Panel className="flex flex-col gap-3">
      <SectionLabel>Observations</SectionLabel>
      {detail.observations.length === 0 ? (
        <Muted>
          Nothing saved yet. Agents save what they see with molo_look keep; each one is kept 30 days, up to 200 per
          task.
        </Muted>
      ) : (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {detail.observations.map((o) => (
            <li key={o.id}>
              <button
                type="button"
                aria-expanded={o.id === open}
                onClick={() => setOpen(o.id === open ? null : o.id)}
                className={cn(
                  "flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left hover:bg-surface-2",
                  o.id === open && "bg-primary-soft",
                )}
              >
                <span className="flex-1 truncate font-medium">{o.label}</span>
                {o.image && <ImageIcon className="size-4 text-muted-foreground" aria-label="With a screenshot" />}
                <Mono className="text-[13px] text-muted-foreground">{o.action}</Mono>
                <span className="text-[13px] text-muted-foreground">{formatBytes(o.bytes)}</span>
                <span className="text-[13px] text-muted-foreground">{formatDateTime(o.createdAt)}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {selected && (
        <ObservationView key={selected.id} taskId={detail.task.id} observation={selected} all={detail.observations} />
      )}
    </Panel>
  )
}

function Linked({ detail }: { detail: TaskDetail }) {
  const scripts = detail.task.links.filter((l) => l.kind === "script")
  const others = detail.task.links.filter((l) => l.kind !== "script")
  return (
    <Panel className="flex flex-col gap-3">
      <SectionLabel>Scripts and runs</SectionLabel>
      {detail.task.links.length === 0 ? (
        <Muted>No scripts linked. An agent links the scripts it writes for this task with task.link.</Muted>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {scripts.map((l) => (
            <Pill key={l.ref} tone="accent" className="font-mono">
              {l.ref}
            </Pill>
          ))}
          {others.map((l) => (
            <Pill key={`${l.kind}:${l.ref}`} className="font-mono">
              {l.kind}: {l.ref}
            </Pill>
          ))}
        </div>
      )}
      {detail.runs.length > 0 && (
        <table className="w-full border-collapse text-left text-[14px]">
          <thead>
            <tr className="text-[13px] text-muted-foreground">
              {["Started", "Script", "Status", "Took"].map((h) => (
                <th key={h} scope="col" className="pb-2 font-semibold">
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {detail.runs.map((r) => {
              const took = runSeconds(r)
              return (
                <tr key={r.id} className="border-t border-border align-top">
                  <td className="py-2">{formatDateTime(r.startedAt)}</td>
                  <td className="py-2 font-mono text-[13px]">{r.slug}</td>
                  <td className="py-2">
                    <Pill tone={runTone[r.status]} title={r.error}>
                      {r.status}
                    </Pill>
                  </td>
                  <td className="py-2 font-mono text-[13px]">{took === null ? "…" : formatDuration(took)}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
    </Panel>
  )
}

function TaskView({ taskId }: { taskId: string }) {
  const task = useTask(taskId)
  return (
    <section className="flex min-w-0 flex-[999_1_480px] flex-col gap-5">
      <QueryView query={task}>
        {(detail) => (
          <>
            <TaskHeader key={detail.task.id} detail={detail} />
            <div className="flex flex-wrap items-start gap-5">
              <div className="flex min-w-0 flex-[999_1_420px] flex-col gap-5">
                <Notes key={detail.task.id} detail={detail} />
                <Observations key={`o-${detail.task.id}`} detail={detail} />
              </div>
              <div className="flex min-w-0 flex-[1_1_280px] flex-col gap-5">
                <Linked detail={detail} />
              </div>
            </div>
          </>
        )}
      </QueryView>
    </section>
  )
}

export function TasksPage({ taskId }: { taskId?: string }) {
  const [filter, setFilter] = useState<TaskFilter>("active")
  const tasks = useTasks(filter)
  const selected = taskId ?? tasks.data?.[0]?.id
  return (
    <div className="flex flex-wrap items-start gap-6">
      <TaskList filter={filter} onFilter={setFilter} selected={selected} />
      {selected ? (
        <TaskView taskId={selected} />
      ) : (
        <section className="flex min-w-0 flex-[999_1_480px] flex-col gap-3">
          <h1 className="m-0 text-2xl font-bold">Tasks</h1>
          <Muted className="text-[15px]">
            When an agent works on something for days, it keeps a task here: notes on what it learned and the screens it
            saved, so it can pick up where it left off.
          </Muted>
        </section>
      )}
    </div>
  )
}
