-- Two-step sign-in, recovery codes (ADR 0034).

-- +goose Up
ALTER TABLE users
    ADD COLUMN totp_secret_enc  bytea,                         -- the authenticator's secret, encrypted
    ADD COLUMN totp_pending_enc bytea,                         -- a secret being set up, until a code confirms it
    ADD COLUMN totp_last_step   bigint NOT NULL DEFAULT 0,     -- the last 30-second step used: a code works once
    ADD COLUMN totp_enabled_at  timestamptz;

CREATE TABLE recovery_codes (
    user_id   uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash bytea       NOT NULL,                            -- sha256 of the normalized code
    used_at   timestamptz,
    PRIMARY KEY (user_id, code_hash)
);

-- +goose Down
DROP TABLE recovery_codes;
ALTER TABLE users DROP COLUMN totp_secret_enc, DROP COLUMN totp_pending_enc, DROP COLUMN totp_last_step,
    DROP COLUMN totp_enabled_at;
