import type { MoloApi, ReminderInputs } from "./api"
import { ApiError } from "./api"
import { createFixtureAgents } from "./fixture-agents"
import { createFixtureBuiltinAgent } from "./fixture-builtin-agent"
import { createFixtureLauncher } from "./fixture-launcher"
import { createFixturePush } from "./fixture-push"
import { createFixtureSafety, tokenOptions } from "./fixture-safety"
import { createFixtureTasks } from "./fixture-tasks"
import { createFixtureTraffic } from "./fixture-traffic"
import { createFixtureAI } from "./fixture-ai"
import { createFixtureWidgets } from "./fixture-widgets"
import type {
  Achievement,
  AchievementsView,
  ActivityEvent,
  AgentControl,
  AgentNote,
  AuthStatus,
  Device,
  DeviceApp,
  DeviceSnapshot,
  HostStats,
  IdentityStatus,
  InboxItem,
  Integrations,
  McpToken,
  Me,
  Passkey,
  ServerInfo,
  Settings,
  Skill,
  StorageInfo,
  SupportView,
  Variable,
  LoginEntry,
  VariableRequest,
} from "./types"
import { noSlotMessage } from "@/lib/errors"
import { shortId } from "@/lib/format"
import { emptyMemory, remember, type VariantId } from "@/lib/support-card"
import { supportLink } from "@/lib/support-link"
import { loginProblem, nameFromTitle, splitList, variableKey, variableProblem } from "@/lib/variables"

export const fixtureScenarios = [
  "default",
  "signed-out",
  "first-run",
  "env-identity",
  "integrations-off",
  "achievements-paused",
  "memory",
  "supporter",
  "hub-down",
  "reminder",
  "tokens-review",
] as const

export type FixtureScenario = (typeof fixtureScenarios)[number]

export function isFixtureScenario(value: string | null | undefined): value is FixtureScenario {
  return fixtureScenarios.some((s) => s === value)
}

const MOLO_ID = "molo1qx7w9k3t5m2r8vjd0n4e6lqh2yfz9pc3s8ua5"
const DAY = 24 * 60 * 60 * 1000

const notes: AgentNote[] = [
  {
    at: "14:02:11",
    agent: "Claude via MCP",
    device: "Pixel-ish 6.1″",
    note: "Opening Greenleaf Market",
    action: 'app.open id="greenleaf.market"',
  },
  {
    at: "14:02:19",
    agent: "Claude via MCP",
    device: "Pixel-ish 6.1″",
    note: "Found 7 promotions on Offers tab",
    action: 'tap text="Offers" · ui.tree',
  },
  {
    at: "14:02:34",
    agent: "Claude via MCP",
    device: "Pixel-ish 6.1″",
    note: "Activating 'Double points on dairy'",
    action: 'tap text="Activate" near="Double points on dairy"',
  },
  {
    at: "14:03:41",
    agent: "Claude via MCP",
    device: "Pixel-ish 6.1″",
    note: "6 of 7 activated, 1 needs a coupon code",
    action: 'tap text="Activate" ×5 · skipped 1',
  },
  {
    at: "14:03:52",
    agent: "Claude via MCP",
    device: "Pixel-ish 6.1″",
    note: "Opening loyalty card to read the barcode",
    action: 'tap text="Card"',
  },
]

function initialDevices(): Device[] {
  return [
    {
      id: "pixel-ish",
      name: "Pixel-ish 6.1″",
      agentPath: "/d/pixel-ish/agent",
      server: "lab.example.dev",
      image: "Device image 16.2",
      form: "phone",
      mode: "always-on",
      state: "running",
      createdAt: "2026-10-02T09:00:00Z",
      startedAt: "2026-11-10T08:00:00Z",
      screenOff: true,
      economy: false,
      snapshots: [
        { id: "s1", label: "Before update to image 16.2", size: 3_100_000_000, createdAt: "2026-11-09T19:30:00Z" },
        { id: "s2", createdAt: "2026-11-28T03:00:00Z" },
      ],
      streaming: false,
      unread: 2,
      ramGb: 2.4,
      screen: { width: 1080, height: 2280 },
      agent: {
        agent: "Claude via MCP",
        skill: "Greenleaf: activate promos",
        startedAt: "14:02",
        step: 5,
        steps: 6,
        status: "running",
        notes,
      },
    },
    {
      id: "tablet",
      name: "Tablet 11″",
      agentPath: "/d/tablet/agent",
      server: "lab.example.dev",
      image: "Device image 16",
      form: "tablet",
      mode: "on-demand",
      state: "stopped",
      createdAt: "2026-10-04T09:00:00Z",
      screenOff: true,
      economy: false,
      snapshots: [],
      streaming: false,
      unread: 0,
      ramGb: 0,
      idleTimeout: 900,
      screen: { width: 2560, height: 1600 },
      lastUsedAt: "yesterday, 18:42",
    },
  ]
}

const host: HostStats = {
  plan: "Hetzner CAX21",
  arch: "arm64",
  cpu: { used: 2.1, total: 4 },
  ramGb: { used: 3.2, total: 8 },
  diskGb: { free: 61, total: 80 },
  uptimeSeconds: 23 * 86400 + 4 * 3600,
  healthy: true,
  roomForDevices: 2,
}

