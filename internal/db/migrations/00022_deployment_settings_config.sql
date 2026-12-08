-- The service settings a deployment was made from, before railway.json/railway.toml in the source
-- were merged into its config. Pending changes compare the service's settings with these, so values
-- that come from the source do not show as unsaved edits. NULL: nothing was merged (config is it).

-- +goose Up
ALTER TABLE deployments ADD COLUMN settings_config jsonb;

-- +goose Down
ALTER TABLE deployments DROP COLUMN settings_config;
