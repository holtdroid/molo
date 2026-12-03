import { browserSupportsWebAuthn, startAuthentication, startRegistration } from "@simplewebauthn/browser"
import { api, mode } from "./index"
import type { AuthenticationResponseJSON, RegistrationResponseJSON } from "./types"

const fixtureAuthentication: AuthenticationResponseJSON = {
  id: "fixture",
  rawId: "fixture",
  type: "public-key",
  clientExtensionResults: {},
  response: { clientDataJSON: "", authenticatorData: "", signature: "" },
}

const fixtureRegistration: RegistrationResponseJSON = {
  id: "fixture",
  rawId: "fixture",
  type: "public-key",
  clientExtensionResults: {},
  response: { clientDataJSON: "", attestationObject: "" },
}

export function passkeysSupported(): boolean {
  return mode === "fixtures" || browserSupportsWebAuthn()
}

export async function signInWithPasskey(): Promise<void> {
  const optionsJSON = await api.passkeySignInOptions()
  const response = mode === "fixtures" ? fixtureAuthentication : await startAuthentication({ optionsJSON })
  await api.signInPasskey(response)
}

export async function addPasskey(name: string, token?: string): Promise<void> {
  const optionsJSON = await api.passkeyRegisterOptions(token)
  const response = mode === "fixtures" ? fixtureRegistration : await startRegistration({ optionsJSON })
  await api.registerPasskey(name, response, token)
}
