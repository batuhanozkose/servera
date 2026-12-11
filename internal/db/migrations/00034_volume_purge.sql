-- Removing the data of deleted volumes, and the copy a moved volume leaves on its old server.

-- +goose Up
-- purged_at: when the Docker volume of a deleted volume was removed from its server(s).
ALTER TABLE volumes ADD COLUMN purged_at timestamptz;
-- moved_at: when the volume last moved; its copy on moved_from_node is removed a day later.
ALTER TABLE volumes ADD COLUMN moved_at timestamptz;
-- A volume moved before this release keeps the copy on its old server until a day from now.
UPDATE volumes SET moved_at = now() WHERE moved_from_node IS NOT NULL;
CREATE INDEX volumes_to_purge ON volumes (deleted_at) WHERE purged_at IS NULL AND deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX volumes_to_purge;
ALTER TABLE volumes DROP COLUMN moved_at;
ALTER TABLE volumes DROP COLUMN purged_at;
