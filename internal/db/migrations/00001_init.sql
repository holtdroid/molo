-- +goose Up
CREATE TABLE owner (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    handle BLOB NOT NULL,
    password_hash TEXT,
    epoch INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE passkeys (
    id BLOB PRIMARY KEY,
    name TEXT NOT NULL,
    credential BLOB NOT NULL,
    created_at TIMESTAMP NOT NULL,
    last_used_at TIMESTAMP
);

CREATE TABLE owner_tokens (
    hash BLOB PRIMARY KEY,
    kind TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL
);

CREATE TABLE molo_identity (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    public_id TEXT NOT NULL,
    phrase_enc BLOB NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- +goose Down
DROP TABLE settings;
DROP TABLE molo_identity;
DROP TABLE owner_tokens;
DROP TABLE passkeys;
DROP TABLE owner;
