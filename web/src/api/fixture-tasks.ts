import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { Task, TaskDetail, TaskNote, TaskObservation, TaskRun } from "./types"
import { taskTitleProblem, textProblem } from "@/lib/tasks"

type TaskApi = Pick<
  MoloApi,
  | "tasks"
  | "task"
  | "createTask"
  | "updateTask"
  | "deleteTask"
  | "addTaskNote"
  | "updateTaskNote"
  | "deleteTaskNote"
  | "taskObservation"
  | "deleteTaskObservation"
  | "compareTaskObservations"
  | "taskObservationImageUrl"
>

type Stored = { task: Task; notes: TaskNote[]; observations: (TaskObservation & { text: string })[]; runs: TaskRun[] }

const AGENT = "Claude via MCP"
const DEVICE = "pixel-ish"

const offersBefore = `<untrusted source="screen">
com.greenleaf.market/.OffersActivity · rot=0 · gen=4 · nodes=6/41
[e1] tabs "Offers"
[e2] txt "7 promotions"
[e3] btn "Activate" desc=Double points on dairy
[e4] btn "Activate" desc=Free delivery over 30
[e5] btn "Enter code" desc=Weekend bakery deal
</untrusted>`

const offersAfter = `<untrusted source="screen">
com.greenleaf.market/.OffersActivity · rot=0 · gen=9 · nodes=6/41
[e1] tabs "Offers"
[e2] txt "1 promotion left"
[e3] txt "Activated" desc=Double points on dairy
[e4] txt "Activated" desc=Free delivery over 30
[e5] btn "Enter code" desc=Weekend bakery deal
</untrusted>`

function seed(): Stored[] {
  const promos: Stored = {
    task: {
      id: "t_5b1e0c9a7d21",
      title: "Greenleaf: activate promos",
      goal: "Every Monday activate all new Greenleaf Market promotions and read the loyalty card barcode.",
      status: "open",
      createdBy: AGENT,
      createdAt: "2026-11-30T08:00:00Z",
      updatedAt: "2026-12-03T14:05:00Z",
      notes: 3,
      observations: 3,
      links: [{ kind: "script", ref: "greenleaf-promos" }],
    },
    notes: [
      {
        id: "n_1",
        author: AGENT,
        text: "Offers is the second tab; promotions load after about 2 seconds, wait for the count.",
        pinned: true,
        createdAt: "2026-11-30T08:20:00Z",
        updatedAt: "2026-11-30T08:20:00Z",
      },
      {
        id: "n_2",
        author: AGENT,
        text: "6 of 7 activated, 1 needs a coupon code. Asked the owner for it.",
        pinned: false,
        createdAt: "2026-12-01T09:12:00Z",
        updatedAt: "2026-12-01T09:12:00Z",
      },
      {
        id: "n_3",
        author: "owner",
        text: "The bakery code comes in the Saturday newsletter.",
        pinned: false,
        createdAt: "2026-12-02T18:40:00Z",
        updatedAt: "2026-12-02T18:40:00Z",
      },
      {
        id: "n_4",
        author: AGENT,
        text: "Tried the Promo tab first; it does not exist in this build.",
        pinned: false,
        createdAt: "2026-11-30T08:10:00Z",
        updatedAt: "2026-11-30T08:10:00Z",
        deletedAt: "2026-12-01T09:00:00Z",
      },
    ],
    observations: [
      {
        id: "o_3",
        label: "loyalty card",
        device: DEVICE,
        action: "screen",
        author: AGENT,
        image: true,
        bytes: 148_000,
        createdAt: "2026-12-03T14:05:00Z",
        text: '{"device":"pixel-ish","scale":0.53}',
      },
      {
        id: "o_2",
        label: "offers",
        device: DEVICE,
        action: "ui",
        author: AGENT,
        image: false,
        bytes: offersAfter.length,
        createdAt: "2026-12-03T14:02:00Z",
        text: offersAfter,
      },
      {
        id: "o_1",
        label: "offers",
        device: DEVICE,
        action: "ui",
        author: AGENT,
        image: false,
        bytes: offersBefore.length,
        createdAt: "2026-11-30T08:15:00Z",
        text: offersBefore,
      },
    ],
    runs: [
      {
        id: "r_8c1d",
        slug: "greenleaf-promos",
        rev: "4f2a9c1",
        device: DEVICE,
        startedBy: AGENT,
        status: "ok",
        startedAt: "2026-12-03T14:00:00Z",
        finishedAt: "2026-12-03T14:01:42Z",
      },
      {
        id: "r_7b0e",
        slug: "greenleaf-promos",
        rev: "1d07e3b",
        device: DEVICE,
        startedBy: AGENT,
        status: "failed",
        error: "verify failed: Activate the promotions on the Offers tab",
        startedAt: "2026-12-01T09:00:00Z",
        finishedAt: "2026-12-01T09:00:51Z",
      },
    ],
  }
  const parcels: Stored = {
    task: {
      id: "t_0d4f7a2b9e10",
      title: "Parcelo: track the camera order",
      goal: "Check the delivery status once a day and note any change.",
      status: "paused",
      createdBy: AGENT,
      createdAt: "2026-11-28T10:00:00Z",
      updatedAt: "2026-12-02T10:00:00Z",
      notes: 0,
      observations: 0,
      links: [],
    },
    notes: [],
    observations: [],
    runs: [],
  }
  return [promos, parcels]
}

