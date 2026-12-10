-- Wait for CI: a push deployment can wait for the commit's GitHub checks before it is queued
-- ('waiting'), and is 'skipped' when they fail or a newer commit replaces it.

-- +goose Up
ALTER TABLE deployments DROP CONSTRAINT deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('waiting', 'queued', 'building', 'deploying', 'active',
                      'failed', 'crashed', 'removed', 'cancelled', 'skipped'));

-- +goose Down
UPDATE deployments SET status = 'cancelled' WHERE status IN ('waiting', 'skipped');
ALTER TABLE deployments DROP CONSTRAINT deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('queued', 'building', 'deploying', 'active',
                      'failed', 'crashed', 'removed', 'cancelled'));
