import type { KeyboardMode } from "@holtdroid/device-screen"

export type Store = Pick<Storage, "getItem" | "setItem">

const audioKey = (deviceId: string) => `molo.audio.${deviceId}`
const keyboardKey = "molo.keyboard"

const browserStore = (): Store | undefined => globalThis.localStorage

export function audioPref(deviceId: string, store = browserStore()): boolean {
  return store?.getItem(audioKey(deviceId)) === "on"
}

export function saveAudioPref(deviceId: string, on: boolean, store = browserStore()): void {
  store?.setItem(audioKey(deviceId), on ? "on" : "off")
}

export function keyboardPref(store = browserStore()): KeyboardMode {
  return store?.getItem(keyboardKey) === "uhid" ? "uhid" : "text"
}

export function saveKeyboardPref(mode: KeyboardMode, store = browserStore()): void {
  store?.setItem(keyboardKey, mode)
}
