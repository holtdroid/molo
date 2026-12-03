import { describe, expect, test } from "bun:test"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"

const root = join(import.meta.dir, "..")
const banned = /\b(android|apks?|emulators?)\b/i

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name)
    if (e.isDirectory()) return sources(path)
    if (!/\.tsx?$/.test(e.name) || /\.test\.tsx?$|\.d\.ts$/.test(e.name)) return []
    return [path]
  })
}

function visibleText(source: string): string {
  return source.replace(/\.android\b|\bandroid\??:/g, "")
}

describe("store-safe UI strings", () => {
  test("the stripper keeps text and drops the API field", () => {
    expect(visibleText('d.android && `Version ${d.android}`, { android: "15" }')).not.toMatch(banned)
    expect(visibleText('"Runs Android"')).toMatch(banned)
  })

  test.each(sources(root).map((p) => [p.slice(root.length + 1), p]))("%s", (_, path) => {
    const lines = visibleText(readFileSync(path, "utf8"))
      .split("\n")
      .filter((l) => banned.test(l))
    expect(lines).toEqual([])
  })
})
