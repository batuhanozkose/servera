-- Replicas spread across nodes (ADR 0031): replica_nodes[i+1] is the node of replica i. NULL, the
-- case on one node, keeps every replica on node_id, as before.

-- +goose Up
ALTER TABLE deployments ADD COLUMN replica_nodes uuid[];

-- +goose Down
ALTER TABLE deployments DROP COLUMN replica_nodes;
