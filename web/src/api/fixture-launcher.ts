import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { LauncherApp, LauncherGroup, LauncherLayout, LauncherTask } from "./types"

type LauncherApi = Pick<
  MoloApi,
  "launcherState" | "launcher" | "putLauncherLayout" | "openLauncherApp" | "closeLauncherTask"
>

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

export const fixtureLabels: Record<string, string> = {
  "com.android.settings": "Settings",
  "com.android.documentsui": "Files",
  "com.android.camera2": "Camera",
  "com.android.deskclock": "Clock",
  "com.android.contacts": "Contacts",
  "com.android.gallery3d": "Gallery",
  "com.android.calendar": "Calendar",
  "dev.example.chatterly": "Chatterly",
  "dev.example.greenleaf": "Greenleaf Market",
  "dev.example.notewise": "Notewise",
  "dev.example.parcelo": "Parcelo",
  "dev.example.testshop": "Test Shop",
}

const fallback = (pkg: string) => {
  const last = pkg.slice(pkg.lastIndexOf(".") + 1)
  return last ? last[0]!.toUpperCase() + last.slice(1) : pkg
}

const app = (p: string, isNew = false): LauncherApp => ({
  package: p,
  label: fixtureLabels[p] ?? fallback(p),
  new: isNew,
})
const byLabel = (a: LauncherApp, b: LauncherApp) => a.label.localeCompare(b.label)

export function fixtureGroups(layout: LauncherLayout, launchable: string[], known: string[]): LauncherGroup[] {
  const placed = new Set<string>()
  const sections: LauncherGroup[] = layout.sections.map((s) => ({
    name: s.name,
    kind: "section",
    apps: s.packages.filter((p) => launchable.includes(p) && !placed.has(p) && placed.add(p)).map((p) => app(p)),
  }))
  const rest = launchable.filter((p) => !placed.has(p))
  const fresh = layout.newApps === "az" ? [] : rest.filter((p) => !known.includes(p))
  const groups: LauncherGroup[] = []
  if (fresh.length) groups.push({ name: "New", kind: "new", apps: fresh.map((p) => app(p, true)).toSorted(byLabel) })
  groups.push(...sections)
  const others = rest.filter((p) => !fresh.includes(p))
  if (others.length || !sections.length)
    groups.push({ name: "Everything else", kind: "rest", apps: others.map((p) => app(p)).toSorted(byLabel) })
  return groups
}

export function createFixtureLauncher(
  running: (id: string) => boolean,
  installed: (id: string) => string[],
): LauncherApi {
  const system = Object.keys(fixtureLabels).filter((p) => p.startsWith("com.android."))
  const layouts = new Map<string, LauncherLayout>()
  const known = new Map<string, string[]>()
  const tasks = new Map<string, LauncherTask[]>()
  let nextTask = 40
  const launchable = (id: string) => [...system, ...installed(id)]
  const layoutOf = (id: string): LauncherLayout => {
    let l = layouts.get(id)
    if (!l) {
      l = {
        version: 1,
        newApps: "new",
        sections: [
          { name: "Pinned", packages: ["dev.example.greenleaf", "dev.example.chatterly", "com.android.camera2"] },
          { name: "Work", packages: ["dev.example.notewise"] },
        ],
      }
      layouts.set(id, l)
      known.set(
        id,
        launchable(id).filter((p) => p !== "dev.example.parcelo"),
      )
    }
    return l
  }
  const tasksOf = (id: string) => {
    if (!tasks.has(id))
      tasks.set(id, [
        { id: 31, package: "dev.example.chatterly", label: "Chatterly" },
        { id: 27, package: "com.android.settings", label: "Settings" },
      ])
    return tasks.get(id) ?? []
  }
  const check = (id: string) => {
    if (!running(id)) throw new ApiError(409, "the device is asleep")
  }
  const state = (id: string) => ({ foreground: "molo.home", home: true, tasks: structuredClone(tasksOf(id)) })
  return {
    async launcherState(id) {
      await delay(60)
      check(id)
      return state(id)
    },
    async launcher(id) {
      await delay()
      check(id)
      const layout = layoutOf(id)
      return {
        state: state(id),
        layout: structuredClone(layout),
        groups: fixtureGroups(layout, launchable(id), known.get(id) ?? []),
      }
    },
    async putLauncherLayout(id, next) {
      await delay()
      const cur = layoutOf(id)
      if (next.version !== cur.version)
        throw new ApiError(409, "the home screen changed meanwhile; reload it and try again")
      const names = next.sections.map((s) => s.name.trim().toLowerCase())
      if (names.some((n) => !n)) throw new ApiError(422, "home: invalid layout: a section has no name")
      if (new Set(names).size !== names.length)
        throw new ApiError(422, "home: invalid layout: two sections share a name")
      const saved: LauncherLayout = {
        version: cur.version + 1,
        newApps: next.newApps ?? "new",
        sections: next.sections.map((s) => ({ name: s.name.trim(), packages: [...new Set(s.packages)] })),
      }
      layouts.set(id, saved)
      return structuredClone(saved)
    },
    async openLauncherApp(id, pkg) {
      await delay(200)
      check(id)
      if (!launchable(id).includes(pkg)) throw new ApiError(422, `${pkg} is not installed or has no launcher activity`)
      known.set(id, [...new Set([...(known.get(id) ?? []), pkg])])
      const list = tasksOf(id).filter((t) => t.package !== pkg)
      tasks.set(id, [{ id: nextTask++, package: pkg, label: fixtureLabels[pkg] ?? fallback(pkg) }, ...list])
    },
    async closeLauncherTask(id, task) {
      await delay(120)
      check(id)
      tasks.set(
        id,
        tasksOf(id).filter((t) => t.id !== task),
      )
    },
  }
}
