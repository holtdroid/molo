import type { MoloApi } from "./api"
import { createFixtureApi, isFixtureScenario, type FixtureScenario } from "./fixtures"
import { createHttpApi } from "./http"
import { apiMode } from "./mode"

export const FIXTURE_KEY = "molo.fixture"

function storedScenario(): FixtureScenario {
  const value = globalThis.localStorage?.getItem(FIXTURE_KEY)
  return isFixtureScenario(value) ? value : "default"
}

export const mode = apiMode(import.meta.env)

export const api: MoloApi = mode === "fixtures" ? createFixtureApi(storedScenario()) : createHttpApi()

export { ApiError } from "./api"
export type { MoloApi, ReminderInputs } from "./api"
