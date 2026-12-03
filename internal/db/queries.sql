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
