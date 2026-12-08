-- +goose Up
-- When a deployment went live (passed its healthcheck and took traffic). started_at is when its
-- deploy step began; the difference is how long starting and the healthcheck took. Older
-- deployments have no value: it was never recorded.
ALTER TABLE deployments ADD COLUMN live_at timestamptz;

-- +goose Down
ALTER TABLE deployments DROP COLUMN live_at;
