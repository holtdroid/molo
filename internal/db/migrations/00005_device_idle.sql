-- +goose Up
CREATE TABLE device_idle (
    device_id TEXT PRIMARY KEY,
    timeout_seconds INTEGER NOT NULL
);

-- +goose Down
DROP TABLE device_idle;
