-- +goose Up
-- Off-site copies of backups and physical base backups for point-in-time recovery.

ALTER TABLE backups DROP CONSTRAINT backups_kind_check;
ALTER TABLE backups ADD CONSTRAINT backups_kind_check CHECK (kind IN ('logical', 'volume', 'base'));

ALTER TABLE backups
    ADD COLUMN offsite_key    text        NOT NULL DEFAULT '',
    ADD COLUMN offsite_status text        NOT NULL DEFAULT 'none'
        CHECK (offsite_status IN ('none', 'pending', 'uploaded', 'failed')),
    ADD COLUMN offsite_detail text        NOT NULL DEFAULT '',
    ADD COLUMN offsite_at     timestamptz;

CREATE INDEX backups_offsite_pending_idx ON backups (created_at) WHERE offsite_status IN ('pending', 'failed');

-- WAL shipping state per database service instance (for PITR).
CREATE TABLE wal_shipping (
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    last_shipped   text        NOT NULL DEFAULT '',     -- last WAL file name shipped off-site
    last_shipped_at timestamptz,
    last_error     text        NOT NULL DEFAULT '',
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, environment_id)
);

-- +goose Down
DROP TABLE wal_shipping;
DROP INDEX backups_offsite_pending_idx;
ALTER TABLE backups DROP COLUMN offsite_key, DROP COLUMN offsite_status, DROP COLUMN offsite_detail, DROP COLUMN offsite_at;
ALTER TABLE backups DROP CONSTRAINT backups_kind_check;
ALTER TABLE backups ADD CONSTRAINT backups_kind_check CHECK (kind IN ('logical', 'volume'));
