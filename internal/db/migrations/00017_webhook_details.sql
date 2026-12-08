-- +goose Up
-- Webhooks get a name, custom headers (encrypted, write-only) and an environment filter
-- (NULL: every environment).
ALTER TABLE webhooks ADD COLUMN name text NOT NULL DEFAULT '';
ALTER TABLE webhooks ADD COLUMN headers_enc bytea;
ALTER TABLE webhooks ADD COLUMN environment_ids uuid[];

-- +goose Down
ALTER TABLE webhooks DROP COLUMN environment_ids;
ALTER TABLE webhooks DROP COLUMN headers_enc;
ALTER TABLE webhooks DROP COLUMN name;
