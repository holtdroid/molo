import { describe, expect, test } from "bun:test"
import type { TaskNote, TaskObservation } from "@/api/types"
import {
  compareCandidates,
  diffLines,
  orderNotes,
  runSeconds,
  stripUntrusted,
  taskTitleProblem,
  textProblem,
} from "./tasks"

const note = (id: string, createdAt: string, pinned = false): TaskNote => ({
  id,
  author: "owner",
  text: id,
  pinned,
  createdAt,
  updatedAt: createdAt,
})

const obs = (id: string, label: string, createdAt: string): TaskObservation => ({
  id,
  label,
  action: "ui",
  author: "Claude via MCP",
  image: false,
  bytes: 10,
  createdAt,
})

test("pinned notes first, then newest", () => {
  const list = orderNotes([
    note("old", "2026-12-01T10:00:00Z"),
    note("pin-old", "2026-12-01T09:00:00Z", true),
    note("new", "2026-12-02T10:00:00Z"),
    note("pin-new", "2026-12-02T09:00:00Z", true),
  ])
  expect(list.map((n) => n.id)).toEqual(["pin-new", "pin-old", "new", "old"])
})

describe("taskTitleProblem", () => {
  test.each([
    ["Greenleaf promos", false],
    ["   ", true],
    ["x".repeat(80), false],
    ["x".repeat(81), true],
  ])("%s", (title, bad) => {
    expect(taskTitleProblem(title) !== null).toBe(bad)
  })
})

test("text is at most 2 KB in bytes", () => {
  expect(textProblem("a".repeat(2048), "A note")).toBeNull()
  expect(textProblem("я".repeat(1025), "A note")).not.toBeNull()
})

test("diff lines drop the untrusted markers", () => {
  const diff =
    '<untrusted source="screen">\napp/.Main · rot=0\n- [e2] txt "7 offers"\n+ [e2] txt "5 offers"\n</untrusted>'
  expect(diffLines(diff)).toEqual([
    { kind: "same", text: "app/.Main · rot=0" },
    { kind: "remove", text: '[e2] txt "7 offers"' },
    { kind: "add", text: '[e2] txt "5 offers"' },
  ])
  expect(stripUntrusted("plain")).toBe("plain")
})

test("compare candidates: same label first, newest first", () => {
  const a = obs("a", "offers", "2026-12-01T10:00:00Z")
  const b = obs("b", "home", "2026-12-03T10:00:00Z")
  const c = obs("c", "offers", "2026-12-02T10:00:00Z")
  const d = obs("d", "offers", "2026-12-04T10:00:00Z")
  expect(compareCandidates([a, b, c, d], d).map((o) => o.id)).toEqual(["c", "a", "b"])
})

test("run seconds", () => {
  const run = {
    id: "r_1",
    slug: "s",
    rev: "abc",
    device: "d",
    startedBy: "owner",
    status: "ok" as const,
    startedAt: "2026-12-01T10:00:00Z",
    finishedAt: "2026-12-01T10:01:05Z",
  }
  expect(runSeconds(run)).toBe(65)
  expect(runSeconds({ ...run, finishedAt: undefined, status: "running" })).toBeNull()
})
