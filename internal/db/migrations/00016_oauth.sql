-- +goose Up
ALTER TABLE mcp_tokens ADD COLUMN client_id TEXT;
ALTER TABLE mcp_tokens ADD COLUMN capabilities TEXT;
ALTER TABLE mcp_tokens ADD COLUMN devices TEXT;

CREATE TABLE oauth_clients (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    redirect_uris TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP NOT NULL
);

CREATE TABLE oauth_codes (
    hash BLOB PRIMARY KEY,
    client_id TEXT NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
    redirect_uri TEXT NOT NULL,
    challenge TEXT NOT NULL,
    resource TEXT NOT NULL,
    preset TEXT NOT NULL,
    capabilities TEXT NOT NULL,
    devices TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    grant_id TEXT
);

CREATE TABLE oauth_tokens (
    hash BLOB PRIMARY KEY,
    grant_id TEXT NOT NULL REFERENCES mcp_tokens (id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP
);

CREATE INDEX oauth_tokens_grant ON oauth_tokens (grant_id);

-- +goose Down
DROP TABLE oauth_tokens;
DROP TABLE oauth_codes;
DROP TABLE oauth_clients;
ALTER TABLE mcp_tokens DROP COLUMN devices;
ALTER TABLE mcp_tokens DROP COLUMN capabilities;
ALTER TABLE mcp_tokens DROP COLUMN client_id;
