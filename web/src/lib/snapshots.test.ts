import { describe, expect, test } from "bun:test"
import { busyNote, needsSleep, snapshotMeta, snapshotName } from "./snapshots"

describe("snapshotName", () => {
  test.each([
    ["labelled", { id: "s1", label: "Before update", createdAt: "2026-11-09T19:30:00Z" }, "Before update"],
    ["unlabelled", { id: "s2", createdAt: "2026-11-09T19:30:00Z" }, "Snapshot of 9 Nov 2026, 19:30 UTC"],
  ])("%s", (_, s, want) => expect(snapshotName(s)).toBe(want))
})

describe("snapshotMeta", () => {
  test.each([
    [
      "with a size",
      { id: "s1", size: 3_100_000_000, createdAt: "2026-11-09T19:30:00Z" },
      "9 Nov 2026, 19:30 UTC · 3.1 GB",
    ],
    ["without", { id: "s2", createdAt: "2026-11-09T19:30:00Z" }, "9 Nov 2026, 19:30 UTC"],
  ])("%s", (_, s, want) => expect(snapshotMeta(s)).toBe(want))
})

describe("needsSleep", () => {
  test.each([
    ["stopped", false],
    ["running", true],
    ["starting", true],
    ["failed", true],
  ] as const)("%s", (state, want) => expect(needsSleep({ state })).toBe(want))
})

describe("busyNote", () => {
  test.each([
    [undefined, undefined],
    ["snapshot", "Taking a snapshot. The copy can take a few minutes; the device stays asleep."],
    ["restore", "Restoring a snapshot. The copy can take a few minutes; the device stays asleep."],
  ] as const)("%s", (busy, want) => expect(busyNote(busy)).toBe(want))
})
