# 0008. Control-plane state in PostgreSQL

- **Status:** Accepted
- **Date:** 2026-12-07

## Decision

- PostgreSQL is the single source of truth for the control plane: users, projects, configuration,
  deployments, build logs, audit log, and the work queue (deployments are claimed with
  `FOR UPDATE SKIP LOCKED`; interrupted builds are requeued on startup).
- Migrations are plain SQL, embedded in the binary, applied with goose on startup; forward-only in
  production.
- All SQL lives in one package (`internal/server/store.go`), using pgx directly. We may generate this
  layer with sqlc later without changing callers.
- Secrets (variables, frozen deployment environments) are encrypted in the application with
  AES-256-GCM using the installation key (`SERVERA_SECRET_KEY`), which never enters the database.

## Consequences

- Losing `SERVERA_SECRET_KEY` makes encrypted values unrecoverable: the installer must back it up and
  the docs must say so loudly. Key rotation is supported by the versioned ciphertext format.
- High availability of the control plane follows the same path as user databases (ADR 0007).