function counted(s: Stored): Task {
  return {
    ...s.task,
    notes: s.notes.filter((n) => !n.deletedAt).length,
    observations: s.observations.length,
    pinned: s.notes.findLast((n) => n.pinned && !n.deletedAt),
  }
}

function touch(s: Stored) {
  s.task = { ...s.task, updatedAt: new Date().toISOString() }
}

function meta(o: TaskObservation & { text: string }): TaskObservation {
  const copy: TaskObservation = { ...o }
  delete copy.text
  return copy
}

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

const IMAGE =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="270" height="480"><rect width="270" height="480" rx="20" fill="#141418"/><rect x="40" y="200" width="190" height="60" fill="#EDEDEF"/></svg>',
  )

export function createFixtureTasks(): TaskApi {
  let store = seed()
  let next = 10
  const id = (prefix: string) => `${prefix}${(next++).toString(16).padStart(12, "0")}`
  const find = (taskId: string) => {
    const s = store.find((x) => x.task.id === taskId)
    if (!s) throw new ApiError(404, "tasks: not found")
    return s
  }
  return {
    async tasks(filter) {
      await delay()
      return structuredClone(
        store
          .filter(
            (s) => filter === "all" || (filter === "active" ? s.task.status !== "done" : s.task.status === filter),
          )
          .map(counted),
      )
    },
    async task(taskId) {
      await delay()
      const s = find(taskId)
      const detail: TaskDetail = {
        task: counted(s),
        notes: s.notes.filter((n) => !n.deletedAt),
        cleared: s.notes.filter((n) => n.deletedAt),
        observations: s.observations.map(meta),
        runs: s.runs,
      }
      return structuredClone(detail)
    },
    async createTask(title, goal) {
      await delay()
      const problem = taskTitleProblem(title) ?? textProblem(goal, "A goal")
      if (problem) throw new ApiError(422, problem)
      const at = new Date().toISOString()
      const task: Task = {
        id: id("t_"),
        title: title.trim(),
        goal: goal.trim(),
        status: "open",
        createdBy: "owner",
        createdAt: at,
        updatedAt: at,
        notes: 0,
        observations: 0,
        links: [],
      }
      store = [{ task, notes: [], observations: [], runs: [] }, ...store]
      return structuredClone(task)
    },
    async updateTask(taskId, patch) {
      await delay()
      const s = find(taskId)
      if (patch.title !== undefined) {
        const problem = taskTitleProblem(patch.title)
        if (problem) throw new ApiError(422, problem)
      }
      s.task = { ...s.task, ...patch }
      touch(s)
      return structuredClone(counted(s))
    },
    async deleteTask(taskId) {
      await delay()
      find(taskId)
      store = store.filter((s) => s.task.id !== taskId)
    },
    async addTaskNote(taskId, text, pinned) {
      await delay()
      const s = find(taskId)
      const problem = text.trim() ? textProblem(text, "A note") : "A note needs text."
      if (problem) throw new ApiError(422, problem)
      const at = new Date().toISOString()
      const n: TaskNote = { id: id("n_"), author: "owner", text: text.trim(), pinned, createdAt: at, updatedAt: at }
      s.notes = [...s.notes, n]
      touch(s)
      return structuredClone(n)
    },
    async updateTaskNote(taskId, noteId, patch) {
      await delay()
      const s = find(taskId)
      const n = s.notes.find((x) => x.id === noteId)
      if (!n) throw new ApiError(404, "tasks: not found")
      const updated: TaskNote = {
        ...n,
        text: patch.text?.trim() || n.text,
        pinned: patch.pinned ?? n.pinned,
        updatedAt: new Date().toISOString(),
        deletedAt: undefined,
      }
      s.notes = s.notes.map((x) => (x.id === noteId ? updated : x))
      return structuredClone(updated)
    },
    async deleteTaskNote(taskId, noteId) {
      await delay()
      const s = find(taskId)
      if (!s.notes.some((x) => x.id === noteId && !x.deletedAt)) throw new ApiError(404, "tasks: not found")
      s.notes = s.notes.map((x) => (x.id === noteId ? { ...x, deletedAt: new Date().toISOString() } : x))
    },
    async taskObservation(taskId, observationId) {
      await delay()
      const o = find(taskId).observations.find((x) => x.id === observationId)
      if (!o) throw new ApiError(404, "tasks: not found")
      return structuredClone(o)
    },
    async deleteTaskObservation(taskId, observationId) {
      await delay()
      const s = find(taskId)
      s.observations = s.observations.filter((x) => x.id !== observationId)
    },
    async compareTaskObservations(taskId, a, b) {
      await delay()
      const s = find(taskId)
      const oa = s.observations.find((x) => x.id === a)
      const ob = s.observations.find((x) => x.id === b)
      if (!oa || !ob) throw new ApiError(404, "tasks: not found")
      const before = oa.text.split("\n")
      const after = ob.text.split("\n")
      const removed = before.filter((l) => l.startsWith("[") && !after.includes(l)).map((l) => `- ${l}`)
      const added = after.filter((l) => l.startsWith("[") && !before.includes(l)).map((l) => `+ ${l}`)
      const header = after.find((l) => l.includes(" · ")) ?? ob.action
      return { a: meta(oa), b: meta(ob), diff: [header, ...removed, ...added].join("\n") }
    },
    taskObservationImageUrl: () => IMAGE,
  }
}
