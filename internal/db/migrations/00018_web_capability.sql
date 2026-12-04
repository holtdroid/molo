-- +goose Up
UPDATE mcp_tokens
SET preset = 'custom', capabilities = '["screen","input","studio.read","studio.write","skills.run","wallet","notify","traffic"]'
WHERE preset = 'assistant' AND capabilities = '' AND client_id IS NULL;

-- +goose Down
