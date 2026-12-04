import { describe, expect, test } from "bun:test"
import type { LauncherGroup, LauncherLayout } from "@/api/types"
import { fixtureGroups } from "@/api/fixture-launcher"
import { matchApps, moveApp } from "./launcher"

const layout: LauncherLayout = {
  version: 1,
  newApps: "new",
  sections: [
    { name: "Pinned", packages: ["a.one", "a.two"] },
    { name: "Work", packages: ["a.three"] },
  ],
}

describe("moveApp", () => {
  test("moves between sections", () => {
    expect(moveApp(layout, "a.one", "Work").sections).toEqual([
      { name: "Pinned", packages: ["a.two"] },
      { name: "Work", packages: ["a.three", "a.one"] },
    ])
  })
  test("null takes it out of every section", () => {
    expect(moveApp(layout, "a.three", null).sections.flatMap((s) => s.packages)).toEqual(["a.one", "a.two"])
  })
})

describe("fixtureGroups", () => {
  test("new apps first, sections, then the rest", () => {
    const g = fixtureGroups(layout, ["a.one", "a.three", "b.fresh", "b.old"], ["a.one", "a.three", "b.old"])
    expect(g.map((x) => [x.kind, x.apps.map((a) => a.package)])).toEqual([
      ["new", ["b.fresh"]],
      ["section", ["a.one"]],
      ["section", ["a.three"]],
      ["rest", ["b.old"]],
    ])
  })
  test("az mode has no new group", () => {
    const g = fixtureGroups({ ...layout, newApps: "az" }, ["b.fresh"], [])
    expect(g.map((x) => x.kind)).toEqual(["section", "section", "rest"])
  })
})

describe("matchApps", () => {
  test("one deduplicated result list by label or package", () => {
    const groups: LauncherGroup[] = [
      { name: "A", kind: "section", apps: [{ package: "x.cam", label: "Camera", new: false }] },
      {
        name: "B",
        kind: "rest",
        apps: [
          { package: "x.clock", label: "Clock", new: false },
          { package: "x.cam", label: "Camera", new: false },
        ],
      },
    ]
    expect(matchApps(groups, "cam").flatMap((g) => g.apps.map((a) => a.package))).toEqual(["x.cam"])
    expect(matchApps(groups, " ")).toBe(groups)
  })
})
