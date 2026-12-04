-- +goose Up
CREATE TABLE device_traffic (
    device_id TEXT PRIMARY KEY,
    mode TEXT NOT NULL
);

-- +goose Down
DROP TABLE device_traffic;
