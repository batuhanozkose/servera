-- +goose Up
-- Projects a user starred: they lead that user's projects page. Per user, so every member keeps
-- their own; removed with the user or the project.
CREATE TABLE project_favorites (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    project_id uuid        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, project_id)
);

-- +goose Down
DROP TABLE project_favorites;
