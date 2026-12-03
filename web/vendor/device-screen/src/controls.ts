import { AndroidKeyCode } from "@yume-chan/scrcpy"
import type { LiveScreen } from "./live-screen"
import type { ScreenConnection } from "./scrcpy"
import { agentHTTPURL, authHeaders } from "./urls"

export type RotateDirection = "left" | "right"

export type DeviceScreenHandle = {
  readonly connection: ScreenConnection | null
  focus: () => void
  press: (keyCode: AndroidKeyCode) => void
  text: (text: string) => void
  paste: (text: string) => void
  back: () => void
  home: () => void
  recents: () => void
  wake: () => void
  notifications: () => void
  quickSettings: () => void
  rotate: (direction: RotateDirection) => Promise<void>
  snapshot: () => Promise<Blob | undefined>
}

export type ControlsOptions = {
  live: LiveScreen
  canvas: HTMLCanvasElement | null
  agentBase?: string
  token?: string
}

export function screenControls({ live, canvas, agentBase, token }: ControlsOptions): DeviceScreenHandle {
  const control = () => live.connection?.control
  const press = (keyCode: AndroidKeyCode) => control()?.press(keyCode)
  return {
    get connection() {
      return live.connection
    },
    focus: () => canvas?.focus(),
    press,
    text: (text) => control()?.text(text),
    paste: (text) => control()?.paste(text),
    back: () => press(AndroidKeyCode.AndroidBack),
    home: () => press(AndroidKeyCode.AndroidHome),
    recents: () => press(AndroidKeyCode.AndroidAppSwitch),
    wake: () => control()?.backOrScreenOn(),
    notifications: () => control()?.notifications(),
    quickSettings: () => control()?.quickSettings(),
    rotate: async (direction) => {
      if (agentBase === undefined) throw new Error("rotate needs agentBase")
      const res = await fetch(agentHTTPURL(agentBase, `/v1/device/actions/rotate-${direction}`), {
        method: "POST",
        credentials: "include",
        headers: authHeaders(token),
      })
      if (!res.ok) throw new Error(`rotate failed: ${res.status}`)
    },
    snapshot: async () => live.connection?.snapshot(),
  }
}
