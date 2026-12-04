import type { McpCapability, McpPreset, McpToken, McpTokenOptions } from "@/api/types"

export const capabilityInfo: Record<McpCapability, { label: string; hint: string }> = {
  screen: { label: "See screens", hint: "screenshots, the element tree, codes, installed apps" },
  input: { label: "Act", hint: "tap, type, swipe and open apps" },
  "studio.read": { label: "Read the studio", hint: "tasks, scripts, history, variable names, widgets" },
  "studio.write": { label: "Write the studio", hint: "save scripts, widgets and tasks; propose schedules" },
  "skills.run": { label: "Run scripts", hint: "start saved scripts on a device" },
  wallet: { label: "Wallet", hint: "create and update wallet cards" },
  notify: { label: "Notify", hint: "send messages to your Agents inbox" },
  traffic: {
    label: "Read traffic",
    hint: "the apps' HTTP(S) requests and bodies where the device's traffic mode allows",
  },
  web: { label: "Web pages", hint: "read and act in debuggable WebViews and Chrome: DOM, console, requests" },
  "web.eval": { label: "Run page JavaScript", hint: "run any JavaScript inside those pages" },
  ai: { label: "AI in scripts", hint: "scripts it saves may call ai.* on your providers, within your budgets" },
  agent: { label: "Built-in agent", hint: "scripts it saves may give tasks to the built-in agent, within its budgets" },
}

export const presetInfo: Record<McpPreset, { label: string; hint: string }> = {
  assistant: { label: "Assistant", hint: "sees screens and web pages and acts" },
  automation: { label: "Automation", hint: "for cloud and cron agents: looks, runs scripts, notifies" },
  viewer: { label: "Viewer", hint: "sees screens only" },
  custom: { label: "Custom", hint: "the capabilities you pick" },
}

export const expiryChoices = [
  { days: 0, label: "Never" },
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
  { days: 365, label: "1 year" },
]

const sameSet = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((x) => b.includes(x))

export function presetFor(caps: McpCapability[], options: McpTokenOptions): McpPreset {
  const match = options.presets.find((p) => sameSet(p.capabilities, caps))
  return match ? match.name : "custom"
}

export function toggle<T>(list: T[], item: T, on: boolean): T[] {
  const without = list.filter((x) => x !== item)
  return on ? [...without, item] : without
}

export function ordered(caps: McpCapability[], options: McpTokenOptions): McpCapability[] {
  return options.capabilities.filter((c) => caps.includes(c))
}

export function deviceScope(token: McpToken, names: Record<string, string>): string {
  if (token.devices.length === 0) return "Every device"
  return token.devices.map((id) => names[id] ?? id).join(", ")
}

export function expiryNote(token: McpToken, now = Date.now()): string | undefined {
  if (!token.expiresAt) return undefined
  const left = new Date(token.expiresAt).getTime() - now
  if (left <= 0) return "Expired"
  const days = Math.ceil(left / 86_400_000)
  return days === 1 ? "Expires in 1 day" : `Expires in ${days} days`
}

export function grantOptions(token: McpToken, options: McpTokenOptions): McpTokenOptions {
  if (token.kind !== "oauth") return options
  const preset = options.presets.filter((p) => p.name === token.preset)
  const allowed = preset[0]?.capabilities ?? []
  return { capabilities: options.capabilities.filter((c) => allowed.includes(c)), presets: preset }
}

export const builtinToken = (token: McpToken) => token.kind === "builtin"
