-- name: GetOwner :one
SELECT * FROM owner WHERE id = 1;

-- name: CreateOwner :exec
INSERT INTO owner (id, handle, password_hash, created_at) VALUES (1, ?, ?, ?);

-- name: SetOwnerPassword :exec
UPDATE owner SET password_hash = ? WHERE id = 1;

-- name: BumpOwnerEpoch :exec
UPDATE owner SET epoch = epoch + 1 WHERE id = 1;

-- name: ListPasskeys :many
SELECT * FROM passkeys ORDER BY created_at;

-- name: CreatePasskey :exec
INSERT INTO passkeys (id, name, credential, created_at) VALUES (?, ?, ?, ?);

-- name: UsePasskey :exec
UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = ?;

-- name: CreateOwnerToken :exec
INSERT INTO owner_tokens (hash, kind, expires_at) VALUES (?, ?, ?);

-- name: GetOwnerToken :one
SELECT * FROM owner_tokens WHERE hash = ?;

-- name: DeleteOwnerTokens :exec
DELETE FROM owner_tokens WHERE kind = ? OR expires_at < ?;

-- name: GetIdentity :one
SELECT * FROM molo_identity WHERE id = 1;

-- name: PutIdentity :exec
INSERT INTO molo_identity (id, public_id, phrase_enc, created_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET public_id = excluded.public_id, phrase_enc = excluded.phrase_enc, created_at = excluded.created_at;

-- name: GetSetting :one
SELECT value FROM settings WHERE key = ?;

-- name: PutSetting :exec
INSERT INTO settings (key, value) VALUES (?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value;

-- name: AddCounter :exec
INSERT INTO counter_days (date, key, value) VALUES (?, ?, ?)
ON CONFLICT (date, key) DO UPDATE SET value = value + excluded.value;

-- name: RaiseGauge :exec
INSERT INTO counter_days (date, key, value) VALUES (?, ?, ?)
ON CONFLICT (date, key) DO UPDATE SET value = MAX(value, excluded.value);

-- name: SubtractCounter :exec
UPDATE counter_days SET value = value - ? WHERE date = ? AND key = ?;

-- name: DeleteCounter :exec
DELETE FROM counter_days WHERE date = ? AND key = ?;

-- name: DeleteSpentCounter :exec
DELETE FROM counter_days WHERE date = ? AND key = ? AND value <= 0;

-- name: ListCounterDays :many
SELECT * FROM counter_days ORDER BY date, key;

-- name: MarkOnline :exec
INSERT INTO online_days (date) VALUES (?) ON CONFLICT (date) DO NOTHING;

-- name: ListOnlineDays :many
SELECT date FROM online_days ORDER BY date;

-- name: DeleteOnlineDay :exec
DELETE FROM online_days WHERE date = ?;

-- name: AddMilestone :exec
INSERT INTO reminder_milestones (variant, at, device) VALUES (?, ?, ?)
ON CONFLICT (variant) DO NOTHING;

-- name: ListMilestones :many
SELECT * FROM reminder_milestones ORDER BY at, variant;

-- name: DeleteMilestone :exec
DELETE FROM reminder_milestones WHERE variant = ?;

-- name: CreateMCPToken :exec
INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, capabilities, devices, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMCPToken :one
SELECT * FROM mcp_tokens WHERE id = ?;

-- name: UpdateMCPTokenAccess :execrows
UPDATE mcp_tokens SET preset = ?, capabilities = ?, devices = ? WHERE id = ?;

-- name: ListMCPTokens :many
SELECT * FROM mcp_tokens ORDER BY created_at, id;

-- name: GetMCPTokenByHash :one
SELECT * FROM mcp_tokens WHERE hash = ?;

-- name: UseMCPToken :exec
UPDATE mcp_tokens SET last_used_at = ? WHERE id = ?;

-- name: DeleteMCPToken :execrows
DELETE FROM mcp_tokens WHERE id = ?;

-- name: DeleteMCPTokens :many
DELETE FROM mcp_tokens RETURNING id;

-- name: DeleteSetting :exec
DELETE FROM settings WHERE key = ?;

-- name: ListSleepingDevices :many
SELECT device_id FROM device_sleep ORDER BY device_id;

-- name: PutDeviceSleep :exec
INSERT INTO device_sleep (device_id, since) VALUES (?, ?) ON CONFLICT (device_id) DO NOTHING;

-- name: DeleteDeviceSleep :exec
DELETE FROM device_sleep WHERE device_id = ?;

-- name: ListDeviceIdle :many
SELECT device_id, timeout_seconds FROM device_idle ORDER BY device_id;

-- name: PutDeviceIdle :exec
INSERT INTO device_idle (device_id, timeout_seconds) VALUES (?, ?)
ON CONFLICT (device_id) DO UPDATE SET timeout_seconds = excluded.timeout_seconds;

-- name: DeleteDeviceIdle :exec
DELETE FROM device_idle WHERE device_id = ?;

-- name: ListDeviceScreen :many
SELECT device_id, screen_off FROM device_screen ORDER BY device_id;

-- name: PutDeviceScreen :exec
INSERT INTO device_screen (device_id, screen_off) VALUES (?, ?)
ON CONFLICT (device_id) DO UPDATE SET screen_off = excluded.screen_off;

-- name: DeleteDeviceScreen :exec
DELETE FROM device_screen WHERE device_id = ?;

-- name: ListVariables :many
SELECT * FROM variables ORDER BY scope, name;

-- name: GetVariable :one
SELECT * FROM variables WHERE scope = ? AND name = ?;

-- name: PutVariable :exec
INSERT INTO variables (scope, name, kind, ciphertext, key_id, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (scope, name) DO UPDATE SET kind = excluded.kind, ciphertext = excluded.ciphertext,
    key_id = excluded.key_id, updated_at = excluded.updated_at;

-- name: DeleteVariable :execrows
DELETE FROM variables WHERE scope = ? AND name = ?;

-- name: PutVariableRequest :exec
INSERT INTO variable_requests (id, scope, name, kind, why, apps, sites, requested_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (scope, name) DO UPDATE SET kind = excluded.kind, why = excluded.why, apps = excluded.apps, sites = excluded.sites,
    requested_by = excluded.requested_by, created_at = excluded.created_at;

-- name: ListVariableRequests :many
SELECT * FROM variable_requests ORDER BY created_at, scope, name;

-- name: DeleteVariableRequest :execrows
DELETE FROM variable_requests WHERE id = ?;

-- name: FulfillVariableRequest :exec
DELETE FROM variable_requests WHERE scope = ? AND name = ?;

-- name: CreateScriptRun :exec
INSERT INTO script_runs (id, slug, rev, device_id, started_by, status, started_at, schedule) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: StartScriptRun :exec
UPDATE script_runs SET status = 'running' WHERE id = ? AND status = 'queued';

-- name: FinishScriptRun :exec
UPDATE script_runs SET status = ?, reason = ?, error = ?, result = ?, log = ?, stages = ?, traffic = ?, finished_at = ? WHERE id = ?;

-- name: GetScriptRun :one
SELECT * FROM script_runs WHERE id = ?;

-- name: ListScriptRuns :many
SELECT * FROM script_runs WHERE slug = ? ORDER BY started_at DESC LIMIT ?;

-- name: AbandonScriptRuns :execrows
UPDATE script_runs SET status = 'failed', reason = 'canceled', error = 'the server stopped during the run', finished_at = ? WHERE status IN ('running', 'queued');

-- name: PruneScriptRuns :exec
DELETE FROM script_runs WHERE started_at < ?;

-- name: ListDeviceLeases :many
SELECT * FROM device_lease;

-- name: UpsertDeviceLease :exec
INSERT INTO device_lease (device_id, holder_kind, holder_id, holder_name, holder_token, priority, since, expires_at, paused, stopped, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (device_id) DO UPDATE SET
    holder_kind = excluded.holder_kind, holder_id = excluded.holder_id, holder_name = excluded.holder_name,
    holder_token = excluded.holder_token, priority = excluded.priority, since = excluded.since,
    expires_at = excluded.expires_at, paused = excluded.paused, stopped = excluded.stopped, updated_at = excluded.updated_at;

-- name: DeleteDeviceLease :exec
DELETE FROM device_lease WHERE device_id = ?;

-- name: CreateTask :exec
INSERT INTO tasks (id, title, goal, status, created_by, created_at, updated_at) VALUES (?, ?, ?, 'open', ?, ?, ?);

-- name: GetTask :one
SELECT * FROM tasks WHERE id = ?;

-- name: ListTasks :many
SELECT * FROM tasks ORDER BY updated_at DESC;

-- name: UpdateTask :execrows
UPDATE tasks SET title = ?, goal = ?, status = ?, updated_at = ? WHERE id = ?;

-- name: TouchTask :exec
UPDATE tasks SET updated_at = ? WHERE id = ?;

-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = ?;

-- name: ListTaskLinks :many
SELECT * FROM task_links WHERE task_id = ? ORDER BY created_at;

-- name: PutTaskLink :exec
INSERT INTO task_links (task_id, kind, ref, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (task_id, kind, ref) DO NOTHING;

-- name: DeleteTaskLink :execrows
DELETE FROM task_links WHERE task_id = ? AND kind = ? AND ref = ?;

-- name: CreateTaskNote :exec
INSERT INTO task_notes (id, task_id, author, text, pinned, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetTaskNote :one
SELECT * FROM task_notes WHERE id = ? AND task_id = ?;

-- name: UpdateTaskNote :exec
UPDATE task_notes SET text = ?, pinned = ?, updated_at = ?, deleted_at = NULL WHERE id = ?;

-- name: ListTaskNotes :many
SELECT * FROM task_notes WHERE task_id = ? ORDER BY created_at, id;

-- name: CountTaskNotes :one
SELECT COUNT(*) FROM task_notes WHERE task_id = ? AND deleted_at IS NULL;

-- name: SoftDeleteTaskNote :execrows
UPDATE task_notes SET deleted_at = ? WHERE id = ? AND task_id = ? AND deleted_at IS NULL;

-- name: SoftDeleteTaskNotes :execrows
UPDATE task_notes SET deleted_at = @now WHERE task_id = @task_id AND deleted_at IS NULL AND pinned = FALSE AND created_at < @before;

-- name: PurgeTaskNotes :exec
DELETE FROM task_notes WHERE deleted_at IS NOT NULL AND deleted_at < ?;

-- name: CreateTaskObservation :exec
INSERT INTO task_observations (id, task_id, label, device_id, action, author, text, image, image_mime, bytes, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetTaskObservation :one
SELECT id, task_id, label, device_id, action, author, text, image_mime, bytes, created_at FROM task_observations WHERE id = ? AND task_id = ?;

-- name: GetTaskObservationImage :one
SELECT image, image_mime FROM task_observations WHERE id = ? AND task_id = ?;

-- name: ListTaskObservations :many
SELECT id, task_id, label, device_id, action, author, image_mime, bytes, created_at FROM task_observations
WHERE task_id = ? ORDER BY created_at DESC, id DESC;

-- name: LatestTaskObservation :one
SELECT id FROM task_observations WHERE task_id = ? AND label = ? ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: CountTaskObservations :one
SELECT COUNT(*) FROM task_observations WHERE task_id = ?;

-- name: DeleteTaskObservation :execrows
DELETE FROM task_observations WHERE id = ? AND task_id = ?;

-- name: DeleteTaskObservations :execrows
DELETE FROM task_observations WHERE task_id = ? AND created_at < ?;

-- name: PruneTaskObservations :exec
DELETE FROM task_observations WHERE created_at < ?;

-- name: GetWidgetData :one
SELECT data, updated_by, updated_at FROM widget_data WHERE kind = ? AND id = ?;

-- name: PutWidgetData :exec
INSERT INTO widget_data (kind, id, data, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (kind, id) DO UPDATE SET data = excluded.data, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: DeleteWidgetData :exec
DELETE FROM widget_data WHERE kind = ? AND id = ?;

-- name: GetAppIcon :one
SELECT png, label, fetched_at FROM app_icons WHERE package = ?;

-- name: PutAppIcon :exec
INSERT INTO app_icons (package, png, label, fetched_at) VALUES (?, ?, ?, ?)
ON CONFLICT (package) DO UPDATE SET png = excluded.png, label = excluded.label, fetched_at = excluded.fetched_at;

-- name: ListAppLabels :many
SELECT package, label FROM app_icons WHERE label != '';

-- name: GetHomeLayout :one
SELECT version, layout FROM home_layouts WHERE device_id = ?;

-- name: PutHomeLayout :exec
INSERT INTO home_layouts (device_id, version, layout, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (device_id) DO UPDATE SET version = excluded.version, layout = excluded.layout, updated_at = excluded.updated_at;

-- name: DeleteHomeLayout :exec
DELETE FROM home_layouts WHERE device_id = ?;

-- name: CreateSchedule :exec
INSERT INTO schedules (id, slug, kind, expr, tz, params, device, note, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetSchedule :one
SELECT * FROM schedules WHERE id = ?;

-- name: ListSchedules :many
SELECT * FROM schedules ORDER BY slug, created_at;

-- name: CountSchedules :one
SELECT count(*) FROM schedules;

-- name: CountScriptSchedules :one
SELECT count(*) FROM schedules WHERE slug = ?;

-- name: ApproveSchedule :execrows
UPDATE schedules SET approved_rev = ?, approved_at = ?, enabled = TRUE, next_at = ?, last_skip = '' WHERE id = ?;

-- name: SetScheduleEnabled :execrows
UPDATE schedules SET enabled = ?, next_at = ? WHERE id = ?;

-- name: ScheduleFired :exec
UPDATE schedules SET next_at = ?, last_at = ?, last_run = ?, last_skip = ? WHERE id = ?;

-- name: DeleteSchedule :execrows
DELETE FROM schedules WHERE id = ?;

-- name: CreateAgentNotification :exec
INSERT INTO agent_notifications (id, sender, sender_kind, title, body, level, task, actions, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAgentNotifications :many
SELECT * FROM agent_notifications ORDER BY created_at DESC, rowid DESC LIMIT ?;

-- name: CountUnreadAgentNotifications :one
SELECT count(*) FROM agent_notifications WHERE read_at IS NULL;

-- name: CountSenderNotifications :one
SELECT count(*) FROM agent_notifications WHERE sender = ? AND created_at > ?;

-- name: CountSenderActionNotifications :one
SELECT count(*) FROM agent_notifications WHERE sender = ? AND level = 'action' AND created_at > ?;

-- name: ReadAgentNotification :execrows
UPDATE agent_notifications SET read_at = ? WHERE id = ? AND read_at IS NULL;

-- name: ReadAllAgentNotifications :execrows
UPDATE agent_notifications SET read_at = ? WHERE read_at IS NULL;

-- name: DeleteAgentNotification :execrows
DELETE FROM agent_notifications WHERE id = ?;

-- name: DeleteAllAgentNotifications :execrows
DELETE FROM agent_notifications;

-- name: PruneAgentNotifications :exec
DELETE FROM agent_notifications WHERE created_at < ?;

-- name: MuteAgentSender :exec
INSERT INTO agent_notification_mutes (sender, muted_at) VALUES (?, ?) ON CONFLICT (sender) DO NOTHING;

-- name: UnmuteAgentSender :execrows
DELETE FROM agent_notification_mutes WHERE sender = ?;

-- name: ListAgentMutes :many
SELECT * FROM agent_notification_mutes ORDER BY sender;

-- name: AgentSenderMuted :one
SELECT count(*) FROM agent_notification_mutes WHERE sender = ?;

-- name: ListDeviceTraffic :many
SELECT device_id, mode FROM device_traffic ORDER BY device_id;

-- name: PutDeviceTraffic :exec
INSERT INTO device_traffic (device_id, mode) VALUES (?, ?)
ON CONFLICT (device_id) DO UPDATE SET mode = excluded.mode;

-- name: DeleteDeviceTraffic :exec
DELETE FROM device_traffic WHERE device_id = ?;

-- name: GetAppBlocks :one
SELECT * FROM app_blocks WHERE device_id = ?;

-- name: PutAppBlocks :exec
INSERT INTO app_blocks (device_id, categories, blocked, allowed, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (device_id) DO UPDATE SET categories = excluded.categories, blocked = excluded.blocked, allowed = excluded.allowed, updated_at = excluded.updated_at;

-- name: DeleteAppBlocks :exec
DELETE FROM app_blocks WHERE device_id = ?;

-- name: CreateOAuthGrant :exec
INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, client_id, capabilities, devices) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens (hash, grant_id, kind, expires_at) VALUES (?, ?, ?, ?);

-- name: GetOAuthToken :one
SELECT * FROM oauth_tokens WHERE hash = ?;

-- name: UseOAuthToken :execrows
UPDATE oauth_tokens SET used_at = ? WHERE hash = ? AND used_at IS NULL;

-- name: DeleteLapsedOAuthGrants :many
DELETE FROM mcp_tokens WHERE client_id IS NOT NULL AND created_at < sqlc.arg(now) AND NOT EXISTS (
    SELECT 1 FROM oauth_tokens WHERE oauth_tokens.grant_id = mcp_tokens.id AND oauth_tokens.expires_at > sqlc.arg(now)
) RETURNING id;

-- name: DeleteExpiredOAuthTokens :exec
DELETE FROM oauth_tokens WHERE expires_at <= ?;

-- name: CreateOAuthClient :exec
INSERT INTO oauth_clients (id, name, redirect_uris, created_at, used_at) VALUES (?, ?, ?, ?, ?);

-- name: GetOAuthClient :one
SELECT * FROM oauth_clients WHERE id = ?;

-- name: UseOAuthClient :exec
UPDATE oauth_clients SET used_at = ? WHERE id = ?;

-- name: CountOAuthClients :one
SELECT COUNT(*) FROM oauth_clients;

-- name: DeleteIdleOAuthClients :execrows
DELETE FROM oauth_clients WHERE used_at < ? AND NOT EXISTS (
    SELECT 1 FROM mcp_tokens WHERE mcp_tokens.client_id = oauth_clients.id
);

-- name: DeleteOldestIdleOAuthClient :execrows
DELETE FROM oauth_clients WHERE id = (
    SELECT c.id FROM oauth_clients c WHERE NOT EXISTS (
        SELECT 1 FROM mcp_tokens WHERE mcp_tokens.client_id = c.id
    ) ORDER BY c.used_at, c.id LIMIT 1
);

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (hash, client_id, redirect_uri, challenge, resource, preset, capabilities, devices, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetOAuthCode :one
SELECT * FROM oauth_codes WHERE hash = ?;

-- name: ClaimOAuthCode :execrows
UPDATE oauth_codes SET grant_id = ? WHERE hash = ? AND grant_id IS NULL;

-- name: MarkOAuthCodeReused :exec
UPDATE oauth_codes SET reused = TRUE WHERE hash = ?;

-- name: DeleteExpiredOAuthCodes :exec
DELETE FROM oauth_codes WHERE expires_at <= ?;

-- name: AddAIUsage :exec
INSERT INTO ai_usage (at, month, script, run, op, provider, model, input_tokens, output_tokens, cost_micros, status, error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: AIUsageMonth :one
SELECT CAST(COALESCE(SUM(input_tokens + output_tokens), 0) AS INTEGER) AS tokens,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros,
       COUNT(*) AS calls
FROM ai_usage WHERE month = ?;

-- name: AIUsageScriptMonth :one
SELECT CAST(COALESCE(SUM(input_tokens + output_tokens), 0) AS INTEGER) AS tokens,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros,
       COUNT(*) AS calls
FROM ai_usage WHERE month = ? AND script = ?;

-- name: AIUsageByScript :many
SELECT script,
       CAST(COALESCE(SUM(input_tokens + output_tokens), 0) AS INTEGER) AS tokens,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros,
       COUNT(*) AS calls
FROM ai_usage WHERE month = ? GROUP BY script ORDER BY tokens DESC, script;

-- name: AIUsageByModel :many
SELECT provider, model,
       CAST(COALESCE(SUM(input_tokens), 0) AS INTEGER) AS input_tokens,
       CAST(COALESCE(SUM(output_tokens), 0) AS INTEGER) AS output_tokens,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros,
       COUNT(*) AS calls
FROM ai_usage WHERE month = ? GROUP BY provider, model ORDER BY provider, model;

-- name: ListAIUsage :many
SELECT * FROM ai_usage WHERE month = ? ORDER BY id DESC LIMIT ?;

-- name: PruneAIUsage :exec
DELETE FROM ai_usage WHERE at < ?;

-- name: GetPushKey :one
SELECT * FROM push_keys WHERE id = 1;

-- name: PutPushKey :exec
INSERT INTO push_keys (id, private_key_enc, created_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET private_key_enc = excluded.private_key_enc, created_at = excluded.created_at;

-- name: UpsertPushSubscription :one
INSERT INTO push_subscriptions (id, endpoint, p256dh, auth, label, created_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, label = excluded.label, failures = 0
RETURNING *;

-- name: ListPushSubscriptions :many
SELECT * FROM push_subscriptions ORDER BY created_at, id;

-- name: CountPushSubscriptions :one
SELECT COUNT(*) FROM push_subscriptions;

-- name: DeletePushSubscription :execrows
DELETE FROM push_subscriptions WHERE id = ?;

-- name: DeletePushSubscriptionByEndpoint :execrows
DELETE FROM push_subscriptions WHERE endpoint = ?;

-- name: DeleteAllPushSubscriptions :exec
DELETE FROM push_subscriptions;

-- name: MarkPushSent :exec
UPDATE push_subscriptions SET sent_at = ?, failures = 0 WHERE id = ?;

-- name: MarkPushFailed :exec
UPDATE push_subscriptions SET failures = failures + 1 WHERE id = ?;

-- name: CreateBuiltinToken :exec
INSERT INTO mcp_tokens (id, name, preset, hash, hint, created_at, capabilities, devices, expires_at, agent_task, lease_run)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteExpiredBuiltinTokens :many
DELETE FROM mcp_tokens WHERE agent_task IS NOT NULL AND expires_at <= ? RETURNING id;

-- name: CreateAgentTask :exec
INSERT INTO agent_tasks (id, kind, mode, backend, status, requested_by, requester, script, run, device, title, prompt, context, schema, capabilities, month, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StartAgentTask :exec
UPDATE agent_tasks SET status = ?, started_at = ?, token = ? WHERE id = ?;

-- name: FinishAgentTask :exec
UPDATE agent_tasks SET status = ?, answer = ?, structured = ?, code = ?, error = ?, model = ?, turns = ?, input_tokens = ?, output_tokens = ?,
    cost_micros = ?, duration_ms = ?, hosts = ?, finished_at = ?
WHERE id = ?;

-- name: SetAgentTaskHosts :exec
UPDATE agent_tasks SET hosts = ? WHERE id = ?;

-- name: GetAgentTask :one
SELECT * FROM agent_tasks WHERE id = ?;

-- name: ListAgentTasks :many
SELECT * FROM agent_tasks
WHERE (sqlc.arg(status) = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(before_id) = '' OR created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
  AND (sqlc.arg(q) = '' OR instr(lower(title), sqlc.arg(q)) > 0 OR instr(lower(prompt), sqlc.arg(q)) > 0 OR instr(lower(answer), sqlc.arg(q)) > 0
       OR instr(lower(requester), sqlc.arg(q)) > 0 OR instr(lower(error), sqlc.arg(q)) > 0
       OR EXISTS (SELECT 1 FROM agent_events e WHERE e.task = agent_tasks.id AND (instr(lower(e.text), sqlc.arg(q)) > 0 OR instr(lower(e.tool), sqlc.arg(q)) > 0 OR instr(lower(e.args), sqlc.arg(q)) > 0)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: ListUnfinishedAgentTasks :many
SELECT * FROM agent_tasks WHERE status IN ('queued', 'running') ORDER BY created_at, id;

-- name: AddAgentEvent :exec
INSERT INTO agent_events (task, seq, at, type, text, tool, tool_id, args, is_error) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAgentEvents :many
SELECT * FROM agent_events WHERE task = ? ORDER BY seq;

-- name: AgentUsageMonth :one
SELECT COUNT(*) AS tasks,
       CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms,
       CAST(COALESCE(SUM(turns), 0) AS INTEGER) AS turns,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros
FROM agent_tasks WHERE month = ? AND status NOT IN ('queued', 'canceled');

-- name: AgentUsageScriptMonth :one
SELECT COUNT(*) AS tasks,
       CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms,
       CAST(COALESCE(SUM(turns), 0) AS INTEGER) AS turns,
       CAST(COALESCE(SUM(cost_micros), 0) AS INTEGER) AS cost_micros
FROM agent_tasks WHERE month = ? AND script = ? AND status NOT IN ('queued', 'canceled');

-- name: PruneAgentTasks :exec
DELETE FROM agent_tasks WHERE created_at < ? AND status NOT IN ('queued', 'running');

-- name: PruneAgentEvents :exec
DELETE FROM agent_events WHERE NOT EXISTS (SELECT 1 FROM agent_tasks WHERE agent_tasks.id = agent_events.task);
