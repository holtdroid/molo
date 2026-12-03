import createClient from "openapi-fetch"
import { ApiError, type MoloApi } from "./api"
import type { pendingPaths } from "./pending"
import type { paths } from "./schema"
import type { ErrorModel, PublicKeyCredentialCreationOptionsJSON, PublicKeyCredentialRequestOptionsJSON } from "./types"

type Result<T> = { data?: T; error?: ErrorModel; response: Response }

function done({ error, response }: Result<unknown>): void {
  if (error !== undefined || !response.ok) {
    throw new ApiError(response.status, error?.detail ?? error?.title ?? response.statusText)
  }
}

function data<T>(result: Result<T>): T {
  done(result)
  return result.data as T
}

export function webAuthnOptions<T>(options: unknown): T {
  if (typeof options === "object" && options !== null && "publicKey" in options) return options.publicKey as T
  return options as T
}

const id = (value: string) => ({ params: { path: { id: value } } })

export function createHttpApi(baseUrl = ""): MoloApi {
  const c = createClient<paths>({ baseUrl, credentials: "same-origin" })
  const p = createClient<pendingPaths>({ baseUrl, credentials: "same-origin" })

  return {
    auth: async () => data(await c.GET("/api/v1/auth")),
    me: async () => data(await c.GET("/api/v1/me")),
    signInPassword: async (password) => done(await c.POST("/api/v1/auth/login", { body: { password } })),
    passkeySignInOptions: async () =>
      webAuthnOptions<PublicKeyCredentialRequestOptionsJSON>(
        data(await c.POST("/api/v1/auth/passkey/login/begin")).options,
      ),
    signInPasskey: async (credential) =>
      done(await c.POST("/api/v1/auth/passkey/login/finish", { body: { credential } })),
    signOut: async () => done(await c.POST("/api/v1/auth/logout")),
    setup: async (input) => done(await c.POST("/api/v1/auth/setup", { body: input })),
    passkeyRegisterOptions: async (token) =>
      webAuthnOptions<PublicKeyCredentialCreationOptionsJSON>(
        data(await c.POST("/api/v1/auth/passkey/register/begin", { body: { token } })).options,
      ),
    registerPasskey: async (name, credential, token) =>
      done(await c.POST("/api/v1/auth/passkey/register/finish", { body: { name, credential, token } })),
    deletePasskey: async (passkeyId) => done(await c.DELETE("/api/v1/auth/passkeys/{id}", id(passkeyId))),
    setPassword: async (password) => done(await c.PUT("/api/v1/auth/password", { body: { password } })),

    server: async () => data(await c.GET("/api/v1/server")),
    devices: async () => data(await c.GET("/api/v1/devices")) ?? [],
    device: async (deviceId) => data(await c.GET("/api/v1/devices/{id}", id(deviceId))),
    power: async (deviceId, action) =>
      data(
        action === "wake"
          ? await c.POST("/api/v1/devices/{id}/wake", id(deviceId))
          : await c.POST("/api/v1/devices/{id}/sleep", id(deviceId)),
      ),

    integrations: async () => data(await c.GET("/api/v1/integrations")),
    updateIntegrations: async (patch) => data(await c.PUT("/api/v1/integrations", { body: patch })),
    identity: async () => data(await c.GET("/api/v1/identity")),
    revealPhrase: async () => data(await c.POST("/api/v1/identity/reveal")).phrase.split(/\s+/),
    adoptIdentity: async (phrase, merge) => data(await c.POST("/api/v1/identity/use", { body: { phrase, merge } })),
    generateIdentity: async () => data(await c.POST("/api/v1/identity/generate")),

    host: async () => data(await p.GET("/api/v1/host")),
    activity: async () => data(await p.GET("/api/v1/activity")),
    skills: async () => data(await p.GET("/api/v1/skills")),
    inbox: async () => data(await p.GET("/api/v1/inbox")),
    storage: async () => data(await p.GET("/api/v1/storage")),
    settings: async () => data(await p.GET("/api/v1/settings")),
    achievements: async () => data(await p.GET("/api/v1/achievements")),
    support: async () => data(await p.GET("/api/v1/support")),
    reminder: async () => data(await p.GET("/api/v1/reminders")),
    reminderAction: async (action, variant) =>
      done(await p.POST("/api/v1/reminders/actions", { body: { action, variant } })),
  }
}
