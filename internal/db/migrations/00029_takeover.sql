-- Automatic takeover (ADR 0033): one register per database and generation, kept by the agents of
-- the voters named here. The control plane records the register's epoch, primary and mode as it last
-- read them: a cache for the dashboard and the desired state, never the authority (the register is).

-- +goose Up
CREATE TABLE takeover_registers (
    id             uuid PRIMARY KEY,
    service_id     uuid NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id uuid NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    generation     integer NOT NULL,
    voters         uuid[] NOT NULL,
    epoch          bigint NOT NULL DEFAULT 1,
    primary_node   uuid,
    mode           text NOT NULL DEFAULT 'alone',
    read_at        timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    disabled_at    timestamptz
);
CREATE UNIQUE INDEX takeover_registers_active ON takeover_registers (service_id, environment_id) WHERE disabled_at IS NULL;

-- +goose Down
DROP TABLE takeover_registers;
