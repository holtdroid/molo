import { expect, test } from "bun:test"
import {
  bars,
  blockType,
  chartView,
  clampRunes,
  deltaTone,
  inputProblem,
  items,
  linePoints,
  lookup,
  num,
  parseMarkdown,
  points,
  progressView,
  str,
  toBase64,
  updatedText,
  walletView,
  widgetButtons,
  type Block,
  type WidgetSpec,
} from "./widgets"

const data = {
  points: 1200,
  card: "GL-1",
  nested: { tier: "Gold" },
  list: [{ title: "a" }, 3, { title: "b", icon: { app: "x" } }],
}

test("refs resolve only under data.", () => {
  expect(lookup(data, "data.points")).toBe(1200)
  expect(lookup(data, "data.nested.tier")).toBe("Gold")
  expect(lookup(data, "points")).toBeUndefined()
  expect(lookup(data, "data.nested.missing")).toBeUndefined()
  expect(lookup(data, "data.constructor")).toBeUndefined()
})

test("scalars format like the Go renderer", () => {
  expect(str(data, { $: "data.points" })).toBe("1200")
  expect(str(data, 1.5)).toBe("1.5")
  expect(str(data, 1e-7)).toBe("0.0000001")
  expect(str(data, true)).toBe("true")
  expect(str(data, { $: "data.nested" })).toBe("")
  expect(num(data, " 42 ")).toBe(42)
  expect(num(data, "x")).toBeUndefined()
  expect(clampRunes("héllo wörld", 5)).toBe("héll…")
})

test("blockType needs exactly one known key", () => {
  expect(blockType({ divider: {} })).toBe("divider")
  expect(blockType({ nope: 1 } as unknown as Block)).toBeUndefined()
  expect(blockType({ divider: {}, text: { md: "" } } as unknown as Block)).toBeUndefined()
})

test("list items drop junk and invalid icons", () => {
  const got = items(data, { $: "data.list" })
  expect(got.map((i) => i.title)).toEqual(["a", "b"])
  expect(got[1]?.icon).toBeUndefined()
  expect(items(data, { $: "data.points" })).toEqual([])
  expect(
    items(
      data,
      Array.from({ length: 30 }, (_, i) => ({ title: String(i) })),
    ).length,
  ).toBe(20)
  expect(items(data, [{ title: "x" }, { title: "y" }], 1).length).toBe(1)
})

test("points keep the last 90 and clamp", () => {
  const many = Array.from({ length: 100 }, (_, i) => i)
  expect(points({ p: many }, { $: "data.p" })).toHaveLength(90)
  expect(points({}, [1e20, -1e20])).toEqual([1e12, -1e12])
})

test("markdown: paragraphs, bullets, headings and inline marks", () => {
  const md = parseMarkdown("# Title\nline one\nline two\n\n- **bold** and `code`\n* *it*")
  expect(md[0]).toEqual({ heading: true, spans: [{ text: "Title" }] })
  expect(md[1]?.spans).toEqual([{ text: "line one line two" }])
  expect(md[2]?.gap).toBe(true)
  expect(md[3]?.spans).toEqual([{ text: "bold", bold: true }, { text: " and " }, { text: "code", code: true }])
  expect(md[4]?.spans).toEqual([{ text: "it", italic: true }])
})

test("progress, delta and updated", () => {
  expect(progressView({}, { value: 3, max: 4 })).toEqual({ text: "3 / 4", frac: 0.75 })
  expect(progressView({}, { value: 9, max: 0 }).frac).toBe(0)
  expect(deltaTone("+5")).toBe("ok")
  expect(deltaTone("−5")).toBe("danger")
  expect(deltaTone("5")).toBe("muted")
  expect(updatedText({ at: "2026-12-04T09:05:00Z" }, { at: { $: "data.at" }, by: "sync" })).toBe(
    "Updated Dec 4, 09:05 UTC · sync",
  )
})

test("charts scale to the box", () => {
  const c = chartView({}, { kind: "line", series: [{ name: "a", points: [0, 10] }] })
  expect(linePoints(c, [0, 10])).toBe("2.00,94.00 318.00,2.00")
  const b = chartView({}, { kind: "bar", series: [{ name: "", points: [5, 10] }] })
  expect(b.min).toBe(0)
  expect(bars(b)).toHaveLength(2)
  const flat = chartView({}, { kind: "spark", series: [{ name: "", points: [3, 3] }] })
  expect(flat.max).toBe(4)
})

test("wallet fields split into balance, tier, number and the rest", () => {
  const v = walletView(
    {
      kind: "wallet",
      program: "Greenleaf",
      fields: {
        balance: { $: "data.points" },
        number: { $: "data.card" },
        expiresOn: "Mar",
        empty: { $: "data.none" },
      },
    },
    data,
  )
  expect(v).toMatchObject({
    balance: "1200",
    number: "GL-1",
    tier: "",
    fields: [{ label: "Expires on", value: "Mar" }],
  })
})

test("widget buttons are numbered in document order, rows included", () => {
  const spec: WidgetSpec = {
    id: "w",
    title: "W",
    size: "m",
    blocks: [
      { button: { label: "A", run: "a" } },
      { row: { blocks: [{ stat: { label: "x", value: 1 } }, { button: { label: "B", run: "b" } }] } },
      { button: { label: "C", run: "c" } },
    ],
  }
  expect(widgetButtons(spec).map((b) => [b.label, b.path])).toEqual([
    ["A", "blocks.0"],
    ["B", "blocks.1.1"],
    ["C", "blocks.2"],
  ])
})

test("input checks and picture encoding", () => {
  expect(inputProblem("number", "12.5")).toBeUndefined()
  expect(inputProblem("number", "twelve")).toBe("Enter a number")
  expect(inputProblem("text", "  ")).toBe("Enter a value")
  expect(inputProblem("photo", "x")).toBeDefined()
  expect(toBase64(new Uint8Array([0x89, 0x50, 0x4e, 0x47]))).toBe("iVBORw==")
})
