-- +goose Up
-- Observability (docs/design/experience.md, "Observability"): network counters of services and
-- the size of volumes join the per-minute samples, and each environment keeps its dashboard.
ALTER TABLE metric_samples ADD COLUMN net_rx_bytes bigint;  -- services: cumulative, summed over replicas
ALTER TABLE metric_samples ADD COLUMN net_tx_bytes bigint;
ALTER TABLE metric_samples ADD COLUMN disk_used bigint;     -- volumes
ALTER TABLE metric_samples DROP CONSTRAINT metric_samples_kind_check;
ALTER TABLE metric_samples ADD CONSTRAINT metric_samples_kind_check CHECK (kind IN ('node', 'service', 'volume'));

CREATE TABLE dashboards (
    environment_id uuid PRIMARY KEY REFERENCES environments(id) ON DELETE CASCADE,
    blocks         jsonb       NOT NULL DEFAULT '[]',
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE dashboards;
DELETE FROM metric_samples WHERE kind = 'volume';
ALTER TABLE metric_samples DROP CONSTRAINT metric_samples_kind_check;
ALTER TABLE metric_samples ADD CONSTRAINT metric_samples_kind_check CHECK (kind IN ('node', 'service'));
ALTER TABLE metric_samples DROP COLUMN disk_used;
ALTER TABLE metric_samples DROP COLUMN net_tx_bytes;
ALTER TABLE metric_samples DROP COLUMN net_rx_bytes;
