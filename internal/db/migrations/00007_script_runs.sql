-- +goose Up
CREATE TABLE script_runs (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL,
    rev TEXT NOT NULL,
    device_id TEXT NOT NULL,
    started_by TEXT NOT NULL,
    status TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT '[]',
    started_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX script_runs_slug ON script_runs (slug, started_at);

-- +goose Down
DROP TABLE script_runs;
