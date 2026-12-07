-- +goose Up
-- The node that holds a backup's local file (needed once services move between nodes).
ALTER TABLE backups ADD COLUMN node_id uuid REFERENCES nodes (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE backups DROP COLUMN node_id;