const skills: Skill[] = [
  {
    id: "greenleaf-activate-promos",
    name: "Greenleaf: activate promos",
    version: 3,
    trigger: "Daily, 08:00",
    author: "Claude via MCP",
    editedAt: "2 days ago",
    file: "greenleaf-activate-promos.js",
    source: `export const meta = {
  name: "Greenleaf: activate promos",
  app: "Greenleaf Market",
  needs: ["screen", "input", "notify"],
  params: { minDiscount: { type: "number", default: 10 } },
};

export default async function run({ device, output, note, params }) {
  await device.open("Greenleaf Market");
  await device.tap({ text: "Offers" });
  const offers = await device.findAll({ id: "offer_card" });
  note(\`Found \${offers.length} promotions on Offers tab\`);
  const done = [];
  for (const offer of offers) {
    if (offer.discount < params.minDiscount) continue;
    await offer.tap({ text: "Activate" });
    done.push(offer.title);
  }
  const summary = \`\${done.length} of \${offers.length} activated\`;
  await output.text(summary);
  await device.tap({ text: "Loyalty card" });
  await output.barcode(await device.readBarcode({ id: "loyalty_card" }));
}`,
    capabilities: [
      { name: "screen", required: true, risky: false },
      { name: "input", required: true, risky: false },
      { name: "notify", required: true, risky: false },
      { name: "location", required: false, risky: true },
      { name: "frida", required: false, risky: true },
    ],
    params: [
      {
        name: "device",
        label: "Device",
        type: "device",
        value: "daily",
        hint: "Always on, Greenleaf Market installed",
      },
      {
        name: "minDiscount",
        label: "Min discount %",
        type: "number",
        value: "10",
        hint: "Skip offers below this discount",
      },
    ],
    lastRun: { at: "Today, 08:00", trigger: "Schedule", status: "ok", tookSeconds: 42, summary: "Last run ok, 42 s" },
    output: {
      title: "6 of 7 activated",
      at: "Today, 08:00",
      items: [
        "Double points on dairy",
        "-25% on seasonal fruit",
        "2 for 1 sourdough loaves",
        "-15% on frozen vegetables, and 2 more",
        "Coffee beans -30% needs a coupon code",
      ],
      barcode: "4 006381 333931",
    },
    runs: [
      { at: "Today, 08:00", trigger: "Schedule", status: "ok", tookSeconds: 42 },
      { at: "Yesterday, 19:12", trigger: "Claude via MCP", status: "ok", tookSeconds: 51 },
      { at: "Yesterday, 08:00", trigger: "Schedule", status: "partial", tookSeconds: 68 },
      { at: "Dec 1, 14:30", trigger: "Dry run", status: "dry", tookSeconds: 37 },
      { at: "Dec 1, 08:00", trigger: "Schedule", status: "failed", tookSeconds: 12 },
    ],
    note: "Dec 1 failed on v2: the Offers tab moved. Claude rewrote the selector in v3.",
  },
  {
    id: "parcelo-track",
    name: "Parcelo: track today's parcels",
    version: 1,
    trigger: "On request",
    author: "Claude via MCP",
    editedAt: "5 days ago",
    file: "parcelo-track.js",
    source: `export const meta = { name: "Parcelo: track today's parcels", app: "Parcelo", needs: ["screen", "input"] };

export default async function run({ device, output }) {
  await device.open("Parcelo");
  const parcels = await device.findAll({ id: "parcel_row" });
  await output.text(\`\${parcels.length} parcels today\`);
}`,
    capabilities: [
      { name: "screen", required: true, risky: false },
      { name: "input", required: true, risky: false },
    ],
    params: [{ name: "device", label: "Device", type: "device", value: "daily", hint: "Parcelo installed" }],
    lastRun: {
      at: "Yesterday, 17:40",
      trigger: "Claude via MCP",
      status: "ok",
      tookSeconds: 18,
      summary: "Last run yesterday",
    },
    runs: [{ at: "Yesterday, 17:40", trigger: "Claude via MCP", status: "ok", tookSeconds: 18 }],
  },
  {
    id: "test-shop-smoke",
    name: "Test Shop: checkout smoke test",
    version: 7,
    trigger: "On new build",
    author: "Claude via MCP",
    editedAt: "today",
    file: "test-shop-smoke.js",
    source: `export const meta = { name: "Test Shop: checkout smoke test", app: "Test Shop", needs: ["screen", "input", "install"] };

export default async function run({ device }) {
  await device.open("Test Shop");
  await device.tap({ text: "Add to basket" });
  await device.tap({ text: "Checkout" });
  await device.waitFor({ text: "Order placed" });
}`,
    capabilities: [
      { name: "screen", required: true, risky: false },
      { name: "input", required: true, risky: false },
      { name: "install", required: true, risky: false },
    ],
    params: [{ name: "device", label: "Device", type: "device", value: "pixel-ish", hint: "Fresh build installed" }],
    lastRun: {
      at: "Today, 11:02",
      trigger: "New build",
      status: "failed",
      tookSeconds: 22,
      summary: "Failed at step 4",
    },
    runs: [
      { at: "Today, 11:02", trigger: "New build", status: "failed", tookSeconds: 22 },
      { at: "Yesterday, 16:20", trigger: "New build", status: "ok", tookSeconds: 31 },
    ],
  },
]

const inbox: InboxItem[] = [
  {
    id: "n1",
    device: "Pixel-ish 6.1″",
    app: "Parcelo",
    title: "Your parcel is out for delivery",
    body: "Courier arrives between 14:00 and 16:00.",
    at: "13:48",
    unread: true,
  },
  {
    id: "n2",
    device: "Pixel-ish 6.1″",
    app: "Greenleaf Market",
    title: "Double points on dairy",
    body: "Your offer is active until Sunday.",
    at: "14:02",
    unread: true,
  },
  {
    id: "n3",
    device: "Daily",
    app: "Chatterly",
    title: "Sam",
    body: "Are we still on for Friday?",
    at: "Yesterday",
    unread: false,
  },
  {
    id: "n4",
    device: "Daily",
    app: "Notewise",
    title: "Reminder",
    body: "Water the plants",
    at: "Yesterday",
    unread: false,
  },
]

const storage: StorageInfo = {
  diskGb: { free: 61, total: 80 },
  reserveGb: 5,
  devices: [
    { id: "pixel-ish", name: "Pixel-ish 6.1″", usedGb: 18.4, totalGb: 32 },
    { id: "tablet", name: "Tablet 11″", usedGb: 9.1, totalGb: 32 },
  ],
  snapshots: [
    {
      id: "s1",
      device: "Pixel-ish 6.1″",
      name: "Before update to image 16.2",
      at: "Nov 28",
      sizeGb: 3.1,
      pinned: true,
      kind: "manual",
    },
    {
      id: "s2",
      device: "Pixel-ish 6.1″",
      name: "Daily",
      at: "Today, 03:00",
      sizeGb: 0.42,
      pinned: false,
      kind: "daily",
    },
    {
      id: "s3",
      device: "Pixel-ish 6.1″",
      name: "Daily",
      at: "Yesterday, 03:00",
      sizeGb: 0.31,
      pinned: false,
      kind: "daily",
    },
    { id: "s4", device: "Tablet 11″", name: "Weekly", at: "Nov 30", sizeGb: 0.68, pinned: false, kind: "weekly" },
  ],
}

