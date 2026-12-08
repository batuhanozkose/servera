-- +goose Up
-- A fingerprint of the variables a deployment was built with (the service's own and the
-- environment's shared ones), so the dashboard can tell when they have changed since.
-- Empty for deployments made before this column existed.
ALTER TABLE deployments ADD COLUMN vars_hash text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE deployments DROP COLUMN vars_hash;
