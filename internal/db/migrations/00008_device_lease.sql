-- +goose Up
CREATE TABLE device_lease (
    device_id TEXT PRIMARY KEY,
    holder_kind TEXT NOT NULL DEFAULT '',
    holder_id TEXT NOT NULL DEFAULT '',
    holder_name TEXT NOT NULL DEFAULT '',
    holder_token TEXT NOT NULL DEFAULT '',
    priority INTEGER NOT NULL DEFAULT 0,
    since TIMESTAMP,
    expires_at TIMESTAMP,
    paused BOOLEAN NOT NULL DEFAULT FALSE,
    stopped BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE device_lease;
