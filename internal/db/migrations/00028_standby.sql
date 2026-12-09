-- Highly available Postgres (ADR 0032): a standby is a service of its own, following the database
-- it names here. It exists in the environment of that database only.

-- +goose Up
ALTER TABLE services ADD COLUMN standby_of uuid REFERENCES services (id);
CREATE INDEX services_standby_of ON services (standby_of) WHERE standby_of IS NOT NULL;

-- +goose Down
ALTER TABLE services DROP COLUMN standby_of;
