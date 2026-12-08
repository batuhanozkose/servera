-- +goose Up
-- Runtime logs of every service, shipped by agents and parsed on arrival (ADR 0020).
CREATE TABLE service_logs (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ts             timestamptz NOT NULL,
    environment_id uuid        NOT NULL,
    service_id     uuid        NOT NULL,
    deployment_id  uuid,
    replica        text        NOT NULL DEFAULT '',
    stream         text        NOT NULL,
    level          text        NOT NULL,
    message        text        NOT NULL,
    attributes     jsonb
);
CREATE INDEX service_logs_env_ts_idx ON service_logs (environment_id, ts DESC, id DESC);
CREATE INDEX service_logs_service_ts_idx ON service_logs (service_id, ts DESC, id DESC);
CREATE INDEX service_logs_ts_brin ON service_logs USING brin (ts);

-- +goose Down
DROP TABLE service_logs;
