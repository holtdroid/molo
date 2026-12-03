import { Float32PlanerPcmPlayer } from "@yume-chan/pcm-player"
import { ScrcpyAudioCodec, ScrcpyOptions3_3_3 } from "@yume-chan/scrcpy"
import { WritableStream } from "@yume-chan/stream-extra"
import { openSocket, socketStream } from "./scrcpy"

// Must match how the agent starts the server (internal/agent/scrcpy.go),
// except the codec: Android 11 sends AAC, read from the stream's header.
const options = new ScrcpyOptions3_3_3({
  video: false,
  audio: true,
  control: false,
  audioCodec: "opus",
  sendDeviceMeta: false,
})

const config: AudioDecoderConfig = { codec: "opus", sampleRate: 48000, numberOfChannels: 2 }
const aac: AudioDecoderConfig = { ...config, codec: "mp4a.40.2" }

async function configSupported(c: AudioDecoderConfig) {
  return AudioDecoder.isConfigSupported(c).then(
    (r) => r.supported === true,
    () => false,
  )
}

export class AudioUnavailableError extends Error {}

export type AudioConnection = {
  done: Promise<void>
  close: () => void
}

export async function audioSupported() {
  if (typeof AudioDecoder === "undefined" || typeof AudioWorkletNode === "undefined") return false
  return configSupported(config)
}

type AutoplayNavigator = Navigator & { getAutoplayPolicy?: (type: "audiocontext") => string }

// Whether an AudioContext may play before the first click: a browser setting
// or policy that allows autoplay for the site.
export async function audioAutoplayAllowed() {
  const nav = navigator as AutoplayNavigator
  if (nav.getAutoplayPolicy) return nav.getAutoplayPolicy("audiocontext") === "allowed"
  if (typeof AudioContext === "undefined") return false
  const ctx = new AudioContext()
  try {
    return await Promise.race([
      ctx.resume().then(() => ctx.state === "running"),
      new Promise<boolean>((resolve) => setTimeout(() => resolve(false), 300)),
    ])
  } finally {
    void ctx.close()
  }
}

// Call from a user gesture: the player's AudioContext is created right away
// so the browser lets it play.
export async function openAudio(url: string): Promise<AudioConnection> {
  const player = new Float32PlanerPcmPlayer(config.sampleRate, config.numberOfChannels)
  const { ws, opened } = openSocket(url)
  try {
    await opened
    const metadata = await options.parseAudioStreamMetadata(socketStream(ws))
    if (metadata.type !== "success") throw new AudioUnavailableError("This device can't capture its audio")
    const isAAC = metadata.codec === ScrcpyAudioCodec.Aac
    if (isAAC && !(await configSupported(aac))) {
      throw new AudioUnavailableError("This browser can't play AAC, which this device's audio uses")
    }
    if (!isAAC && metadata.codec !== ScrcpyAudioCodec.Opus) {
      throw new AudioUnavailableError("This device's audio is in a codec this page can't play")
    }
    await player.start()
    const decoder = new AudioDecoder({
      output: (data) => {
        const planes = Array.from({ length: data.numberOfChannels }, (_, i) => {
          const plane = new Float32Array(data.numberOfFrames)
          data.copyTo(plane, { planeIndex: i, format: "f32-planar" })
          return plane
        })
        data.close()
        player.feed(planes)
      },
      error: () => ws.close(),
    })
    if (!isAAC) decoder.configure(config)
    const done = metadata.stream
      .pipeThrough(options.createMediaStreamTransformer())
      .pipeTo(
        new WritableStream({
          write(packet) {
            if (packet.type === "configuration") {
              if (isAAC) decoder.configure({ ...aac, description: packet.data })
              return
            }
            if (decoder.state !== "configured") return
            decoder.decode(
              new EncodedAudioChunk({ type: "key", timestamp: Number(packet.pts ?? 0n), data: packet.data }),
            )
          },
        }),
      )
      .catch(() => undefined)
      .finally(() => {
        if (decoder.state !== "closed") decoder.close()
        void player.stop()
      })
    return { done, close: () => ws.close() }
  } catch (e) {
    ws.close()
    void player.stop()
    throw e
  }
}
