# 0026. The database browser runs inside the database's container

- **Status:** Accepted
- **Date:** 2026-12-08

## Context

People want to look at their data, run a query, and know whether a database is healthy without
installing a client or opening a port. Railway's database view does this with a table browser,
statistics and settings. Servera already reaches into containers for the console and password
rotation, over the agent's connection.

## Decision

1. **One path: a command in the database's own container.** A new agent request, `exec_capture`,
   runs a command in the running database container with an environment and stdin and returns its
   output (stdout capped at 4 MiB, the rest marked as truncated). Postgres requests are psql
   scripts; Redis requests are `valkey-cli` calls, most of them one Lua script. Nothing listens on a
   new port, no driver lives in the control plane, and the database's own credentials stay in its
   container's environment.
2. **Read-only unless asked.** A query runs in a `READ ONLY` transaction unless the request says
   `write`; PostgreSQL itself refuses a change, so Servera never guesses what a statement does. A
   Redis command is checked against Valkey's own command flags (`write`, `admin`) before it runs.
   Writing needs a project admin, and is audited without the query text or values.
   Read-only also refuses what would end or change its transaction (`COMMIT`, `END`, `ROLLBACK`,
   `BEGIN`, `SET`, `RESET`, `PREPARE TRANSACTION`) and `COPY` (which can run programs), psql's own
   backslash commands always (`\!` runs a shell command), and Redis scripts (`EVAL`, `FCALL`,
   `SCRIPT`, `FUNCTION`; their `_RO` forms may run), whose flags do not say they write. This guards
   against mistakes: a member can already open a shell in the container, so it is not a boundary
   against one (amended 2026-12-09 after a security review).
3. **Bounded.** Every statement has a timeout (30 s for queries, 3 s for counting rows, after which
   the planner's estimate is shown), pages are at most 200 rows, cells are shortened to 2,000
   characters on a page (the row's detail reads them in full by primary key), and output is capped.
4. **Redis keys are found with `SCAN`, never `KEYS`.** One Lua script walks the keyspace in steps,
   reads each key's type, TTL and size, and stops after a bounded number of steps with a cursor to
   continue. Keys and values travel hex-encoded and are classified on the server: text, an image
   (with its bytes, to show it), or binary of a known kind.
5. **Edits are staged and applied together.** Row changes (update, delete, insert) are sent as one
   batch and applied in one transaction; each update and delete must touch exactly one row by its
   primary key, or nothing is saved. Tables without a primary key are read-only in the grid.
6. **Health is verdicts, then numbers.** The server turns statistics into findings, each with a
   level and, where there is one, an action (vacuum, turn query statistics on, cancel a long query).
   `pg_stat_statements` is loaded at start for new Postgres databases; for older ones, turning it on
   stages the start-command change, deployed like any other change.

7. **MySQL, MariaDB and MongoDB take the same path** (amended 2026-12-10). MySQL and MariaDB
   requests are scripts for the image's own client (`mariadb` or `mysql`) with `--xml`, which tells
   NULL from the text "NULL", and `--binary-mode`, which turns off the client's own commands
   (`system`, `source`); values are written as hex literals (`_utf8mb4 X'…'`), so no SQL mode changes
   how they read. Read-only runs only statements that read, in a read-only transaction, which also
   refuses DDL. Staged changes run in one transaction guarded by a temporary table with
   `CHECK (ok = 1)`: each change inserts the count of rows it touched (an update counts its row before
   it runs, since MySQL reports an update that changes nothing as 0 rows), so a change that finds no
   row fails the check, the client stops and the transaction rolls back. MongoDB requests are mongosh
   scripts run with `--json=relaxed`, their values passed as JSON string literals; documents travel as
   relaxed Extended JSON and are replaced or deleted by `_id`. A query is one expression; a cursor is
   read up to 200 documents. Read-only refuses an expression that calls a writing method, which, like
   Redis's, guards against mistakes rather than against someone who may open a shell.

## Alternatives considered

- **A connection from the control plane (pgx, a Redis client):** a port or tunnel per database,
  drivers per engine in the server, and credentials leaving the container. Rejected for now; it
  would be faster for very large results.
- **A hosted admin tool (Adminer, pgweb, RedisInsight) as a sidecar:** another service per database
  to secure and update, and a different design language.
- **`KEYS pattern`:** simple, and blocks a production Redis while it walks every key.

## Consequences

- MySQL, MariaDB and MongoDB use the same path (decision 7); the agent request is engine-neutral, so
  agents need no upgrade for them.
- Very large exports belong to backups or `servera connect`, not the browser.
- `scripts/db-browser-test.sh` covers every engine end to end.
