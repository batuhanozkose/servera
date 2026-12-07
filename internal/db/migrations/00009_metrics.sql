-- +goose Up
-- Per-minute resource samples of nodes and services, kept 7 days.
CREATE TABLE metric_samples (
    ts             timestamptz      NOT NULL,
    kind           text             NOT NULL CHECK (kind IN ('node', 'service')),
    target_id      uuid             NOT NULL, -- node id or service id
    environment_id uuid,                      -- services only
    cpu_percent    double precision NOT NULL DEFAULT 0,
    memory_bytes   bigint           NOT NULL DEFAULT 0,
    memory_total   bigint           NOT NULL DEFAULT 0, -- nodes: total; services: limit (0 = none)
    disk_free      bigint,
    disk_total     bigint,
    load1          double precision,
    replicas       integer
);
CREATE INDEX metric_samples_target_idx ON metric_samples (kind, target_id, ts);
CREATE INDEX metric_samples_ts_idx ON metric_samples (ts);

-- +goose Down
DROP TABLE metric_samples;
