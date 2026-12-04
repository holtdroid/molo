-- +goose Up
CREATE TABLE home_layouts (
    device_id TEXT PRIMARY KEY,
    version INTEGER NOT NULL,
    layout TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

ALTER TABLE app_icons ADD COLUMN label TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE app_icons DROP COLUMN label;
DROP TABLE home_layouts;
