-- +goose Up
ALTER TABLE mcp_tokens ADD COLUMN capabilities TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_tokens ADD COLUMN devices TEXT NOT NULL DEFAULT '[]';
ALTER TABLE mcp_tokens ADD COLUMN expires_at TIMESTAMP;

CREATE TABLE app_blocks (
    device_id TEXT PRIMARY KEY,
    categories TEXT NOT NULL,
    blocked TEXT NOT NULL,
    allowed TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE app_blocks;
ALTER TABLE mcp_tokens DROP COLUMN expires_at;
ALTER TABLE mcp_tokens DROP COLUMN devices;
ALTER TABLE mcp_tokens DROP COLUMN capabilities;
