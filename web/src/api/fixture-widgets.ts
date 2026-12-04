import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { OwnerPrompt, TaskRun, WidgetView } from "./types"

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

function sampleCode(seed: string, size = 25): string {
  let h = 2166136261
  for (const ch of seed) h = Math.imul(h ^ ch.charCodeAt(0), 16777619)
  const cells: string[] = []
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const finder = (x < 7 && y < 7) || (x >= size - 7 && y < 7) || (x < 7 && y >= size - 7)
      h = Math.imul(h ^ (x * 31 + y), 16777619)
      const on = finder
        ? Math.max(Math.abs((x % (size - 7)) - 3), Math.abs((y % (size - 7)) - 3)) !== 2
        : (h >>> 7) % 2 === 0
      if (on) cells.push(`M${x + 4} ${y + 4}h1v1h-1z`)
    }
  }
  const n = size + 8
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${n} ${n}" shape-rendering="crispEdges"><rect width="${n}" height="${n}" fill="#fff"/><path fill="#000" d="${cells.join("")}"/></svg>`
}

const leaf = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M5 19c0-8 5-13 14-14-1 9-6 14-14 14z" fill="var(--accent)"/><path d="M5 19l7-7" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>`

function initialWidgets(): WidgetView[] {
  const at = new Date(Date.now() - 40 * 60 * 1000).toISOString()
  return [
    {
      kind: "widget",
      id: "greenleaf-points",
      title: "Greenleaf points",
      spec: {
        id: "greenleaf-points",
        title: "Greenleaf points",
        icon: { icon: "svg:leaf" },
        size: "m",
        blocks: [
          {
            row: {
              blocks: [
                { stat: { label: "Balance", value: { $: "data.points" }, unit: "pts", delta: { $: "data.delta" } } },
                { tier: { name: { $: "data.tier" }, next: "Gold", progress: { $: "data.tierProgress" } } },
              ],
            },
          },
          { chart: { kind: "spark", series: [{ name: "", points: { $: "data.history" } }] } },
          { list: { items: { $: "data.promos" }, max: 3 } },
          { button: { label: "Sync now", run: "greenleaf-sync" } },
          { updated: { at: { $: "data.syncedAt" }, by: "greenleaf-sync" } },
        ],
        refresh: { run: "greenleaf-sync", every: "6h" },
      },
      data: {
        points: 1240,
        delta: "+60 this week",
        tier: "Silver",
        tierProgress: 0.62,
        history: [980, 1010, 1030, 1100, 1120, 1180, 1240],
        promos: [
          { title: "Double points on coffee", subtitle: "Until Sunday", trailing: "×2" },
          { title: "Free delivery", subtitle: "Orders over 30", trailing: "Active" },
        ],
        syncedAt: at,
      },
      codes: {},
      icons: { "svg:leaf": leaf },
      apps: [],
      updatedAt: at,
      updatedBy: "greenleaf-sync",
    },
    {
      kind: "wallet",
      id: "greenleaf",
      title: "Greenleaf Market",
      spec: {
        kind: "wallet",
        id: "greenleaf",
        program: "Greenleaf Market",
        icon: { icon: "svg:leaf" },
        fields: {
          balance: { $: "data.points" },
          tier: { $: "data.tier" },
          number: { $: "data.card" },
          expires: { $: "data.expires" },
        },
        code: { format: "qr", text: { $: "data.card" } },
        actions: [
          { label: "Activate all promos", run: "greenleaf-promos", params: { all: true } },
          {
            label: "Add a receipt",
            run: "greenleaf-receipt",
            input: { kind: "code", prompt: "Scan the receipt's code" },
          },
        ],
        refresh: { run: "greenleaf-sync", every: "6h" },
      },
      data: { points: "1 240", tier: "Silver", card: "GL 4417 0042 9981", expires: "Mar 2027" },
      codes: { code: { svg: sampleCode("GL 4417 0042 9981") } },
      icons: { "svg:leaf": leaf },
      apps: [],
      updatedAt: at,
      updatedBy: "greenleaf-sync",
    },
    {
      kind: "wallet",
      id: "north-air",
      title: "North Air Miles",
      spec: {
        kind: "wallet",
        id: "north-air",
        program: "North Air Miles",
        fields: { balance: { $: "data.miles" }, number: { $: "data.member" } },
        code: { format: "code128", text: { $: "data.member" } },
        actions: [{ label: "Check balance", run: "north-air-sync" }],
      },
      data: { miles: "18 450 mi", member: "NA88120457" },
      codes: { code: { error: "Sample data: barcodes are drawn by the server" } },
      icons: {},
      apps: [],
    },
  ]
}

type WidgetMethods = Pick<MoloApi, "widgets" | "deleteWidget" | "runWidget" | "prompts" | "answerPrompt" | "appIconUrl">

export function createFixtureWidgets(): WidgetMethods {
  let widgets = initialWidgets()
  let prompts: OwnerPrompt[] = []
  let seq = 0
  const find = (kind: string, id: string) => {
    const w = widgets.find((x) => x.kind === kind && x.id === id)
    if (!w) throw new ApiError(404, `widgets: not found: no ${kind} "${id}"`)
    return w
  }
  return {
    async widgets(kind) {
      await delay()
      return structuredClone(kind ? widgets.filter((w) => w.kind === kind) : widgets)
    },
    async deleteWidget(kind, id) {
      await delay()
      find(kind, id)
      widgets = widgets.filter((w) => !(w.kind === kind && w.id === id))
    },
    async runWidget(kind, id, input) {
      await delay()
      const w = find(kind, id)
      seq++
      const run: TaskRun = {
        id: `r_fixture${seq}`,
        slug: "greenleaf-promos",
        rev: "0000000",
        device: "Pixel 8",
        startedAt: new Date().toISOString(),
        startedBy: "owner",
        status: "queued",
      }
      if (w.id === "greenleaf" && input.action === 0) {
        const askedAt = new Date()
        prompts = [
          ...prompts,
          {
            id: `q_fixture${seq}`,
            run: run.id,
            script: "greenleaf-promos",
            name: "Greenleaf: activate promos",
            device: "Pixel 8",
            kind: "choose",
            question: "Which promos should I activate?",
            options: ["All of them", "Only coffee", "Only delivery"],
            askedAt: askedAt.toISOString(),
            expiresAt: new Date(askedAt.getTime() + 5 * 60 * 1000).toISOString(),
          },
        ]
      }
      return run
    },
    async prompts() {
      await delay(40)
      return structuredClone(prompts)
    },
    async answerPrompt(id) {
      await delay()
      if (!prompts.some((p) => p.id === id))
        throw new ApiError(404, "runs: the question was answered, cancelled or timed out")
      prompts = prompts.filter((p) => p.id !== id)
    },
    appIconUrl: () => "",
  }
}
