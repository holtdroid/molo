import { describe, expect, test } from "bun:test"
import type { AppBlocks } from "@/api/types"
import { addPackage, packageProblem, removePackage, setCategory } from "./app-blocks"

const blocks: AppBlocks = { categories: ["banking", "passwords", "molo"], blocked: ["com.b.app"], allowed: [] }

describe("app blocks", () => {
  test("setCategory keeps the order", () => {
    const off = setCategory(blocks, "passwords", false)
    expect(off.categories).toEqual(["banking", "molo"])
    expect(setCategory(off, "passwords", true).categories).toEqual(["banking", "passwords", "molo"])
  })

  test("packageProblem", () => {
    expect(packageProblem("com.a.app", blocks)).toBeNull()
    expect(packageProblem("not a package", blocks)).not.toBeNull()
    expect(packageProblem("com.b.app", blocks)).toBe("It is already on a list")
  })

  test("add and remove", () => {
    expect(addPackage(blocks, "blocked", " com.a.app ").blocked).toEqual(["com.a.app", "com.b.app"])
    expect(removePackage(blocks, "blocked", "com.b.app").blocked).toEqual([])
  })
})
