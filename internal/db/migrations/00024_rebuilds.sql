-- Rebuilds of a Postgres database onto another image, major or collation (ADR 0027): the data is
-- copied into a new data directory next to the current one, verified and switched to; the previous
-- directory stays until the person finishes the rebuild, so Roll Back is a restart.
-- A rebuilt database is a new cluster with its own WAL: base backups record the cluster they were
-- taken from (image, data directory, WAL prefix) so point-in-time recovery reads the right files.

-- +goose Up
CREATE TABLE rebuilds (
    id             uuid PRIMARY KEY,
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    status         text        NOT NULL DEFAULT 'running'
                               CHECK (status IN ('running', 'failed', 'switched', 'rolled-back', 'finished')),
    step           text        NOT NULL DEFAULT '',
    detail         text        NOT NULL DEFAULT '',
    doc            jsonb       NOT NULL DEFAULT '{}', -- from/to image, data directory, collation, WAL prefix, counts
    created_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    switched_at    timestamptz,
    finished_at    timestamptz
);
CREATE INDEX rebuilds_service_idx ON rebuilds (service_id, environment_id, created_at DESC);
-- One rebuild in flight (copying, or switched and not yet finished) per database.
CREATE UNIQUE INDEX rebuilds_open_idx ON rebuilds (service_id, environment_id) WHERE status IN ('running', 'switched');

ALTER TABLE backups
    ADD COLUMN pg_image   text NOT NULL DEFAULT '',
    ADD COLUMN pg_data    text NOT NULL DEFAULT '',
    ADD COLUMN wal_prefix text NOT NULL DEFAULT '';

ALTER TABLE wal_shipping ADD COLUMN prefix text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE wal_shipping DROP COLUMN prefix;
ALTER TABLE backups DROP COLUMN pg_image, DROP COLUMN pg_data, DROP COLUMN wal_prefix;
DROP TABLE rebuilds;
