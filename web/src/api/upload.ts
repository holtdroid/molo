import { apiMessage, type ErrorBody } from "@/lib/errors"
import { ApiError } from "./api"

type Listener = (e: ProgressEvent) => void

export type UploadRequest = {
  withCredentials: boolean
  status: number
  responseText: string
  upload: { addEventListener(type: "progress", listener: Listener): void }
  addEventListener(type: "load" | "error" | "abort", listener: Listener): void
  open(method: string, url: string): void
  setRequestHeader(name: string, value: string): void
  send(body: Blob): void
}

function body(text: string): ErrorBody | string {
  try {
    return JSON.parse(text) as ErrorBody
  } catch {
    return text
  }
}

export function upload<T>(
  url: string,
  file: Blob,
  onProgress?: (fraction: number) => void,
  request: () => UploadRequest = () => new XMLHttpRequest(),
): Promise<T> {
  return new Promise((resolve, reject) => {
    const xhr = request()
    xhr.open("POST", url)
    xhr.withCredentials = true
    xhr.setRequestHeader("Content-Type", "application/octet-stream")
    xhr.upload.addEventListener("progress", (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(Math.min(1, e.loaded / e.total))
    })
    xhr.addEventListener("load", () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(1)
        resolve(JSON.parse(xhr.responseText) as T)
        return
      }
      reject(new ApiError(xhr.status, apiMessage(xhr.status, body(xhr.responseText))))
    })
    xhr.addEventListener("error", () => reject(new ApiError(0, apiMessage(0))))
    xhr.addEventListener("abort", () => reject(new DOMException("The upload was cancelled", "AbortError")))
    xhr.send(file)
  })
}
