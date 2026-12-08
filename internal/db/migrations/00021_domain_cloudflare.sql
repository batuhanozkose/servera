-- Domains set up through Cloudflare's API (ADR 0023): the zone, the records Servera created and
-- the records it replaced, so Move Back can restore them exactly.

-- +goose Up
ALTER TABLE domains ADD COLUMN cf_state jsonb;

-- +goose Down
ALTER TABLE domains DROP COLUMN cf_state;