const SLOTS = 4
const VERSIONS = ["16", "15", "14"]

function settingsFor(server: ServerInfo, devices: Device[]): Settings {
  return {
    version: server.version,
    database: server.database,
    publicUrl: "https://lab.example.dev",
    mcpUrl: "https://lab.example.dev/mcp",
    devices: {
      slots: { used: devices.filter((d) => d.state !== "stopped" && d.state !== "failed").length, total: SLOTS },
      versions: VERSIONS,
      defaultVersion: VERSIONS[0],
      constrained: true,
      constrainedReason: "3.8 GiB of memory for 2 devices",
    },
  }
}

const unlocked = (
  id: string,
  category: Achievement["category"],
  title: string,
  description: string,
  rarity: number,
  unlockedAt: string,
): Achievement => ({
  id,
  category,
  title,
  description,
  rarity,
  hidden: false,
  unlockedAt,
})

const progress = (
  id: string,
  category: Achievement["category"],
  title: string,
  description: string,
  rarity: number,
  label: string,
  current: number,
  target: number,
): Achievement => ({ id, category, title, description, rarity, hidden: false, progress: { label, current, target } })

const hidden = (id: string, description: string, rarity: number): Achievement => ({
  id,
  category: "hidden",
  title: "???",
  description,
  rarity,
  hidden: true,
})

const achievementItems: Achievement[] = [
  unlocked("first-drop", "getting-started", "First drop", "Created your own Molo server.", 96.1, "2 Oct 2026"),
  unlocked("two-of-a-kind", "devices", "Two of a kind", "Ran two devices at the same time.", 41.2, "4 Oct 2026"),
  progress(
    "never-sleeps",
    "uptime",
    "Never sleeps",
    "Kept one device online for 30 days in a row.",
    12.4,
    "Days online",
    23,
    30,
  ),
  progress(
    "night-owl",
    "uptime",
    "Night owl",
    "A device stayed online through 30 nights, 2 to 5 a.m.",
    8.9,
    "Nights online",
    7,
    30,
  ),
  progress(
    "thousand-pings",
    "notifications",
    "Thousand pings",
    "Forwarded 1,000 notifications to your phone.",
    22.6,
    "Notifications",
    812,
    1000,
  ),
  unlocked(
    "inbox-zero",
    "notifications",
    "Inbox zero hero",
    "Cleared 100 notifications and left nothing unread.",
    18.7,
    "19 Nov 2026",
  ),
  unlocked("robot-friend", "agents", "Robot friend", "An agent finished 10 tasks on your devices.", 9.3, "28 Nov 2026"),
  progress(
    "skill-crafter",
    "agents",
    "Skill crafter",
    "An agent wrote 5 skills of its own.",
    4.7,
    "Skills written",
    3,
    5,
  ),
  unlocked("hello-mcp", "developer", "Hello, MCP", "Connected your first MCP client.", 31.5, "12 Oct 2026"),
  unlocked("time-traveller", "snapshots", "Time traveller", "Restored a device from a snapshot.", 6.8, "25 Nov 2026"),
  progress(
    "pinned-memories",
    "snapshots",
    "Pinned memories",
    "Pinned 3 snapshots so they never expire.",
    11.2,
    "Pinned snapshots",
    1,
    3,
  ),
  unlocked("early-bird", "community", "Early bird", "Started a server in Molo's first year.", 14.0, "2 Oct 2026"),
  unlocked(
    "glass-of-milk",
    "community",
    "Glass of milk",
    "Supported Molo once. We noticed, and we are beaming.",
    2.1,
    "2 Dec 2026",
  ),
  progress(
    "dairy-3",
    "community",
    "Dairy subscription · 3 months",
    "Supported Molo monthly for 3 months.",
    0.9,
    "Months",
    1,
    3,
  ),
  hidden("h1", "Hidden achievement. Something unusual has to happen first.", 0.4),
  hidden("h2", "Hidden achievement. Some say it involves a very long night.", 1.8),
  hidden("h3", "Hidden achievement. Not even the agent knows.", 0.2),
  hidden("h4", "Hidden achievement. It rewards patience.", 3.6),
]

function achievementsFor(state: AchievementsView["state"]): AchievementsView {
  return {
    state,
    id: state === "on" ? MOLO_ID : undefined,
    total: 146,
    unlocked: 23,
    lastSyncedAt: "4 min ago",
    servers: 2,
    thisWeek: 3,
    rarest: { title: "Glass of milk", rarity: 2.1 },
    closest: { title: "Thousand pings", left: "188 notifications to go" },
    moloSays: "7 more days and Pixel-ish 6.1″ officially never sleeps. Neither do I.",
    categories: [
      { id: "all", label: "All", count: 146 },
      { id: "getting-started", label: "Getting started", count: 8 },
      { id: "devices", label: "Devices", count: 21 },
      { id: "uptime", label: "Uptime", count: 18 },
      { id: "notifications", label: "Notifications", count: 17 },
      { id: "agents", label: "Agents & skills", count: 24 },
      { id: "snapshots", label: "Snapshots", count: 12 },
      { id: "developer", label: "Developer", count: 19 },
      { id: "community", label: "Community", count: 9 },
      { id: "hidden", label: "Hidden", count: 18 },
    ],
    recent: [
      {
        ...unlocked(
          "glass-of-milk",
          "community",
          "Glass of milk",
          "Supported Molo once. Everything stays free; this one is just a very warm thank you.",
          2.1,
          "1 day ago",
        ),
      },
      unlocked(
        "robot-friend",
        "agents",
        "Robot friend",
        "Claude via MCP finished its tenth task. Last one: Greenleaf: activate promos.",
        9.3,
        "5 days ago",
      ),
      unlocked(
        "time-traveller",
        "snapshots",
        "Time traveller",
        "Rolled Pixel-ish 6.1″ back to “Before update to image 16.2”.",
        6.8,
        "8 days ago",
      ),
    ],
    items: achievementItems,
  }
}

