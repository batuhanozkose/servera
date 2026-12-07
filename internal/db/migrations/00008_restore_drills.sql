-- +goose Up
-- Results of restore drills: a backup restored into a throwaway database and verified.
CREATE TABLE restore_drills (
    id             uuid PRIMARY KEY,
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    backup_id      uuid        REFERENCES backups (id) ON DELETE SET NULL,
    trigger        text        NOT NULL, -- schedule | manual
    status         text        NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    detail         text        NOT NULL DEFAULT '',
    source         text        NOT NULL DEFAULT '', -- local | off-site
    tables         integer     NOT NULL DEFAULT 0,
    rows_estimate  bigint      NOT NULL DEFAULT 0,
    duration_ms    bigint      NOT NULL DEFAULT 0,
    started_at     timestamptz NOT NULL DEFAULT now(),
    finished_at    timestamptz
);
CREATE INDEX restore_drills_service_idx ON restore_drills (service_id, environment_id, started_at DESC);

-- +goose Down
DROP TABLE restore_drills;
