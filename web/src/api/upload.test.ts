import { describe, expect, test } from "bun:test"
import { ApiError } from "./api"
import { upload, type UploadRequest } from "./upload"

type Fake = UploadRequest & { emit(type: string, e?: ProgressEvent): void; emitProgress(e: ProgressEvent): void }

const progress = (loaded: number, total: number, lengthComputable: boolean) =>
  ({ loaded, total, lengthComputable }) as ProgressEvent

function fake(script: (xhr: Fake) => void) {
  const calls: string[] = []
  const listeners = new Map<string, (e: ProgressEvent) => void>()
  const xhr: Fake = {
    withCredentials: false,
    status: 0,
    responseText: "",
    upload: { addEventListener: (_, l) => listeners.set("progress", l) },
    addEventListener: (type, l) => listeners.set(type, l),
    open: (method, url) => calls.push(`${method} ${url}`),
    setRequestHeader: (name, value) => calls.push(`${name}: ${value}`),
    send: () => queueMicrotask(() => script(xhr)),
    emit: (type, e = progress(0, 0, false)) => listeners.get(type)?.(e),
    emitProgress: (e) => listeners.get("progress")?.(e),
  }
  return { xhr, calls }
}

describe("upload", () => {
  test("reports progress and returns the body", async () => {
    const { xhr, calls } = fake((x) => {
      x.emitProgress(progress(50, 200, true))
      x.emitProgress(progress(0, 0, false))
      x.status = 201
      x.responseText = '{"package":"dev.example.shop"}'
      x.emit("load")
    })
    const seen: number[] = []
    const got = await upload<{ package: string }>(
      "/up",
      new Blob(["x"]),
      (f) => seen.push(f),
      () => xhr,
    )
    expect(got).toEqual({ package: "dev.example.shop" })
    expect(seen).toEqual([0.25, 1])
    expect(calls).toEqual(["POST /up", "Content-Type: application/octet-stream"])
    expect(xhr.withCredentials).toBe(true)
  })

  test.each([
    [
      "server detail",
      422,
      '{"detail":"installing: Failure [INSTALL_FAILED_OLDER_SDK]"}',
      "Failure [INSTALL_FAILED_OLDER_SDK].",
    ],
    [
      "too large",
      413,
      '{"detail":"the build is too large: the limit is 64 MiB"}',
      "The build is too large: the limit is 64 MiB.",
    ],
    ["html", 502, "<html>bad gateway</html>", "The server can't reach the device right now. Try again in a moment."],
  ])("%s", async (_, status, text, message) => {
    const { xhr } = fake((x) => {
      x.status = status
      x.responseText = text
      x.emit("load")
    })
    const err = await upload("/up", new Blob(["x"]), undefined, () => xhr).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(status)
    expect((err as ApiError).message).toBe(message)
  })

  test("a network error is status 0", async () => {
    const { xhr } = fake((x) => x.emit("error"))
    const err = await upload("/up", new Blob(["x"]), undefined, () => xhr).catch((e: unknown) => e)
    expect((err as ApiError).status).toBe(0)
  })
})
