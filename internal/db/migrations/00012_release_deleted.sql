-- +goose Up
-- Deleting a project kept its domains, and deleting a project, environment or service kept its
-- TCP proxies: their host names and public ports stayed taken. Release what deleted items hold.
DELETE FROM domains d USING services s, projects p
    WHERE d.service_id = s.id AND s.project_id = p.id AND (s.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL);
DELETE FROM domains d USING environments e WHERE d.environment_id = e.id AND e.deleted_at IS NOT NULL;
DELETE FROM tcp_proxies t USING services s, projects p
    WHERE t.service_id = s.id AND s.project_id = p.id AND (s.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL);
DELETE FROM tcp_proxies t USING environments e WHERE t.environment_id = e.id AND e.deleted_at IS NOT NULL;

-- +goose Down
SELECT 1;
