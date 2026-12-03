const browsers: [RegExp, string][] = [
  [/Edg\//, "Edge"],
  [/Firefox\//, "Firefox"],
  [/Chrome\//, "Chrome"],
  [/Safari\//, "Safari"],
]

const systems: [RegExp, string][] = [
  [/iPhone|iPad/, "iOS"],
  [/Mac OS X/, "macOS"],
  [/Windows/, "Windows"],
  [/Linux/, "Linux"],
]

export function defaultPasskeyName(userAgent = globalThis.navigator?.userAgent ?? ""): string {
  const browser = browsers.find(([re]) => re.test(userAgent))?.[1] ?? "Browser"
  const os = systems.find(([re]) => re.test(userAgent))?.[1]
  return os ? `${browser} on ${os}` : browser
}
