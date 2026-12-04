export type ThemeChoice = "system" | "light" | "dark"

export const themeChoices: readonly ThemeChoice[] = ["system", "light", "dark"]

export const themeLabel: Record<ThemeChoice, string> = { system: "System", light: "Light", dark: "Dark" }

export function asThemeChoice(value: string | undefined): ThemeChoice {
  return value === "light" || value === "dark" ? value : "system"
}

export function nextTheme(value: ThemeChoice): ThemeChoice {
  return themeChoices[(themeChoices.indexOf(value) + 1) % themeChoices.length] ?? "system"
}
