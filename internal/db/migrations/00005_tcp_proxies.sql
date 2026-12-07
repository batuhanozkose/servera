-- +goose Up
-- Public TCP ports for services (databases, game servers, …), like Railway's TCP proxy.
-- public_port is unique across the installation, so it stays valid if the service moves
-- to another node.
CREATE TABLE tcp_proxies (
    id               uuid PRIMARY KEY,
    service_id       uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id   uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    application_port integer     NOT NULL CHECK (application_port BETWEEN 1 AND 65535),
    public_port      integer     NOT NULL CHECK (public_port BETWEEN 1 AND 65535),
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tcp_proxies_public_port_key ON tcp_proxies (public_port);
CREATE UNIQUE INDEX tcp_proxies_target_key ON tcp_proxies (service_id, environment_id, application_port);
CREATE INDEX tcp_proxies_environment_idx ON tcp_proxies (environment_id);

-- +goose Down
DROP TABLE tcp_proxies;
