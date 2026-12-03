export type SupportKind = "tip" | "monthly"

export type SupportLinkInput = {
  siteUrl: string
  id?: string
  kind?: SupportKind
  amount?: number
  from?: number
}

export function supportLink({ siteUrl, id, kind, amount, from }: SupportLinkInput): string {
  const url = new URL(siteUrl)
  if (from !== undefined) url.searchParams.set("utm_content", `card-${from}`)
  const fragment = new URLSearchParams()
  if (id) fragment.set("id", id)
  if (kind) fragment.set("plan", kind)
  if (kind && amount !== undefined && Number.isFinite(amount)) fragment.set("amount", String(amount))
  const hash = fragment.toString()
  url.hash = hash
  return url.toString()
}

export const MIN_TIP = 2

export function validTip(amount: number): boolean {
  return Number.isFinite(amount) && amount >= MIN_TIP && amount <= 1000
}
