# 0018. Deployments keep an encrypted copy of their variables

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

A variable edit is saved at once but reaches the containers only on the next deploy. The dashboard
must show that a service has changes waiting, list them, and let the person discard them, the way
Railway stages changes. A deployment already stores the configuration it was built with
(`deployments.config`) and its resolved environment (`deployments.env_enc`), but the resolved
environment has references expanded (`${{Postgres.DATABASE_URL}}` becomes a connection string)
and includes values Servera adds at deploy time, so it can neither be compared with the variables
as written nor written back.

## Decision

- When a deployment is built, Servera records the **raw variables it sees**: the service's own and
  the environment's shared ones, references unexpanded. They are stored **encrypted** with the
  same key as all other secrets, bound to the deployment id (`deployments.vars_enc`, migration 14),
  together with a SHA-256 **fingerprint** of them (`deployments.vars_hash`, migration 13).
- The canvas compares the fingerprint with the current variables to mark a service as changed.
  The changes endpoint lists keys added, edited and removed; **values are never returned**.
- **Discard** writes the service's own variables back from the copy and its settings back from
  `deployments.config`. Shared variables are not discarded from a service: they belong to every
  service in the environment.
- Deployments made before this decision have no copy. Their changes are detected by timestamp,
  and variable edits against them cannot be discarded; the dashboard says so.

## Consequences

- Every deployment holds one more encrypted copy of the variables. Deleting or rotating a secret
  does not remove it from older deployments' copies, as it already did not from `env_enc`. Pruning
  old deployments (or their copies) is a separate retention question.
- A value edited and put back counts as no change, because the fingerprint covers values.
- Undoing this means dropping two columns; nothing else depends on them.
