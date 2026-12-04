-- +goose Up
CREATE TABLE ai_usage (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    at TIMESTAMP NOT NULL,
    month TEXT NOT NULL,
    script TEXT NOT NULL DEFAULT '',
    run TEXT NOT NULL DEFAULT '',
    op TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cost_micros INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,
    error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_usage_month ON ai_usage (month, script);
CREATE INDEX ai_usage_at ON ai_usage (at);

UPDATE mcp_tokens
SET preset = 'custom', capabilities = '["screen","input","studio.read","studio.write","skills.run","wallet","notify","traffic","web"]'
WHERE preset = 'assistant' AND capabilities = '' AND client_id IS NULL;

-- +goose Down
DROP TABLE ai_usage;
