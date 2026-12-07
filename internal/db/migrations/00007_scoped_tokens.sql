-- +goose Up
-- Scoped API tokens: a role ceiling and an optional list of projects.
-- NULL role: the user's own role. NULL project_ids: every project the user can access.
ALTER TABLE api_tokens
    ADD COLUMN role        text CHECK (role IN ('viewer', 'member', 'admin')),
    ADD COLUMN project_ids uuid[];

-- +goose Down
ALTER TABLE api_tokens DROP COLUMN role, DROP COLUMN project_ids;
