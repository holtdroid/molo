-- +goose Up
ALTER TABLE mcp_tokens ADD COLUMN agent_task TEXT;
ALTER TABLE mcp_tokens ADD COLUMN lease_run TEXT;

CREATE TABLE agent_tasks (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    mode TEXT NOT NULL,
    backend TEXT NOT NULL,
    status TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    requester TEXT NOT NULL DEFAULT '',
    script TEXT NOT NULL DEFAULT '',
    run TEXT NOT NULL DEFAULT '',
    device TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    prompt TEXT NOT NULL,
    context TEXT NOT NULL DEFAULT '',
    schema TEXT NOT NULL DEFAULT '',
    capabilities TEXT NOT NULL DEFAULT '[]',
    answer TEXT NOT NULL DEFAULT '',
    structured TEXT NOT NULL DEFAULT '',
    code TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    turns INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cost_micros INTEGER,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    hosts TEXT NOT NULL DEFAULT '[]',
    token TEXT NOT NULL DEFAULT '',
    month TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    started_at TIMESTAMP,
    finished_at TIMESTAMP
);
CREATE INDEX agent_tasks_created ON agent_tasks (created_at);
CREATE INDEX agent_tasks_month ON agent_tasks (month, script);

CREATE TABLE agent_events (
    task TEXT NOT NULL,
    seq INTEGER NOT NULL,
    at TIMESTAMP NOT NULL,
    type TEXT NOT NULL,
    text TEXT NOT NULL DEFAULT '',
    tool TEXT NOT NULL DEFAULT '',
    tool_id TEXT NOT NULL DEFAULT '',
    args TEXT NOT NULL DEFAULT '',
    is_error BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (task, seq)
);

UPDATE mcp_tokens
SET preset = 'custom', capabilities = '["screen","input","studio.read","studio.write","skills.run","wallet","notify","traffic","web","ai"]'
WHERE preset = 'assistant' AND capabilities = '' AND client_id IS NULL;

-- +goose Down
DROP TABLE agent_events;
DROP TABLE agent_tasks;
ALTER TABLE mcp_tokens DROP COLUMN lease_run;
ALTER TABLE mcp_tokens DROP COLUMN agent_task;
