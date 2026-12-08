-- +goose Up
-- The raw variables a deployment was built with (the service's own and the environment's shared
-- ones, references unexpanded), encrypted, so changes made since can be listed and discarded.
-- NULL for deployments made before this column existed.
ALTER TABLE deployments ADD COLUMN vars_enc bytea;

-- +goose Down
ALTER TABLE deployments DROP COLUMN vars_enc;
