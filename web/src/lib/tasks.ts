import type { TaskFilter, TaskNote, TaskObservation, TaskRun, TaskStatus } from "@/api/types"
import type { Tone } from "@/components/kit"

export const taskStatusView: Record<TaskStatus, { label: string; tone: Tone }> = {
  open: { label: "Open", tone: "accent" },
  paused: { label: "Paused", tone: "warn" },
  done: { label: "Done", tone: "ok" },
}

export const taskFilters: { value: TaskFilter; label: string }[] = [
  { value: "active", label: "Active" },
  { value: "done", label: "Done" },
  { value: "all", label: "All" },
]

export const runTone: Record<TaskRun["status"], Tone> = {
  queued: "neutral",
  running: "agent",
  ok: "ok",
  failed: "danger",
  skipped: "warn",
}

export const MAX_TITLE = 80
export const MAX_TEXT = 2048

export function byOwner(author: string): boolean {
  return author === "owner"
}

const time = (iso: string) => new Date(iso).getTime()

export function orderNotes(notes: TaskNote[]): TaskNote[] {
  return notes.toSorted((a, b) => Number(b.pinned) - Number(a.pinned) || time(b.createdAt) - time(a.createdAt))
}

export function taskTitleProblem(title: string): string | null {
  const t = title.trim()
  if (!t) return "Give the task a title."
  if (Array.from(t).length > MAX_TITLE) return `A title is at most ${MAX_TITLE} characters.`
  return null
}

export function textProblem(text: string, what: string): string | null {
  if (new TextEncoder().encode(text.trim()).length > MAX_TEXT) return `${what} is at most 2 KB.`
  return null
}

export function stripUntrusted(text: string): string {
  return text
    .replace(/<untrusted source="screen">\n?/g, "")
    .replace(/\n?<\/untrusted>/g, "")
    .trim()
}

export type DiffLine = { kind: "add" | "remove" | "same"; text: string }

export function diffLines(diff: string): DiffLine[] {
  return stripUntrusted(diff)
    .split("\n")
    .map((line) => {
      if (line.startsWith("+ ")) return { kind: "add", text: line.slice(2) }
      if (line.startsWith("- ")) return { kind: "remove", text: line.slice(2) }
      return { kind: "same", text: line }
    })
}

export function compareCandidates(list: TaskObservation[], selected: TaskObservation): TaskObservation[] {
  return list
    .filter((o) => o.id !== selected.id)
    .toSorted(
      (a, b) =>
        Number(b.label === selected.label) - Number(a.label === selected.label) ||
        time(b.createdAt) - time(a.createdAt),
    )
}

export function runSeconds(run: TaskRun): number | null {
  if (!run.finishedAt) return null
  return (time(run.finishedAt) - time(run.startedAt)) / 1000
}
