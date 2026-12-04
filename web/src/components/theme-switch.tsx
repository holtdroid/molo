import { MonitorIcon, MoonIcon, SunIcon, type LucideIcon } from "lucide-react"
import { useTheme } from "next-themes"
import { icon } from "@/components/kit"
import { Indicator, IndicatorGroup } from "@/components/motion"
import { asThemeChoice, nextTheme, themeChoices, themeLabel, type ThemeChoice } from "@/lib/theme"
import { cn } from "@/lib/utils"

const icons: Record<ThemeChoice, LucideIcon> = { system: MonitorIcon, light: SunIcon, dark: MoonIcon }

export function ThemeSwitch({
  value,
  onChange,
  className,
}: {
  value: ThemeChoice
  onChange: (value: ThemeChoice) => void
  className?: string
}) {
  return (
    <IndicatorGroup>
      <div
        role="radiogroup"
        aria-label="Theme"
        className={cn("inline-flex gap-1 rounded-xl bg-surface-2 p-1 squircle", className)}
      >
        {themeChoices.map((c) => {
          const Icon = icons[c]
          const on = c === value
          return (
            <button
              key={c}
              type="button"
              role="radio"
              aria-checked={on}
              onClick={() => onChange(c)}
              className={cn(
                "relative isolate flex min-h-10 flex-1 items-center justify-center gap-2 rounded-lg px-3 text-[15px] font-medium squircle",
                on ? "text-foreground" : "text-muted-foreground hover:text-foreground",
              )}
            >
              {on && <Indicator id="theme" className="rounded-[inherit] bg-card shadow-xs squircle" />}
              <Icon className="size-[18px]" {...icon} />
              {themeLabel[c]}
            </button>
          )
        })}
      </div>
    </IndicatorGroup>
  )
}

export function ThemeCycleButton({
  value,
  onChange,
  className,
}: {
  value: ThemeChoice
  onChange: (value: ThemeChoice) => void
  className?: string
}) {
  const Icon = icons[value]
  return (
    <button
      type="button"
      aria-label={`Theme: ${themeLabel[value]}. Switch to ${themeLabel[nextTheme(value)]}`}
      title={`Theme: ${themeLabel[value]}`}
      onClick={() => onChange(nextTheme(value))}
      className={cn(
        "flex size-11 flex-none items-center justify-center rounded-xl text-muted-foreground squircle hover:bg-surface-2 hover:text-foreground",
        className,
      )}
    >
      <Icon className="size-5" {...icon} />
    </button>
  )
}

export function useThemeChoice(): [ThemeChoice, (value: ThemeChoice) => void] {
  const { theme, setTheme } = useTheme()
  return [asThemeChoice(theme), setTheme]
}
