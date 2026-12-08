-- A move from Railway, kept with the project it created (ADR 0025): which Railway environments and
-- services each Servera one came from, the data copies and their verification, the cutover and Move
-- Back. The Railway token is sealed and kept only until the move is finished.

-- +goose Up
CREATE TABLE migrations (
    id                   uuid PRIMARY KEY,
    project_id           uuid NOT NULL UNIQUE REFERENCES projects (id) ON DELETE CASCADE,
    source               text NOT NULL DEFAULT 'railway',
    railway_project_id   text NOT NULL,
    railway_project_name text NOT NULL DEFAULT '',
    token_enc            bytea,
    doc                  jsonb NOT NULL DEFAULT '{}',
    created_by           uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    finished_at          timestamptz
);

-- +goose Down
DROP TABLE migrations;
