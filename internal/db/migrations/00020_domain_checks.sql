-- +goose Up
-- What Servera last found about a domain: where its DNS points and whether a certificate
-- answers. Routing does not depend on it (a domain is routed before its DNS moves here); it
-- tells people whether the domain really works and what to change.
ALTER TABLE domains ADD COLUMN dns_state text NOT NULL DEFAULT 'unchecked';
ALTER TABLE domains ADD COLUMN dns_detail text NOT NULL DEFAULT '';
ALTER TABLE domains ADD COLUMN dns_found text[] NOT NULL DEFAULT '{}';
ALTER TABLE domains ADD COLUMN dns_provider text NOT NULL DEFAULT '';
ALTER TABLE domains ADD COLUMN dns_checked_at timestamptz;
ALTER TABLE domains ADD COLUMN cert_expires_at timestamptz;

-- +goose Down
ALTER TABLE domains DROP COLUMN cert_expires_at;
ALTER TABLE domains DROP COLUMN dns_checked_at;
ALTER TABLE domains DROP COLUMN dns_provider;
ALTER TABLE domains DROP COLUMN dns_found;
ALTER TABLE domains DROP COLUMN dns_detail;
ALTER TABLE domains DROP COLUMN dns_state;
