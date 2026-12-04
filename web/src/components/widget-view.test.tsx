import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { WalletSpec, WidgetSpec } from "@/lib/widgets"
import { WalletFace, WidgetCard, type Assets } from "./widget-view"

const assets: Assets = {
  codes: { "blocks.2": { svg: '<svg data-code="1"></svg>', number: "GL-1" }, code: { error: "bad code" } },
  icons: { "svg:leaf": '<svg data-icon="leaf"></svg>' },
  appIconUrl: (pkg) => `/api/v1/icons/app/${pkg}`,
}

const widget: WidgetSpec = {
  id: "points",
  title: "Points",
  icon: { icon: "svg:leaf" },
  size: "m",
  blocks: [
    { text: { md: { $: "data.note" }, tone: "muted" } },
    { stat: { label: "Balance", value: { $: "data.points" }, unit: "pts", delta: "+5" } },
    { code: { format: "qr", text: { $: "data.card" }, caption: "Scan me" } },
    { list: { items: [{ title: "Coffee", icon: { app: "com.example.cafe" } }] } },
    { row: { blocks: [{ button: { label: "Sync", run: "sync" } }, { divider: {} }] } },
  ],
}

test("widget renders data as text, never as markup", () => {
  const html = renderToStaticMarkup(
    <WidgetCard spec={widget} data={{ note: "<b>hi</b> **there**", points: 7, card: "GL-1" }} assets={assets} />,
  )
  expect(html).toContain("&lt;b&gt;hi&lt;/b&gt;")
  expect(html).toContain("<strong>there</strong>")
  expect(html).toContain(">7<")
  expect(html).toContain("text-ok")
  expect(html).toContain('data-code="1"')
  expect(html).toContain("Scan me")
  expect(html).toContain('data-icon="leaf"')
  expect(html).toContain('src="/api/v1/icons/app/com.example.cafe"')
  expect(html).toContain("Sync")
  expect(html).toMatch(/<button[^>]*disabled/)
})

test("wallet face shows balance, fields and the code error", () => {
  const spec: WalletSpec = {
    kind: "wallet",
    program: "Greenleaf Market",
    fields: { balance: { $: "data.points" }, number: { $: "data.card" }, memberSince: "2020" },
    code: { format: "qr", text: { $: "data.card" } },
  }
  const html = renderToStaticMarkup(
    <WalletFace spec={spec} data={{ points: 1200, card: "GL-1" }} assets={assets} large />,
  )
  expect(html).toContain("Greenleaf Market")
  expect(html).toContain("1200")
  expect(html).toContain("Member since")
  expect(html).toContain("bad code")
  expect(html).toContain("GL-1")
})
