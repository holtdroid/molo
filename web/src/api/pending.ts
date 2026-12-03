import type { ReminderInputs } from "./api"
import type {
  AchievementsView,
  AgentNote,
  ErrorModel,
  HostStats,
  InboxItem,
  ReminderAction,
  Settings,
  Skill,
  StorageInfo,
  SupportView,
} from "./types"

type Json<T> = { headers: { [name: string]: unknown }; content: { "application/json": T } }
type NoContent = { headers: { [name: string]: unknown }; content?: never }
type NoParams = { query?: never; header?: never; path?: never; cookie?: never }

type Op<Res, Body = never> = {
  parameters: NoParams
  responses: ([Res] extends [void] ? { 204: NoContent } : { 200: Json<Res> }) & { default: Json<ErrorModel> }
} & ([Body] extends [never] ? { requestBody?: never } : { requestBody: { content: { "application/json": Body } } })

export interface pendingPaths {
  "/api/v1/host": { get: Op<HostStats> }
  "/api/v1/activity": { get: Op<AgentNote[]> }
  "/api/v1/skills": { get: Op<Skill[]> }
  "/api/v1/inbox": { get: Op<InboxItem[]> }
  "/api/v1/storage": { get: Op<StorageInfo> }
  "/api/v1/settings": { get: Op<Settings> }
  "/api/v1/achievements": { get: Op<AchievementsView> }
  "/api/v1/support": { get: Op<SupportView> }
  "/api/v1/reminders": { get: Op<ReminderInputs> }
  "/api/v1/reminders/actions": { post: Op<void, { action: ReminderAction; variant?: number }> }
}
