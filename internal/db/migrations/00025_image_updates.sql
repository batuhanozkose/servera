-- Image updates (ADR 0029): a deployment runs its image by digest; a check every six hours asks the
-- registry what the tag names now, and a tag that moved is an update for the service to take.

-- +goose Up
CREATE TABLE image_updates (
    service_id      uuid        NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    environment_id  uuid        NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
    image           text        NOT NULL, -- the tag, as configured
    current_digest  text        NOT NULL,
    latest_digest   text        NOT NULL,
    current_version text        NOT NULL DEFAULT '',
    latest_version  text        NOT NULL DEFAULT '',
    found_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, environment_id)
);

-- +goose Down
DROP TABLE image_updates;
