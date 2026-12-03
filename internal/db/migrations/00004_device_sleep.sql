-- +goose Up
CREATE TABLE device_sleep (
    device_id TEXT PRIMARY KEY,
    since TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE device_sleep;
