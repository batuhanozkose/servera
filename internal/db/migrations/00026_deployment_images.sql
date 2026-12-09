-- Image copies (ADR 0031): which nodes hold a deployment's built image. A build records its own
-- node; a copy over the mesh records the target once the receiver has verified and loaded it.
-- Images pulled from a registry are not recorded: every node pulls them by digest.

-- +goose Up
CREATE TABLE deployment_images (
    deployment_id uuid        NOT NULL REFERENCES deployments (id) ON DELETE CASCADE,
    node_id       uuid        NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    bytes         bigint      NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (deployment_id, node_id)
);
CREATE INDEX deployment_images_node ON deployment_images (node_id);

-- +goose Down
DROP TABLE deployment_images;