const lastBatch = {
  v: 1,
  instance: "in_5kq2w8c9x3m1t7ba",
  seq: 412,
  server: { version: "0.9.4", catalog: 3 },
  days: [
    {
      date: "2026-12-02",
      online: true,
      counters: { "devices.created": 1, "screen.sessions": 4, "notifications.forwarded": 212 },
      gauges: { "devices.count": 3, "uptime.longest_device_days": 41 },
    },
  ],
}

const secondsAgo = (s: number) => new Date(Date.now() - s * 1000).toISOString()

function fixtureActivity(device: string): ActivityEvent[] {
  const agent = { kind: "agent" as const, name: "Claude via MCP", token: "t1" }
  const at = (s: number) => secondsAgo(60 - s)
  const task = "Activate this week's promotions"
  return [
    {
      id: 1,
      at: at(0),
      device,
      actor: agent,
      type: "call",
      tool: "molo_do",
      status: "running",
      task,
      note: "Opening Greenleaf Market",
    },
    {
      id: 2,
      at: at(2),
      device,
      actor: agent,
      type: "step",
      status: "ok",
      task,
      step: { index: 1, kind: "launch", selector: "greenleaf.market" },
    },
    {
      id: 3,
      at: at(9),
      device,
      actor: agent,
      type: "step",
      status: "ok",
      task,
      note: "Offers tab",
      step: { index: 2, kind: "tap", selector: "text=Offers", at: [540, 2210] },
    },
    {
      id: 4,
      at: at(15),
      device,
      actor: agent,
      type: "step",
      status: "ok",
      task,
      note: "Activating the milk discount",
      step: { index: 3, kind: "tap", selector: "text~=Milk >> role=button", at: [880, 1270] },
    },
  ]
}

const fixtureApps: DeviceApp[] = [
  { package: "dev.example.chatterly", versionCode: 5120 },
  { package: "dev.example.greenleaf", versionCode: 731 },
  { package: "dev.example.notewise", versionCode: 88 },
  { package: "dev.example.parcelo", versionCode: 2044 },
]

const delay = (ms = 120) => new Promise<void>((resolve) => setTimeout(resolve, ms))

const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((c) => b.includes(c))

function presetOf(caps: McpToken["capabilities"]): McpToken["preset"] {
  const match = tokenOptions.presets.find((p) => sameSet(p.capabilities, caps))
  return match ? match.name : "custom"
}

const PHRASE = "maple orbit candle river pocket silent amber fossil cradle velvet harbor tunnel"

