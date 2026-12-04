import type { MoloApi } from "./api"
import { ApiError } from "./api"
import type { TrafficFlow, TrafficState } from "./types"

type TrafficApi = Pick<
  MoloApi,
  "traffic" | "setTrafficMode" | "openTrafficCapture" | "closeTrafficCapture" | "trafficFlows" | "trafficFlow"
>

const flows: TrafficFlow[] = [
  {
    id: "mitm.1",
    seq: 1,
    start: 1200,
    end: 1290,
    wall: Date.parse("2026-12-04T09:58:00Z"),
    method: "GET",
    url: "https://api.greenleaf.example.dev/v2/offers?store=main",
    status: 200,
    mimeType: "application/json",
    size: 1840,
    requestHeaders: { Accept: "application/json", "User-Agent": "Greenleaf/5.2" },
    responseHeaders: { "Content-Type": "application/json", "Cache-Control": "no-store" },
    body: '{"offers":[{"id":"dairy-x2","title":"Double points on dairy","active":false},{"id":"bakery","title":"Weekend bakery deal","needsCode":true}]}',
  },
  {
    id: "mitm.2",
    seq: 2,
    start: 1400,
    end: 1471,
    method: "POST",
    url: "https://api.greenleaf.example.dev/v2/offers/dairy-x2/activate",
    status: 200,
    mimeType: "application/json",
    size: 96,
    requestHeaders: { "Content-Type": "application/json" },
    postData: '{"store":"main"}',
    body: '{"status":"ok","points":1200}',
  },
  {
    id: "mitm.3",
    seq: 3,
    start: 1500,
    end: 1530,
    method: "GET",
    url: "https://cdn.greenleaf.example.dev/img/dairy.webp",
    status: 200,
    mimeType: "image/webp",
    size: 48_200,
    bodySkipped: "type",
  },
  {
    id: "mitm.4",
    seq: 4,
    start: 1600,
    end: 1650,
    method: "GET",
    url: "https://api.parcelo.example.dev/v1/track",
    status: 401,
    mimeType: "application/json",
    body: '{"error":"session expired"}',
  },
]

function settle(s: TrafficState): TrafficState {
  s.inspecting = s.mode === "always" || (s.mode === "on-demand" && s.windows.length > 0)
  return structuredClone(s)
}

export function createFixtureTraffic(): TrafficApi {
  const states = new Map<string, TrafficState>()
  const stateOf = (id: string): TrafficState => {
    let s = states.get(id)
    if (!s) {
      s = {
        mode: "on-demand",
        running: true,
        available: true,
        inspecting: false,
        caInstalled: true,
        flows: 4,
        windows: [],
      }
      states.set(id, s)
    }
    return s
  }
  return {
    async traffic(id) {
      return settle(stateOf(id))
    },
    async setTrafficMode(id, mode) {
      const s = stateOf(id)
      s.mode = mode
      if (mode === "off") s.windows = []
      return settle(s)
    },
    async openTrafficCapture(id, minutes = 10) {
      const s = stateOf(id)
      if (s.mode === "off") throw new ApiError(409, "Traffic is off on this device.")
      const now = Date.now()
      s.windows = [
        ...s.windows.filter((w) => w.by !== "owner"),
        {
          id: "w_owner",
          by: "owner",
          opened: new Date(now).toISOString(),
          until: new Date(now + minutes * 60_000).toISOString(),
        },
      ]
      return settle(s)
    },
    async closeTrafficCapture(id) {
      const s = stateOf(id)
      s.windows = []
      return settle(s)
    },
    async trafficFlows(id, query) {
      if (stateOf(id).mode === "off") throw new ApiError(409, "Traffic is off on this device.")
      const c = query.contains?.toLowerCase()
      const list = flows
        .filter((f) => !c || f.url.toLowerCase().includes(c))
        .filter((f) => !query.status || String(f.status ?? "").startsWith(query.status[0] ?? ""))
        .map(({ body: _b, postData: _p, ...f }) => f)
      return { flows: list, last: flows.length }
    },
    async trafficFlow(_id, flowId) {
      const f = flows.find((x) => x.id === flowId)
      if (!f) throw new ApiError(404, "No such request.")
      return structuredClone(f)
    },
  }
}
