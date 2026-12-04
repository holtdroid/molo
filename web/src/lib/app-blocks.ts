import type { AppBlockCategory, AppBlocks } from "@/api/types"

export const categoryInfo: Record<AppBlockCategory, { label: string; hint: string }> = {
  banking: { label: "Banking and payments", hint: "banks, payment apps and crypto wallets" },
  passwords: { label: "Passwords", hint: "password managers and authenticators" },
  molo: { label: "Molo", hint: "Molo's own apps on the device" },
}

export const categories: AppBlockCategory[] = ["banking", "passwords", "molo"]

const packageRe = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$/

export function packageProblem(pkg: string, blocks: AppBlocks): string | null {
  const p = pkg.trim()
  if (!packageRe.test(p)) return "A package name looks like com.example.app"
  if (blocks.blocked.includes(p) || blocks.allowed.includes(p)) return "It is already on a list"
  return null
}

export function setCategory(blocks: AppBlocks, c: AppBlockCategory, on: boolean): AppBlocks {
  const rest = blocks.categories.filter((x) => x !== c)
  return { ...blocks, categories: on ? categories.filter((x) => x === c || rest.includes(x)) : rest }
}

export function addPackage(blocks: AppBlocks, list: "blocked" | "allowed", pkg: string): AppBlocks {
  return { ...blocks, [list]: [...blocks[list], pkg.trim()].toSorted() }
}

export function removePackage(blocks: AppBlocks, list: "blocked" | "allowed", pkg: string): AppBlocks {
  return { ...blocks, [list]: blocks[list].filter((p) => p !== pkg) }
}
