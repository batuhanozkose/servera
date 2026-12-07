-- +goose Up
-- Object storage (ADR 0017): a service kind for buckets, and one Garage bucket and access key per
-- bucket service and environment.
ALTER TABLE services DROP CONSTRAINT services_kind_check;
ALTER TABLE services ADD CONSTRAINT services_kind_check CHECK (kind IN ('app', 'database', 'bucket'));

CREATE TABLE bucket_instances (
    service_id       uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id   uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    bucket_name      text        NOT NULL UNIQUE,  -- the S3 bucket name (a Garage global alias)
    garage_bucket_id text        NOT NULL,
    access_key_id    text        NOT NULL,
    secret_enc       bytea       NOT NULL,         -- secret access key, encrypted
    created_at       timestamptz NOT NULL DEFAULT now(),
    revoked_at       timestamptz,                  -- keys removed after the service or environment was deleted
    -- Off-site copy of the contents (the backup target), and the last restore from it.
    mirrored_at      timestamptz,
    mirror_error     text        NOT NULL DEFAULT '',
    mirror_objects   bigint      NOT NULL DEFAULT 0,
    restore_state    text        NOT NULL DEFAULT '' CHECK (restore_state IN ('', 'running', 'succeeded', 'failed')),
    restore_detail   text        NOT NULL DEFAULT '',
    PRIMARY KEY (service_id, environment_id)
);
CREATE INDEX bucket_instances_revoked_idx ON bucket_instances (revoked_at) WHERE revoked_at IS NOT NULL;

-- +goose Down
DROP TABLE bucket_instances;
ALTER TABLE services DROP CONSTRAINT services_kind_check;
ALTER TABLE services ADD CONSTRAINT services_kind_check CHECK (kind IN ('app', 'database'));
