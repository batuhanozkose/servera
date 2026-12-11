-- Pull request previews (ADR 0041).

-- +goose Up
-- A project's preview settings: {"enabled": bool, "baseEnvironmentId": uuid, "limit": int}.
ALTER TABLE projects ADD COLUMN previews jsonb NOT NULL DEFAULT '{}'::jsonb;

-- One row per open pull request a project with previews sees, and what became of it.
CREATE TABLE previews (
    id              uuid PRIMARY KEY,
    project_id      uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    repo            text NOT NULL, -- owner/name, as GitHub spells it
    number          integer NOT NULL,
    title           text NOT NULL DEFAULT '',
    url             text NOT NULL DEFAULT '',
    author          text NOT NULL DEFAULT '',
    head_ref        text NOT NULL,
    head_sha        text NOT NULL DEFAULT '',
    base_ref        text NOT NULL,
    -- active (has an environment), waiting (over the limit), fork (never built), dismissed
    state           text NOT NULL,
    environment_id  uuid REFERENCES environments (id),
    comment_id      bigint,
    comment_body    text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, repo, number)
);
CREATE INDEX previews_environment ON previews (environment_id);

-- +goose Down
DROP TABLE previews;
ALTER TABLE projects DROP COLUMN previews;