export function createFixtureApi(scenario: FixtureScenario = "default"): MoloApi {
  let auth: AuthStatus = {
    setupRequired: scenario === "first-run",
    signedIn: scenario !== "signed-out" && scenario !== "first-run",
    passwordSet: scenario !== "first-run",
    passkeys: scenario !== "first-run",
  }
  let passkeys: Passkey[] =
    scenario === "first-run"
      ? []
      : [
          {
            id: "k1",
            name: "iCloud Keychain",
            createdAt: "2026-10-02T09:00:00Z",
            lastUsedAt: new Date().toISOString(),
            synced: true,
          },
          {
            id: "k2",
            name: "YubiKey 5C",
            createdAt: "2026-10-02T09:05:00Z",
            lastUsedAt: "2026-11-28T18:00:00Z",
            synced: false,
          },
        ]
  const devices = scenario === "first-run" ? [] : initialDevices()
  let tokens: McpToken[] = [
    {
      id: "t1",
      name: "Claude Desktop",
      preset: "assistant",
      capabilities: [
        "screen",
        "input",
        "studio.read",
        "studio.write",
        "skills.run",
        "wallet",
        "notify",
        "traffic",
        "web",
        "ai",
      ],
      devices: [],
      hint: "mo_7f3a…c21e",
      createdAt: "2026-11-20T09:00:00Z",
      lastUsedAt: new Date().toISOString(),
      kind: "static",
    },
    {
      id: "t2",
      name: "CI · read-only checks",
      preset: "viewer",
      capabilities: ["screen", "studio.read"],
      devices: [],
      hint: "mo_19b0…4d7a",
      createdAt: "2026-11-28T09:00:00Z",
      kind: "static",
    },
    {
      id: "t4",
      name: "Claude",
      preset: "viewer",
      capabilities: ["screen"],
      hint: "OAuth",
      createdAt: "2026-12-01T09:00:00Z",
      kind: "oauth",
      client: "mc_fixture",
      devices: devices.slice(0, 1).map((d) => d.id),
    },
    {
      id: "t3",
      name: "Nightly cron agent",
      preset: "automation",
      capabilities: ["screen", "studio.read", "skills.run", "notify"],
      devices: ["pixel-ish"],
      hint: "mo_a4c2…90fe",
      createdAt: "2026-12-01T09:00:00Z",
      expiresAt: "2027-03-01T09:00:00Z",
      kind: "static",
    },
    {
      id: "t5",
      name: "Built-in agent · Check Greenleaf offers",
      preset: "custom",
      capabilities: ["screen", "input", "studio.read", "notify"],
      devices: ["pixel-ish"],
      hint: "builtin",
      createdAt: new Date().toISOString(),
      lastUsedAt: new Date().toISOString(),
      kind: "builtin",
      task: "at_7d1c2e90a4b3",
    },
  ]
  let variables: Variable[] = [
    { name: "CITY", kind: "var", value: "Riga", updatedAt: "2026-11-30T09:00:00Z" },
    { name: "STORE_ID", kind: "var", value: "greenleaf-0142", updatedAt: "2026-11-30T09:01:00Z" },
    { name: "GM_PHONE", kind: "secret", script: "gm-login", updatedAt: "2026-12-01T18:20:00Z" },
    {
      name: "GM_ACCOUNT",
      kind: "login",
      updatedAt: "2026-12-02T08:00:00Z",
      login: {
        title: "GastroMarket",
        username: "me@example.dev",
        apps: ["com.example.gastromarket"],
        sites: ["https://gm.example.dev"],
        hasTotp: true,
        hasNotes: false,
      },
    },
  ]
  const logins = new Map<string, LoginEntry>([
    [
      "/GM_ACCOUNT",
      {
        title: "GastroMarket",
        username: "me@example.dev",
        password: "correct-horse-battery",
        totp: "JBSWY3DPEHPK3PXP",
        apps: ["com.example.gastromarket"],
        sites: ["https://gm.example.dev"],
      },
    ],
  ])
  let requests: VariableRequest[] = [
    {
      id: "vr_1",
      name: "SHOP_ACCOUNT",
      kind: "login",
      why: "Sign in to the shop app to collect the weekly coupons",
      apps: ["com.example.shop"],
      sites: [],
      requestedBy: "Claude assistant",
      createdAt: "2026-12-04T09:00:00Z",
    },
  ]
  const fulfil = (name: string, script?: string) => {
    requests = requests.filter((r) => !(r.name === name && (r.script ?? "") === (script ?? "")))
  }
  const loginOf = (name: string, script?: string) => {
    const l = logins.get(variableKey({ name, script }))
    if (!l) throw new ApiError(404, "variables: not found")
    return l
  }
  let tokensReview: string | null = scenario === "tokens-review" ? new Date().toISOString() : null
  const control = new Map<string, AgentControl>()
  const controlOf = (id: string): AgentControl =>
    control.get(id) ?? {
      state: "running",
      lease: {
        holder: { kind: "mcp", id: "t1", name: "Claude via MCP", priority: 50 },
        active: true,
        since: new Date().toISOString(),
        queue: [
          {
            kind: "run",
            id: "r_promos",
            name: "Greenleaf: activate promos · owner",
            priority: 40,
            since: new Date().toISOString(),
          },
        ],
        paused: false,
        stopped: false,
      },
    }
  const apps = new Map<string, DeviceApp[]>()
  const appsOf = (id: string) => {
    if (!apps.has(id)) apps.set(id, structuredClone(fixtureApps))
    return apps.get(id) ?? []
  }
  if (scenario === "reminder") for (const d of devices) d.agent = undefined
  const off = scenario === "integrations-off"
  let integrations: Integrations = {
    enabled: !off,
    locked: off,
    achievements: !off && scenario !== "achievements-paused",
    relay: !off,
    updateCheck: !off,
  }
  let identity: IdentityStatus = off
    ? { mode: "off", locked: false }
    : scenario === "env-identity"
      ? { mode: "env", locked: true, id: MOLO_ID, short: shortId(MOLO_ID) }
      : scenario === "memory"
        ? { mode: "none", locked: false }
        : { mode: "stored", locked: false, id: MOLO_ID, short: shortId(MOLO_ID) }
  const server: ServerInfo = {
    name: "lab.example.dev",
    version: "0.9.4",
    database: scenario === "memory" ? "memory" : "sqlite",
    integrations: off ? "off" : "on",
  }
  const now = Date.now()
  const reminder: ReminderInputs = {
    now,
    firstRunAt: now - 62 * DAY,
    support: scenario === "supporter" ? { oneTimeAt: now - 10 * DAY, subscription: "active" } : { subscription: null },
    milestones: [{ variant: 4, at: now - DAY }],
    memory: emptyMemory,
  }

  const find = (id: string) => {
    const d = devices.find((x) => x.id === id)
    if (!d) throw new ApiError(404, `device ${id} not found`)
    return d
  }
  const signedIn = () => {
    if (!auth.signedIn) throw new ApiError(401, "Sign in first")
  }
  const asleepFor = (id: string, sleep: boolean) => {
    signedIn()
    const d = find(id)
    if (d.state !== "stopped") {
      if (!sleep)
        throw new ApiError(409, `devices: the device is busy: the device is ${d.state}; put it to sleep first`)
      d.state = "stopped"
      d.ramGb = 0
      d.agent = undefined
    }
    return d
  }

  return {
    ...createFixtureTasks(),
    ...createFixtureWidgets(),
    ...createFixtureAgents(),
    ...createFixtureTraffic(),
    ...createFixtureAI(),
    ...createFixtureBuiltinAgent(),
    ...createFixtureSafety(),
    ...createFixturePush(scenario !== "memory"),
    ...createFixtureLauncher(
      (id) => find(id).state === "running",
      (id) => appsOf(id).map((a) => a.package),
    ),
    async auth() {
      await delay(40)
      return auth
    },
    async me(): Promise<Me> {
      await delay()
      signedIn()
      const t = new Date()
      return {
        authTime: t.toISOString(),
        recentUntil: new Date(t.getTime() + 5 * 60 * 1000).toISOString(),
        expires: new Date(t.getTime() + 30 * DAY).toISOString(),
        passwordSet: auth.passwordSet,
        passkeys,
        tokensReview: tokensReview ?? undefined,
      }
    },
    async signInPassword(password) {
      await delay()
      if (password.length === 0) throw new ApiError(401, "Wrong password")
      auth = { ...auth, signedIn: true }
    },
    async passkeySignInOptions() {
      await delay()
      return { challenge: "Zml4dHVyZS1jaGFsbGVuZ2U", rpId: location.hostname, userVerification: "preferred" }
    },
    async signInPasskey() {
      await delay()
      auth = { ...auth, signedIn: true }
    },
    async signOut() {
      await delay()
      auth = { ...auth, signedIn: false }
    },
    async setup({ password }) {
      await delay()
      if (password.length < 12) throw new ApiError(422, "Use at least 12 characters")
      auth = { ...auth, setupRequired: false, signedIn: true, passwordSet: true }
    },
    async passkeyRegisterOptions() {
      await delay()
      return {
        challenge: "Zml4dHVyZS1jaGFsbGVuZ2U",
        rp: { name: "molo", id: location.hostname },
        user: { id: "b3duZXI", name: "owner", displayName: "Owner" },
        pubKeyCredParams: [
          { type: "public-key", alg: -7 },
          { type: "public-key", alg: -257 },
        ],
        authenticatorSelection: { residentKey: "required", userVerification: "preferred" },
      }
    },
    async registerPasskey(name) {
      await delay()
      passkeys = [
        ...passkeys,
        { id: `k${passkeys.length + 1}`, name: name || "Passkey", createdAt: new Date().toISOString(), synced: true },
      ]
      auth = { ...auth, setupRequired: false, signedIn: true, passkeys: true }
    },
    async deletePasskey(id) {
      await delay()
      signedIn()
      passkeys = passkeys.filter((k) => k.id !== id)
      auth = { ...auth, passkeys: passkeys.length > 0 }
    },
    async setPassword(password) {
      await delay()
      signedIn()
      if (password.length < 12) throw new ApiError(422, "Use at least 12 characters")
      auth = { ...auth, passwordSet: true }
    },
    async server() {
      await delay(40)
      return server
    },
    async devices() {
      await delay()
      return structuredClone(devices)
    },
    async device(id) {
      await delay()
      return structuredClone(find(id))
    },
    async createDevice(spec) {
      await delay(300)
      signedIn()
      const name = spec.name.trim()
      if (!name || name.length > 64) throw new ApiError(422, "A name has 1 to 64 characters.")
      const mode = spec.mode ?? "always-on"
      if (mode === "always-on" && settingsFor(server, devices).devices?.slots.used === SLOTS) {
        throw new ApiError(409, noSlotMessage())
      }
      const id = Math.random().toString(16).slice(2, 14).padEnd(12, "0")
      const d: Device = {
        id,
        name,
        mode,
        state: mode === "always-on" ? "running" : "stopped",
        android: spec.android || VERSIONS[0],
        ...(mode === "on-demand" ? { idleTimeout: 900 } : {}),
        agentPath: `/d/${id}/agent`,
        createdAt: new Date().toISOString(),
        screenOff: true,
        economy: spec.economy ?? true,
        snapshots: [],
      }
      devices.push(d)
      return structuredClone(d)
    },
    async updateDevice(id, patch) {
      await delay()
      const d = find(id)
      if (patch.name !== undefined) {
        if (!patch.name.trim()) throw new ApiError(422, "A name has 1 to 64 characters.")
        d.name = patch.name.trim()
      }
      if (patch.idleTimeout !== undefined) {
        if (d.mode !== "on-demand") throw new ApiError(422, "Only on-demand devices sleep when idle.")
        d.idleTimeout = patch.idleTimeout
      }
      if (patch.screenOff !== undefined) d.screenOff = patch.screenOff
      return structuredClone(d)
    },
    async deleteDevice(id) {
      await delay()
      find(id)
      devices.splice(
        devices.findIndex((d) => d.id === id),
        1,
      )
    },
    async createSnapshot(id, label, sleep) {
      await delay(600)
      const d = asleepFor(id, sleep)
      const s: DeviceSnapshot = { id: `s${Date.now().toString(36)}`, createdAt: new Date().toISOString() }
      if (label.trim()) s.label = label.trim()
      d.snapshots.push(s)
      return structuredClone(s)
    },
    async restoreSnapshot(id, snapshotId, sleep) {
      await delay(600)
      signedIn()
      const d = asleepFor(id, sleep)
      if (!d.snapshots.some((s) => s.id === snapshotId)) throw new ApiError(404, "devices: no such device")
      return structuredClone(d)
    },
    async deleteSnapshot(id, snapshotId) {
      await delay()
      signedIn()
      const d = find(id)
      if (!d.snapshots.some((s) => s.id === snapshotId)) throw new ApiError(404, "devices: no such device")
      d.snapshots = d.snapshots.filter((s) => s.id !== snapshotId)
    },
    async checkSnapshotExport(id, snapshotId) {
      await delay()
      signedIn()
      if (!find(id).snapshots.some((s) => s.id === snapshotId)) throw new ApiError(404, "devices: no such device")
    },
    snapshotExportUrl: (id, snapshotId) => `#export-${id}-${snapshotId}`,
    async importSnapshot(id, file, label, onProgress) {
      signedIn()
      const d = find(id)
      for (const f of [0.25, 0.5, 0.75, 1]) {
        await delay(150)
        onProgress?.(f)
      }
      if (file.size === 0) throw new ApiError(422, "This isn't a snapshot archive downloaded from Molo or holtdroid.")
      const s: DeviceSnapshot = {
        id: `s${Date.now().toString(36)}`,
        createdAt: new Date().toISOString(),
        size: file.size,
      }
      if (label.trim()) s.label = label.trim()
      d.snapshots.push(s)
      return structuredClone(s)
    },
    async power(id, action) {
      await delay(300)
      const d = find(id)
      if (action === "wake" && d.state !== "running" && settingsFor(server, devices).devices?.slots.used === SLOTS) {
        throw new ApiError(409, noSlotMessage())
      }
      d.state = action === "wake" ? "running" : "stopped"
      d.ramGb = action === "wake" ? 2.1 : 0
      if (action === "sleep") d.agent = undefined
      return structuredClone(d)
    },
    async apps(id) {
      await delay()
      if (find(id).state !== "running")
        throw new ApiError(409, "the device is still starting; try again in a few seconds")
      return structuredClone(appsOf(id))
    },
    async appAction(id, pkg, action) {
      await delay(200)
      const list = appsOf(id)
      if (!list.some((a) => a.package === pkg))
        throw new ApiError(422, `${pkg} is not installed or has no launcher activity`)
      if (action === "uninstall")
        apps.set(
          id,
          list.filter((a) => a.package !== pkg),
        )
    },
    async installApp(id, file, onProgress) {
      find(id)
      for (const f of [0.2, 0.45, 0.7, 0.9, 1]) {
        await delay(150)
        onProgress?.(f)
      }
      await delay(600)
      if (file.size === 0) throw new ApiError(422, "invalid: the upload is empty")
      const installed = { package: "dev.example.testshop", label: "Test Shop", versionName: "0.9.3", versionCode: 93 }
      apps.set(id, [
        ...appsOf(id).filter((a) => a.package !== installed.package),
        { package: installed.package, versionCode: installed.versionCode },
      ])
      return installed
    },
    async mcpTokens() {
      await delay()
      return structuredClone(tokens)
    },
    async createMcpToken({ name, preset, capabilities, devices: allowed, expiresInDays }) {
      await delay()
      if (!name.trim()) throw new ApiError(422, "a name has 1 to 64 characters")
      const chosen = preset && preset !== "custom" ? tokenOptions.presets.find((p) => p.name === preset) : undefined
      const caps = capabilities ?? chosen?.capabilities ?? tokenOptions.presets[0]?.capabilities ?? []
      if (caps.length === 0) throw new ApiError(422, "tokens: invalid: a token needs at least one capability")
      const days = expiresInDays ?? chosen?.expiresInDays ?? 0
      const secret = `mo_fixture${Math.random().toString(36).slice(2)}secret`
      const token: McpToken = {
        id: `t${tokens.length + 1}`,
        name: name.trim(),
        preset: presetOf(caps),
        capabilities: caps,
        devices: allowed ?? [],
        hint: `${secret.slice(0, 7)}…${secret.slice(-4)}`,
        createdAt: new Date().toISOString(),
        ...(days > 0 ? { expiresAt: new Date(Date.now() + days * 86_400_000).toISOString() } : {}),
        kind: "static",
      }
      tokens = [...tokens, token]
      return { token, secret }
    },
    async setMcpTokenAccess(id, access) {
      await delay()
      const t = tokens.find((x) => x.id === id)
      if (!t) throw new ApiError(404, "tokens: no such token")
      if (access.capabilities.length === 0)
        throw new ApiError(422, "tokens: invalid: a token needs at least one capability")
      const granted = tokenOptions.presets.find((p) => p.name === t.preset)?.capabilities ?? []
      if (t.kind === "oauth" && access.capabilities.some((c) => !granted.includes(c)))
        throw new ApiError(422, `tokens: invalid: a connector keeps to the ${t.preset} preset`)
      const next: McpToken = {
        ...t,
        capabilities: access.capabilities,
        preset: t.kind === "oauth" ? t.preset : presetOf(access.capabilities),
        devices: access.devices,
      }
      tokens = tokens.map((x) => (x.id === id ? next : x))
      return structuredClone(next)
    },
    async revokeMcpToken(id) {
      await delay()
      tokens = tokens.filter((t) => t.id !== id)
    },
    async revokeAllMcpTokens() {
      await delay()
      const n = tokens.length
      tokens = []
      tokensReview = null
      return n
    },
    async dismissMcpTokensReview() {
      await delay()
      tokensReview = null
    },
    async oauthRequest(params) {
      await delay()
      if (!params.client_id)
        throw new ApiError(400, "unknown client: add the connector again so that it registers anew")
      const assistant = ["screen", "input", "studio.read", "studio.write", "skills.run", "wallet", "notify"]
      return {
        clientId: params.client_id,
        client: "Claude",
        redirectHost: new URL(params.redirect_uri || "https://claude.ai/api/mcp/auth_callback").hostname,
        loopback: false,
        requested: (params.scope ?? "").split(" ").filter((c) => assistant.includes(c)),
        presets: { assistant, viewer: ["screen", "studio.read"] },
      }
    },
    async decideOAuth(decision) {
      await delay()
      const back = new URL(decision.request.redirect_uri || "https://claude.ai/api/mcp/auth_callback")
      if (decision.approve) back.searchParams.set("code", "fixture")
      else back.searchParams.set("error", "access_denied")
      if (decision.request.state) back.searchParams.set("state", decision.request.state)
      return back.toString()
    },
    async variables() {
      await delay()
      return structuredClone(variables)
    },
    async putVariable(input) {
      await delay()
      const problem = variableProblem(input)
      if (problem) throw new ApiError(422, problem)
      const v: Variable = {
        name: input.name,
        kind: input.kind,
        ...(input.script ? { script: input.script } : {}),
        ...(input.kind === "var" ? { value: input.value } : {}),
        updatedAt: new Date().toISOString(),
      }
      variables = [...variables.filter((x) => variableKey(x) !== variableKey(v)), v]
      fulfil(input.name, input.script)
      return structuredClone(v)
    },
    async putLogin({ name, script, title, username, password, totp, notes: loginNotes, apps: pkgs, sites }) {
      await delay()
      const key = variableKey({ name, script })
      const old = logins.get(key)
      const problem = loginProblem({ name, title, password: password ?? "", isNew: !old, script })
      if (problem) throw new ApiError(422, problem)
      const entry: LoginEntry = {
        title: title.trim(),
        username,
        password: password || old?.password || "",
        totp: totp ?? old?.totp,
        notes: loginNotes ?? old?.notes,
        apps: pkgs ?? [],
        sites: sites ?? [],
      }
      logins.set(key, entry)
      const v: Variable = {
        name,
        kind: "login",
        ...(script ? { script } : {}),
        updatedAt: new Date().toISOString(),
        login: {
          title: entry.title,
          username: entry.username,
          apps: entry.apps ?? [],
          sites: entry.sites ?? [],
          hasTotp: !!entry.totp,
          hasNotes: !!entry.notes,
        },
      }
      variables = [...variables.filter((x) => variableKey(x) !== key), v]
      fulfil(name, script)
      return structuredClone(v)
    },
    async revealLogin(name, script) {
      await delay()
      return structuredClone(loginOf(name, script))
    },
    async loginCode(name, script) {
      await delay()
      if (!loginOf(name, script).totp) throw new ApiError(404, "variables: no TOTP")
      const step = Math.floor(Date.now() / 30000)
      return {
        code: String((step * 7919) % 1000000).padStart(6, "0"),
        validUntil: new Date((step + 1) * 30000).toISOString(),
      }
    },
    async importLogins(csv) {
      await delay()
      const [header = "", ...rows] = csv.split(/\r?\n/).filter((l) => l.trim() !== "")
      const cols = header.toLowerCase().split(",")
      const at = (row: string[], ...names: string[]) => {
        const i = cols.findIndex((c) => names.includes(c.trim()))
        return i >= 0 ? (row[i] ?? "").trim() : ""
      }
      if (!cols.some((c) => c.includes("password"))) throw new ApiError(422, "variables: invalid: no password column")
      const imported: string[] = []
      const skipped: { line: number; reason: string }[] = []
      rows.forEach((line, i) => {
        const row = line.split(",")
        const password = at(row, "password", "login_password")
        if (password.length < 4) {
          skipped.push({ line: i + 2, reason: "no password" })
          return
        }
        const title = at(row, "name", "title") || "Login"
        let name = nameFromTitle(title)
        for (let n = 2; variables.some((v) => !v.script && v.name === name); n++) name = `${nameFromTitle(title)}_${n}`
        const sites = splitList(at(row, "url", "login_uri"))
        logins.set(variableKey({ name }), { title, username: at(row, "username", "login_username"), password, sites })
        variables = [
          ...variables,
          {
            name,
            kind: "login",
            updatedAt: new Date().toISOString(),
            login: { title, apps: [], sites, hasTotp: false, hasNotes: false },
          },
        ]
        imported.push(name)
      })
      const format = cols.includes("login_password") ? "bitwarden" : cols.includes("title") ? "1password" : "chrome"
      return { format, imported, skipped }
    },
    async variableRequests() {
      await delay()
      return structuredClone(requests)
    },
    async dismissVariableRequest(id) {
      await delay()
      if (!requests.some((r) => r.id === id)) throw new ApiError(404, "variables: not found")
      requests = requests.filter((r) => r.id !== id)
    },
    async deleteVariable(name, script) {
      await delay()
      const key = variableKey({ name, script })
      if (!variables.some((x) => variableKey(x) === key)) throw new ApiError(404, "variables: not found")
      variables = variables.filter((x) => variableKey(x) !== key)
      logins.delete(key)
    },
    async agentControl(id) {
      await delay(40)
      return controlOf(id)
    },
    async setAgentControl(id, action) {
      await delay(40)
      const cur = structuredClone(controlOf(id))
      const lease = cur.lease
      if (action === "pause") lease.paused = true
      if (action === "resume") lease.paused = lease.stopped = false
      if (action === "stop") {
        lease.stopped = true
        lease.queue = []
        if (lease.holder?.kind !== "owner") lease.holder = undefined
      }
      if (action === "takeover") {
        lease.holder = { kind: "owner", id: "owner", name: "owner", priority: 100 }
        lease.active = true
        lease.expiresAt = undefined
      }
      if (action === "release" && lease.holder?.kind === "owner") lease.holder = undefined
      cur.state = lease.stopped ? "stopped" : lease.paused ? "paused" : "running"
      control.set(id, cur)
      return cur
    },
    watchActivity(id, onEvent) {
      const events = scenario === "reminder" ? [] : fixtureActivity(id)
      const timers = events.map((e, i) => setTimeout(() => onEvent(e), 150 * (i + 1)))
      return () => timers.forEach(clearTimeout)
    },
    async integrations() {
      await delay()
      return integrations
    },
    async updateIntegrations(patch) {
      await delay()
      if (!integrations.enabled) throw new ApiError(409, "Integrations are off")
      integrations = { ...integrations, achievements: patch.achievements }
      return integrations
    },
    async identity() {
      await delay()
      return identity
    },
    async revealPhrase() {
      await delay()
      if (identity.mode !== "stored") throw new ApiError(409, "The phrase isn't stored on this server")
      return PHRASE.split(" ")
    },
    async adoptIdentity(phrase, merge) {
      await delay()
      if (identity.locked) throw new ApiError(409, "Set by environment")
      if (phrase.trim().split(/\s+/).length !== 12) throw new ApiError(422, "A recovery phrase has 12 words")
      const next = "molo1zk3v8t2w5n9r4xq6m0dlc8e7j4pyh2s6f7hq2"
      const merged = merge ? identity.id : undefined
      identity = { ...identity, mode: "stored", id: next, short: shortId(next) }
      return { ...identity, merged }
    },
    async generateIdentity() {
      await delay()
      return {
        phrase: PHRASE,
        id: MOLO_ID,
        env: `MOLO_IDENTITY="${PHRASE}"`,
      }
    },
    async host(): Promise<HostStats> {
      await delay()
      return host
    },
    async activity() {
      await delay()
      return notes.toReversed()
    },
    async skills() {
      await delay()
      return skills
    },
    async inbox() {
      await delay()
      return inbox
    },
    async storage() {
      await delay()
      return storage
    },
    async settings(): Promise<Settings> {
      await delay()
      signedIn()
      return settingsFor(server, devices)
    },
    async achievements() {
      await delay()
      if (!integrations.enabled) return achievementsFor("off")
      if (!integrations.achievements) return achievementsFor("paused")
      if (identity.mode === "none") return achievementsFor("needs-persistence")
      return achievementsFor("on")
    },
    async syncAchievements() {
      return this.achievements()
    },
    async lastBatch() {
      await delay()
      if (!integrations.enabled || !integrations.achievements) return {}
      return { sentAt: new Date(Date.now() - 4 * 60 * 1000).toISOString(), batch: JSON.stringify(lastBatch) }
    },
    async support(): Promise<SupportView> {
      await delay()
      const common = {
        siteUrl: "https://molo.example.dev/support",
        link: "https://molo.example.dev/support",
        sponsorsUrl: "https://github.com/sponsors/molo-example",
        tips: [3, 5, 15],
        monthly: [3, 5, 10],
      }
      if (!integrations.enabled) return { ...common, mode: "abstract", reason: "integrations-off" }
      if (!integrations.achievements) return { ...common, mode: "abstract", reason: "achievements-paused" }
      if (scenario === "hub-down") return { ...common, mode: "abstract", reason: "hub-unreachable" }
      return {
        ...common,
        mode: "full",
        id: identity.id,
        link: supportLink({ siteUrl: common.siteUrl, id: identity.id }),
        status:
          scenario === "supporter"
            ? { oneTimeAt: "3 Dec 2026", subscription: "active", months: 7 }
            : { subscription: null, months: 0 },
      }
    },
    async reminder() {
      await delay(40)
      return { ...reminder, now: Date.now() }
    },
    async reminderAction(action, variant) {
      await delay(40)
      reminder.memory = remember(reminder.memory, action, Date.now(), variant as VariantId | undefined)
      if (action === "shown" && variant !== undefined) {
        reminder.milestones = reminder.milestones.filter((m) => m.variant !== variant)
      }
    },
  }
}
