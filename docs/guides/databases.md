# Browse, query and check a database

A Postgres or Redis (Valkey) service has a **Database** tab next to Overview. It works inside the
database's own container ([ADR 0026](../adr/0026-database-browser.md)): no port is opened and
nothing is installed on your computer. The sheet widens while the tab is open, so the data has room.

## Data

**Postgres.** The tables (and views) are on the left, grouped by schema, with an estimate of their
rows. The chosen table shows 50 rows a page with each column's name and type, the primary key
marked, NULL told apart from an empty value, and numbers aligned to the right. **Filter** adds
conditions (contains, is, is not, greater or less than, is NULL); clicking a column header sorts.

A row opens on the right with every value in full and JSON indented. In a table with a primary key,
**Edit** turns the values into fields, **Delete Row** marks it, and **+ Row** opens a new one. Changes
are *staged*: the grid shows them in blue ("2 changes to apply") until **Apply**, which saves them in
one transaction. Each change must still find its row by primary key, or nothing is saved and the
grid says which change no longer matches. Tables without a primary key are read-only here.

**Redis.** Keys are found with `SCAN` and a pattern (`user:*`, `?` one character, `[^a]` any but
`a`), never with `KEYS`, which would block a busy server. Each key shows its type, a preview, when it
expires and its size; **Load More** continues the scan. A key opens with its value shown by type:
JSON indented, a hash or a sorted set as a table, a list with its indexes, a stream's latest entries,
an image as an image. Binary values say what they are ("PNG image · 14 KB") instead of showing
bytes. A string can be edited, any key can get an expiry or lose it, and **+ Key** creates one.

## Query

SQL for Postgres (several statements run in one transaction; the last one's result is shown), a
command for Redis (`HGETALL session:9`, `SCAN 0 MATCH user:* COUNT 100`). ⌘↵ runs it.

Queries are **read-only** unless **Allow Writes** is on: PostgreSQL refuses a change in a read-only
transaction, and a Redis command that Valkey marks as writing or administrative is refused before it
runs. With writes on, the editor is outlined in blue and **Back Up First** takes a backup in one
click. Writing needs a project admin and is recorded in the audit log (without the query). A query
stops after 30 seconds; a result larger than the browser takes is shortened and says so. The last 20
queries are kept in this browser under **History**.

## Health

Findings first, in words, each with its fix where there is one:

- Postgres: transaction ID age, queries running for more than 30 seconds (**Cancel Query**),
  connections idle in a transaction, connections near the limit, tables that need a vacuum
  (**Vacuum**), how many reads come from memory, indexes that are never used, and whether query
  statistics are on (**Turn On**).
- Redis: a failed snapshot or append-only write, memory near its limit and what happens there,
  refused connections, evicted keys, the share of key reads that find the key, fragmentation, and
  slow log entries.

Then the numbers: version and uptime, size, connections, transactions; for Postgres the slowest
queries (from `pg_stat_statements`), every table with its rows, data and index size, dead rows and
last vacuum, and the unused indexes with a copyable `DROP INDEX CONCURRENTLY`; for Redis memory,
keys, clients, persistence, the most called commands and each database.

`pg_stat_statements` is loaded at start in Postgres databases created from now on. For an older one,
**Turn On** stages the change to its start command (blue, like any change); deploy it, then **Turn
On** again creates the extension.

## Settings → Database

**Credentials** (user, password shown on request, database; each copyable), **Password** (reset it in
the database and every service that uses it, see [database passwords](database-passwords.md)), and
for Postgres **Extensions**: the installed ones, then every one the image ships, searchable, with
**Install** and **Remove** (PostgreSQL refuses to remove one that a table still uses).

## API

All under `/api/v1/services/{id}/database/…?environment={env}`:

| Request | What |
|---|---|
| `GET tables` | Postgres tables and views |
| `GET rows?table=schema.name&offset&limit&sort&desc&filters&full` | a page of rows, `filters` a JSON list of `{c, op, v}` |
| `POST rows {table, changes}` | apply staged changes (`update`/`delete` by `key`, `insert`) |
| `POST query {query, write}` | a query (Postgres) or a command (Redis) |
| `GET health` | findings and statistics |
| `POST actions {action, table?}` | `vacuum`, `enable-statements`, `reset-statements`, `cancel:<pid>` |
| `GET extensions`, `POST extensions {name, install}` | Postgres extensions |
| `GET keys?pattern&cursor&limit`, `GET key?key=<hex>`, `POST key {op, key, value?, ttl?}` | Redis keys |

MySQL and MongoDB are next; until then use `servera connect`.
