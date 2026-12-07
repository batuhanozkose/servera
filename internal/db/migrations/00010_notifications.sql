-- +goose Up
-- Installation-wide notification channels (owners) and the state of platform alerts.
CREATE TABLE notification_channels (
    id               uuid PRIMARY KEY,
    name             text        NOT NULL,
    kind             text        NOT NULL CHECK (kind IN ('webhook', 'slack', 'discord', 'telegram', 'email')),
    config_enc       bytea       NOT NULL, -- encrypted JSON: url, secret, bot token, chat id or address
    events           text[]      NOT NULL,
    project_ids      uuid[],               -- NULL = every project
    enabled          boolean     NOT NULL DEFAULT true,
    last_status      text        NOT NULL DEFAULT '',
    last_error       text        NOT NULL DEFAULT '',
    last_delivery_at timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now()
);

-- One row per open or recently closed platform condition, e.g. "node:<id>:offline".
CREATE TABLE platform_alerts (
    key        text PRIMARY KEY,
    state      text        NOT NULL CHECK (state IN ('alerting', 'ok')),
    message    text        NOT NULL DEFAULT '',
    since      timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE platform_alerts;
DROP TABLE notification_channels;
