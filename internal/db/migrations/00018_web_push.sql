-- +goose Up
CREATE TABLE push_keys (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    private_key_enc BLOB NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE push_subscriptions (
    id TEXT PRIMARY KEY,
    endpoint TEXT NOT NULL UNIQUE,
    p256dh BLOB NOT NULL,
    auth BLOB NOT NULL,
    label TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    sent_at TIMESTAMP,
    failures INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE push_subscriptions;
DROP TABLE push_keys;
