-- +goose Up
ALTER TABLE script_runs ADD COLUMN traffic BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE oauth_codes ADD COLUMN reused BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE mcp_tokens
SET preset = 'custom', capabilities = '["screen","input","studio.read","studio.write","skills.run","wallet","notify"]'
WHERE preset = 'assistant' AND capabilities = '' AND client_id IS NULL;

-- +goose Down
ALTER TABLE oauth_codes DROP COLUMN reused;
ALTER TABLE script_runs DROP COLUMN traffic;
