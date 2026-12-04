-- +goose Up
CREATE TABLE widget_data (
    kind TEXT NOT NULL CHECK (kind IN ('widget', 'wallet')),
    id TEXT NOT NULL,
    data TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (kind, id)
);

CREATE TABLE app_icons (
    package TEXT PRIMARY KEY,
    png BLOB NOT NULL,
    fetched_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE app_icons;
DROP TABLE widget_data;
