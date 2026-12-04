import type { Variable, VariableKind } from "@/api/types"

export const MIN_SECRET_LENGTH = 4
const NAME = /^[A-Z][A-Z0-9_]{0,63}$/
const SLUG = /^[a-z0-9][a-z0-9-]{0,63}$/

export function variableProblem(input: { name: string; kind: VariableKind; value: string; script?: string }) {
  if (!NAME.test(input.name)) return "Use A–Z, 0–9 and _, starting with a letter, up to 64 characters."
  if (input.script && !SLUG.test(input.script)) return "A script slug uses a–z, 0–9 and -, up to 64 characters."
  if (input.kind === "secret" && input.value.length < MIN_SECRET_LENGTH)
    return `A secret needs at least ${MIN_SECRET_LENGTH} characters so it can be masked.`
  return null
}

export const variableKey = (v: Pick<Variable, "name" | "script">) => `${v.script ?? ""}/${v.name}`

export function sortVariables(list: Variable[]) {
  return [...list].sort((a, b) => (a.script ?? "").localeCompare(b.script ?? "") || a.name.localeCompare(b.name))
}

export function loginProblem(input: {
  name: string
  title: string
  password: string
  isNew: boolean
  script?: string
}) {
  const base = variableProblem({ name: input.name, kind: "var", value: "", script: input.script })
  if (base) return base
  if (input.title.trim() === "") return "Give the login a title."
  if (input.isNew && input.password.length < MIN_SECRET_LENGTH)
    return `A password needs at least ${MIN_SECRET_LENGTH} characters so it can be masked.`
  if (!input.isNew && input.password !== "" && input.password.length < MIN_SECRET_LENGTH)
    return `A password needs at least ${MIN_SECRET_LENGTH} characters so it can be masked.`
  return null
}

export const splitList = (text: string) =>
  text
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter((s) => s !== "")

export const secondsLeft = (validUntil: string, now: number) =>
  Math.max(0, Math.ceil((new Date(validUntil).getTime() - now) / 1000))

export const nameFromTitle = (title: string) => {
  const name = title
    .toUpperCase()
    .replace(/[^A-Z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 56)
    .replace(/_+$/, "")
  if (name === "") return "LOGIN"
  return /^[A-Z]/.test(name) ? name : `LOGIN_${name}`
}
