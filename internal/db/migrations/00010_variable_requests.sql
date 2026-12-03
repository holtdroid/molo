-- +goose Up
CREATE TABLE variable_requests (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    why TEXT NOT NULL,
    apps TEXT NOT NULL DEFAULT '[]',
    sites TEXT NOT NULL DEFAULT '[]',
    requested_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    UNIQUE (scope, name)
);

-- +goose Down
DROP TABLE variable_requests;
