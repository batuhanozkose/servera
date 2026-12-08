# 0020. A central store for runtime logs

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

Until now a service's runtime logs were read on demand from Docker on the node running it
(`RequestLogs`, `docker logs --tail`). That answers "what is it printing now?", but not what an
environment's log explorer needs:

- logs outlive the container: a redeploy replaces the container and Docker's logs go with it;
- one stream for every service of an environment, searchable by time range (minutes to weeks),
  text, service, level and the fields of structured (JSON) logs;
- a volume histogram over the range, a line's surrounding lines ("View in Context"), permalinks,
  export.

Railway keeps logs centrally for the same reasons. The options were a dedicated log database
(Loki, ClickHouse, OpenSearch) or the control plane's own Postgres.

## Decision

- **Agents ship logs continuously.** Each agent follows the output of every workload container it
  runs (`docker logs --follow --timestamps`), from the last line it shipped (a cursor per
  container, kept in its data directory), and sends batches over its existing connection
  (`logs` messages). While disconnected it buffers up to 50,000 lines, then drops the oldest. A
  line is cut at 16 KiB.
- **The control plane stores them in Postgres** (`service_logs`, migration 16): time, environment,
  service, deployment, replica, stream, a **level** and a **message**, and the **attributes** of a
  structured line as `jsonb`. Lines are parsed once, on the way in: a JSON object gives its
  message, level and fields; a plain line gets a level from its words (error, warn) and stream.
  Writes go through one writer using `COPY`.
- **Retention is 7 days** by default (`SERVERA_LOG_RETENTION`, a duration such as `720h`), deleted
  hourly in batches.
- **Queries** are bounded by environment and time range and use a small language: free text,
  `@service:`, `@level:`, `@deployment:`, `@replica:` and `@<attribute>:` filters, `-` to negate,
  `AND` (implied) and `OR`. Values may use `*` as a wildcard.

A separate log database stays possible later behind the same API; Postgres keeps the installation
one database, backed up and restored with everything else.

## Consequences

- The control plane's database grows with log volume; retention bounds it. Very chatty services
  cost disk and write load, which the README's sizing notes now mention.
- Logs leave the node: they travel over the encrypted agent connection and sit in the control
  plane's database, like variables already do. Secrets printed by an app end up there too; the
  retention period limits for how long.
- **Every reader of runtime logs uses the store**: the Logs page, a service's Logs tab in the
  inspector and the dashboard's Logs block in the browser, and `servera logs` and the MCP
  `get-logs` tool through `GET /services/{id}/logs` (snapshot, or new lines streamed from the
  store every second). One source means the same lines everywhere, and history survives
  redeploys. Build and deploy logs stay in `deployment_logs`; the agent's on-demand
  `RequestLogs` remains for operations that read a container directly.
- A node whose agent predates log shipping sends nothing to the store; its services' logs appear
  once the agent is upgraded (an installation upgrades all agents together).
