-- +goose Up
CREATE TABLE schedules (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL,
    kind TEXT NOT NULL,
    expr TEXT NOT NULL,
    tz TEXT NOT NULL DEFAULT '',
    params TEXT NOT NULL DEFAULT '{}',
    device TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    approved_rev TEXT NOT NULL DEFAULT '',
    approved_at TIMESTAMP,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    next_at TIMESTAMP,
    last_at TIMESTAMP,
    last_run TEXT NOT NULL DEFAULT '',
    last_skip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX schedules_slug ON schedules (slug, created_at);

ALTER TABLE script_runs ADD COLUMN stages TEXT NOT NULL DEFAULT '[]';
ALTER TABLE script_runs ADD COLUMN schedule TEXT NOT NULL DEFAULT '';

CREATE TABLE agent_notifications (
    id TEXT PRIMARY KEY,
    sender TEXT NOT NULL,
    sender_kind TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    level TEXT NOT NULL,
    task TEXT NOT NULL DEFAULT '',
    actions TEXT NOT NULL DEFAULT '[]',
    created_at TIMESTAMP NOT NULL,
    read_at TIMESTAMP
);
CREATE INDEX agent_notifications_created ON agent_notifications (created_at);
CREATE INDEX agent_notifications_sender ON agent_notifications (sender, created_at);

CREATE TABLE agent_notification_mutes (
    sender TEXT PRIMARY KEY,
    muted_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE agent_notification_mutes;
DROP TABLE agent_notifications;
ALTER TABLE script_runs DROP COLUMN schedule;
ALTER TABLE script_runs DROP COLUMN stages;
DROP TABLE schedules;
