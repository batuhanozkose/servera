-- +goose Up
-- Multi-node: mesh identity per node and a routable subnet per environment network.

ALTER TABLE nodes
    ADD COLUMN mesh_index    integer UNIQUE CHECK (mesh_index BETWEEN 1 AND 126),
    ADD COLUMN wg_public_key text    NOT NULL DEFAULT '',
    ADD COLUMN mesh_endpoint text    NOT NULL DEFAULT '',  -- host:port other nodes use to reach it
    ADD COLUMN schedulable   boolean NOT NULL DEFAULT true; -- false = cordoned

CREATE TABLE node_networks (
    node_id        uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    environment_id uuid NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    subnet         cidr NOT NULL UNIQUE,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, environment_id)
);

-- Volumes left behind on their previous node after a move (kept until deleted).
ALTER TABLE volumes ADD COLUMN moved_from_node uuid REFERENCES nodes (id);

-- +goose Down
ALTER TABLE volumes DROP COLUMN moved_from_node;
DROP TABLE node_networks;
ALTER TABLE nodes DROP COLUMN mesh_index, DROP COLUMN wg_public_key, DROP COLUMN mesh_endpoint, DROP COLUMN schedulable;
