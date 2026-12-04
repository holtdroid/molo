-- +goose Up
CREATE TABLE device_screen (
    device_id TEXT PRIMARY KEY,
    screen_off INTEGER NOT NULL
);

-- +goose Down
DROP TABLE device_screen;
