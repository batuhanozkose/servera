-- +goose Up
-- Outgoing webhooks (deployment, backup and monitor events) and metric monitors.

CREATE TABLE webhooks (
    id               uuid PRIMARY KEY,
    project_id       uuid        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    url_enc          bytea       NOT NULL, -- encrypted: Slack/Discord URLs embed secrets
    url_hint         text        NOT NULL, -- scheme://host/… for display
    secret_enc       bytea       NOT NULL, -- HMAC signing secret, encrypted
    events           text[]      NOT NULL,
    enabled          boolean     NOT NULL DEFAULT true,
    last_status      text        NOT NULL DEFAULT '',
    last_error       text        NOT NULL DEFAULT '',
    last_delivery_at timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhooks_project_idx ON webhooks (project_id);

CREATE TABLE webhook_deliveries (
    id          uuid PRIMARY KEY,
    webhook_id  uuid        NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event       text        NOT NULL,
    status_code integer     NOT NULL DEFAULT 0,
    error       text        NOT NULL DEFAULT '',
    attempts    integer     NOT NULL DEFAULT 1,
    duration_ms integer     NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhook_deliveries_webhook_idx ON webhook_deliveries (webhook_id, created_at DESC);

CREATE TABLE monitors (
    id               uuid PRIMARY KEY,
    project_id       uuid             NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    service_id       uuid             NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id   uuid             NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    name             text             NOT NULL,
    metric           text             NOT NULL CHECK (metric IN ('cpu_percent', 'memory_mb', 'memory_percent', 'restarts',
                                                                 'http_error_rate', 'http_p95_ms', 'http_requests')),
    comparison       text             NOT NULL DEFAULT 'above' CHECK (comparison IN ('above', 'below')),
    threshold        double precision NOT NULL,
    duration_minutes integer          NOT NULL DEFAULT 5 CHECK (duration_minutes BETWEEN 1 AND 1440),
    enabled          boolean          NOT NULL DEFAULT true,
    state            text             NOT NULL DEFAULT 'ok' CHECK (state IN ('ok', 'alerting')),
    last_value       double precision,
    last_checked_at  timestamptz,
    state_changed_at timestamptz,
    created_at       timestamptz      NOT NULL DEFAULT now(),
    updated_at       timestamptz      NOT NULL DEFAULT now()
);
CREATE INDEX monitors_service_idx ON monitors (service_id, environment_id);

-- +goose Down
DROP TABLE monitors;
DROP TABLE webhook_deliveries;
DROP TABLE webhooks;
