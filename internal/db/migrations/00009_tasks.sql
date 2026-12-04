-- +goose Up
CREATE TABLE tasks (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    goal TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE INDEX tasks_status ON tasks (status, updated_at);

CREATE TABLE task_links (
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    ref TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (task_id, kind, ref)
);

CREATE TABLE task_notes (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    author TEXT NOT NULL,
    text TEXT NOT NULL,
    pinned BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    deleted_at TIMESTAMP
);
CREATE INDEX task_notes_task ON task_notes (task_id, created_at);

CREATE TABLE task_observations (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    label TEXT NOT NULL,
    device_id TEXT NOT NULL,
    action TEXT NOT NULL,
    author TEXT NOT NULL,
    text TEXT NOT NULL,
    image BLOB,
    image_mime TEXT NOT NULL DEFAULT '',
    bytes INTEGER NOT NULL,
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX task_observations_task ON task_observations (task_id, created_at);

-- +goose Down
DROP TABLE task_observations;
DROP TABLE task_notes;
DROP TABLE task_links;
DROP TABLE tasks;
