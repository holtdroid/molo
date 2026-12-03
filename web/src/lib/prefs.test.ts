import { describe, expect, test } from "bun:test"
import { audioPref, keyboardPref, saveAudioPref, saveKeyboardPref, type Store } from "./prefs"

function memory(): Store & { data: Map<string, string> } {
  const data = new Map<string, string>()
  return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) }
}

describe("audio preference", () => {
  test("off by default and remembered per device", () => {
    const s = memory()
    expect(audioPref("a", s)).toBe(false)
    saveAudioPref("a", true, s)
    expect([audioPref("a", s), audioPref("b", s)]).toEqual([true, false])
    saveAudioPref("a", false, s)
    expect(audioPref("a", s)).toBe(false)
  })

  test("no storage", () => expect(audioPref("a", undefined)).toBe(false))
})

describe("keyboard preference", () => {
  test.each([
    [undefined, "text"],
    ["uhid", "uhid"],
    ["text", "text"],
    ["junk", "text"],
  ] as const)("%p", (stored, want) => {
    const s = memory()
    if (stored) s.setItem("molo.keyboard", stored)
    expect(keyboardPref(s)).toBe(want)
  })

  test("saves", () => {
    const s = memory()
    saveKeyboardPref("uhid", s)
    expect(keyboardPref(s)).toBe("uhid")
  })
})
