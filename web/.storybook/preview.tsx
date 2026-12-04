import "../src/index.css"
import type { Decorator, Preview } from "@storybook/react-vite"
import { useLayoutEffect, type ReactNode } from "react"
import { MotionProvider } from "../src/components/motion"
import { TooltipProvider } from "../src/components/ui/tooltip"

function Themed({ dark, children }: { dark: boolean; children: ReactNode }) {
  useLayoutEffect(() => {
    document.documentElement.classList.toggle("dark", dark)
    document.documentElement.style.colorScheme = dark ? "dark" : "light"
  }, [dark])
  return <>{children}</>
}

const withShell: Decorator = (Story, ctx) => (
  <Themed dark={ctx.globals.theme === "dark"}>
    <MotionProvider>
      <TooltipProvider>
        <div className="min-h-dvh bg-background p-6 text-foreground">
          <Story />
        </div>
      </TooltipProvider>
    </MotionProvider>
  </Themed>
)

const preview: Preview = {
  globalTypes: {
    theme: {
      description: "Theme",
      toolbar: {
        title: "Theme",
        icon: "mirror",
        items: [
          { value: "light", title: "Light" },
          { value: "dark", title: "Dark" },
        ],
        dynamicTitle: true,
      },
    },
  },
  initialGlobals: { theme: "light" },
  decorators: [withShell],
  parameters: { layout: "fullscreen", controls: { expanded: true } },
}

export default preview
