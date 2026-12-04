import { describe, expect, test } from "bun:test"
import { readdirSync, readFileSync } from "node:fs"

const dir = (p: string) => new URL(p, import.meta.url)
const stories = (sub: string) =>
  readdirSync(dir(sub), { withFileTypes: true })
    .filter((e) => e.name.endsWith(".stories.tsx"))
    .map((e) => readFileSync(dir(`${sub}/${e.name}`), "utf8"))
    .join("\n")

describe("stories", () => {
  test("every ui component has a story", () => {
    const all = stories("./ui")
    const missing = readdirSync(dir("../components/ui"))
      .filter((f) => f.endsWith(".tsx"))
      .map((f) => f.replace(".tsx", ""))
      .filter((name) => !all.includes(`@/components/ui/${name}"`))
    expect(missing).toEqual([])
  })

  test("every kit export has a story", () => {
    const source = readFileSync(dir("../components/kit.tsx"), "utf8")
    const exported = [...source.matchAll(/export function (\w+)/g)].map((m) => m[1] ?? "")
    const all = stories("./kit")
    expect(exported.filter((name) => !new RegExp(`\\b${name}\\b`).test(all))).toEqual([])
  })
})
