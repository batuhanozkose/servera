-- Point-in-time recovery for MySQL and MariaDB (ADR 0036).

-- +goose Up
-- Where a dump stands in the binary log: replaying starts there.
ALTER TABLE backups ADD COLUMN binlog_file text NOT NULL DEFAULT '', ADD COLUMN binlog_pos bigint NOT NULL DEFAULT 0;

-- The binary log files copied out of a database: on a server's backup directory and off-site.
CREATE TABLE binlog_files (
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    name           text        NOT NULL,   -- as the database named it: binlog.000042
    node_id        uuid        REFERENCES nodes (id),
    location       text        NOT NULL,   -- under the node's backup directory
    size_bytes     bigint      NOT NULL,
    sha256         text        NOT NULL,
    first_at       timestamptz,
    last_at        timestamptz,
    offsite_key    text        NOT NULL DEFAULT '',
    offsite_status text        NOT NULL DEFAULT '',  -- '' (no target), uploaded, failed
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, environment_id, name)
);

-- How shipping stands per database: the last file copied and the size of a just-rotated log.
CREATE TABLE binlog_shipping (
    service_id     uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    enabled        boolean     NOT NULL DEFAULT false, -- the database's binary log is on
    last_file      text        NOT NULL DEFAULT '',
    fresh_size     bigint      NOT NULL DEFAULT 0,
    shipped_at     timestamptz,
    error          text        NOT NULL DEFAULT '',
    PRIMARY KEY (service_id, environment_id)
);

-- +goose Down
DROP TABLE binlog_shipping;
DROP TABLE binlog_files;
ALTER TABLE backups DROP COLUMN binlog_file, DROP COLUMN binlog_pos;
