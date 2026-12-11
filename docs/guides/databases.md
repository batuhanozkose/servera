# Databases: versions, extensions, browsing

Every database's Settings → Version shows the release it runs and **how long that release is
supported**: the date its security fixes end, from the [version catalog](../adr/0029-pinned-images-and-version-catalog.md).
Six months before that date, and after it, the database is listed as needing attention, with the way
to upgrade. Newer images of the release it runs (patch releases) are found and offered as an update:
see [images](images.md).

## PostgreSQL versions and image

A new PostgreSQL database runs Servera's PostgreSQL image ([ADR 0027](../adr/0027-database-images.md)):
the official Debian-based image, unchanged, with the extensions people need from PostgreSQL's own
package repository. **Add → PostgreSQL** creates 18; search for "postgres 17" or "postgres 16" to
choose an earlier major (config as code: `postgres({ version: "17" })`).

A new database sorts text with PostgreSQL's builtin `C.UTF-8` collation (17 and 18; glibc's `C.UTF-8`
on 16): code-point order, which no operating system or image update can change, so text indexes
never need rebuilding after an update. To sort by a language, use an ICU collation where it matters:
`ORDER BY name COLLATE "tr-x-icu"`, or a column created with one. A database imported from Railway
keeps Railway's collation (`en_US.UTF-8`), so the imported app sorts as before.

A database keeps the image it was deployed with. When a newer Servera ships a newer build of the
same major, Settings → Database → **Version** offers **Update**: a change to deploy, with the same
data. Databases created before Servera shipped its own image keep running `postgres:18-alpine` until
they are rebuilt.

### Custom images

A database can run any image built on the official PostgreSQL image, keeping its entrypoint,
variables and data directory: Citus, ParadeDB, PGroonga, `timescale/timescaledb-ha`, or a team's
own build. Set it in Settings → Source → Image, or rebuild onto it (below).

Before a deployment stops the database for a new image, Servera runs the image once, without a
network and with the volume read-only, and refuses it when it cannot open the data. The database
keeps running as it was, and the deployment's detail says why:

| Refused when | Why |
| --- | --- |
| The image's major differs from the data directory's | PostgreSQL cannot open another major's files. Rebuild instead, which copies the data. An older major is refused outright. |
| The image would start in an empty directory while the volume holds a cluster elsewhere | Its `PGDATA` differs from the database's: the app would see an empty database. |
| The image is built on another libc (Alpine's musl or glibc) and the database sorts by a libc locale such as `en_US.utf8` | The two sort text differently, so text indexes would no longer match their data. A code-point collation (`C`, `C.UTF-8`, builtin) is safe on both. |
| A database uses an extension the image does not ship | Queries using it would fail after the switch. |
| The image does not set `PGDATA` | It does not keep the official image's contract. |

The start command is fitted to the image too. The libraries the image loads itself (from its
`postgresql.conf.sample` or its command, such as Citus's `citus`) stay first in
`shared_preload_libraries`. A declared extension's library is loaded when the image ships the
extension. A node running an older agent skips the check and says so in the build log.

## Rebuilds: another image, major or sorting

Settings → Database → **Version** shows what the database runs (version, image, sorting, size and
the free space on its volume) and **Rebuild…** moves it to Servera's image, to a newer major (16 to
18, for example) or to another sorting, with the same mechanism:

1. **Writes pause.** New transactions are read-only; sessions in the middle of a write are ended (their
   transaction rolls back), so nothing commits after the copy starts. Reads keep working.
2. **Every database is copied** into a new cluster, initialised by the new image in a directory of its
   own on the same volume (`/var/lib/postgresql/<major>/rebuild-…`): roles with their passwords, every
   database with its owner, settings, grants, extensions and data.
3. **Every table is counted on both sides.** If a count differs, or anything fails, the new directory
   is removed and the database is writable again, as it was.
4. **The database restarts on the new data** (a few seconds), and a base backup of the new cluster is
   taken right away, so point-in-time recovery covers it from the start.
5. **The previous data stays** until you **Finish**: **Roll Back** restarts the database on it, as it
   was at the switch (what was written since is lost). Finish removes it and frees the space; a
   rebuild left unfinished for a week is listed as needing attention.

The volume needs about the size of the data free (the Rebuild dialog says how much, and refuses when
there is not enough). A major can only go up: a dump loads into the same or a newer PostgreSQL.

**Onto a custom image.** Choose **Custom image** and give its reference (API: `{"image":
"citusdata/citus:14.2.0-pg17"}`). Servera pulls it and reads its major, which decides the version,
and refuses it before anything is copied when it is not a PostgreSQL image keeping the official
contract, is an older major or an older release of the same major (a dump can carry what only the
newer release knows, such as 17.12's column options), or lacks an extension a database uses.

**Sorting.** A rebuild sorts by code point (builtin `C.UTF-8`) unless the database sorts by a
language's rules (a glibc locale such as `en_US.UTF-8`, as Railway imports do), in which case you
choose to keep it. Databases on the Alpine image already sort by code point, whatever their locale
says (musl has no language rules), so the order is unchanged.

Each cluster has its own WAL: the previous cluster's archive and its off-site WAL stay under their
own prefix, and point-in-time recovery picks the base backup of the cluster that ran at the time you
ask for. For a very large database (hundreds of GB) the copy takes a while, during which writes wait;
plan it for a quiet hour.

## Extensions

Settings → Database → **Extensions** lists what is installed, then every extension the image
ships, by category (AI & search, Geography, Time series & analytics, Graph, Jobs & partitions,
Monitoring & tuning, Security, Foreign data, Languages & development, Data types), searchable.
Among them: pgvector, PostGIS (raster, topology, SFCGAL), pgRouting, H3, TimescaleDB (the Apache
edition), Apache AGE, pg_cron, pg_partman, pg_repack, pgaudit, hypopg, pg_hint_plan, pg_qualstats,
pg_stat_kcache, pg_wait_sampling, plpgsql_check, http, pg_ivm, RUM, orafce, ip4r, pgTAP, pg_uuidv7,
the MySQL, SQL Server and OGR foreign data wrappers, PL/Python and PL/Perl, and all of contrib.

Installed extensions are **declared** with the service (`database.extensions` in its settings,
`extensions` in `servera.ts`): after every deploy Servera creates the ones that are missing, so a
restored or recreated database gets them back.

- Most are created at once when you install them.
- Those marked **Loads at start** (pg_cron, TimescaleDB, pgaudit, pg_stat_statements, pg_qualstats,
  pg_stat_kcache, pg_wait_sampling, set_user) need PostgreSQL to load their library when it starts.
  Installing one is a change to deploy ("Extensions loaded at start" in the changes bar); deploy it,
  and Servera adds the library to the start command and creates the extension once the deployment is
  live. pg_cron runs its jobs in the service's database; TimescaleDB's telemetry is off.
- **Remove** drops the extension and takes it off the list; a library loaded at start leaves with
  the next deploy. PostgreSQL refuses to drop one a table still uses.

Extensions the image does not ship (Citus, PGroonga, pg_net, pgmq) need a custom image that has
them: see [Custom images](#custom-images) above.


Every database service (Postgres, MySQL, MariaDB, MongoDB, Redis and Valkey) has a **Database** tab
next to Overview. It works inside the
database's own container ([ADR 0026](../adr/0026-database-browser.md)): no port is opened and
nothing is installed on your computer. The sheet widens while the tab is open, so the data has room.

## Redis: Valkey or Redis itself

Two Redis databases are offered ([ADR 0027](../adr/0027-database-images.md)):

| | **Redis (Valkey)**, the default | **Redis** |
| --- | --- | --- |
| Image | Valkey's bundle, `valkey/valkey-bundle:9-alpine` (8 on request) | Redis's official image, `redis:8.2-alpine` (8.12 on request) |
| Modules | JSON, Search (with vectors), Bloom filters, LDAP | JSON, Search (with vectors), Bloom filters, **time series**, **vector sets**: built into Redis 8 |
| License | BSD-3-Clause | AGPLv3, or RSALv2 or SSPLv1 if you prefer either |
| Choose it when | almost always: every Redis client works with it | an app uses `TS.*` time series, vector sets, or another feature only Redis has |

Both speak the same protocol, get the same variables (`REDIS_URL`, `REDIS_PASSWORD`…), backups,
browser, Health view and TCP proxy with TLS, and run as their image's own user. AGPLv3 asks for
the source of changes made to Redis itself when it is offered over a network; Servera runs Redis
unchanged. 8.2 is Redis's long-term series (supported until 2030) and the default; 8.12 is the
newest.

- Dashboard: **Redis (Valkey)** or **Redis** in the Database palette (search a version: `8.12`).
- CLI: `servera add -d redis` adds Valkey, `servera add -d redis-official` adds Redis.
- Config as code: `redis()` is Valkey; `redis({ engine: "redis", version: "8.2" })` is Redis.
- A Compose file's `redis` or `redis/redis-stack` image becomes Redis, and a `valkey` image
  Valkey ([Compose import](compose.md)). A Railway project's Redis is imported as Redis of the same
  series, so its data copies across.

Settings → Database → **Version** shows the server, its image and the modules it loads. **Update**
moves a database to the newest image of its own family: an older Valkey to Valkey's bundle, a
Redis older than 8.2 to Redis 8.2. It is a change to deploy, with the same data. A database does not
move between families on its own: Redis cannot read the data Valkey 8 and later write.

Before a deployment stops the database for another image, the database compacts its data into one
snapshot (an AOF rewrite, as Valkey does on its own from time to time), and Servera checks the image
can load it, refusing it otherwise (the database keeps running, the deployment says why):

| Refused when | Why |
| --- | --- |
| The image's own `check-rdb` cannot read the snapshot on the volume | A server loads data written by the same or an older version of its own family: Valkey 8 cannot read Valkey 9's, and Redis cannot read Valkey's. |
| The database holds keys of a module (JSON documents, Bloom filters, search indexes) the image does not load | The server would not start on data of a type it does not know. Delete that data first, or keep an image with the module. |

A database started the way Servera used to start Valkey (the server itself, as root) moves to the
image's entrypoint on its next deploy, without a change to its settings.

## MySQL and MariaDB versions

**Add → MySQL** creates MySQL 9.7 LTS and **Add → MariaDB** MariaDB 12.3 LTS; search for "mysql 8.4",
"mariadb 11.8", "mariadb 11.4" or "mariadb 10.11" for an earlier LTS release (config as code:
`mysql({ version: "8.4" })`, `mariadb({ version: "11.8" })`). Only LTS releases are offered: MySQL's
innovation releases cannot go back to an LTS. Both use the same variables (`MYSQL_ROOT_PASSWORD`,
`MYSQL_URL`, `MYSQLHOST`…), as Railway's template does; MariaDB's image accepts them.

Settings → Database → **Version** shows the release and offers the next LTS release as an
**Upgrade…**: a change to deploy that upgrades in place. The deploy backs the database up first
(trigger `pre-upgrade`) and does not upgrade if that backup fails; the server converts the data
when it first opens it (MariaDB's system tables through `MARIADB_AUTO_UPGRADE`). There is no way
back from an upgrade: to undo one, restore the backup into a new database.

Check an upgrade's release notes for what it removes before you take it: MySQL 9.7 has no `MD5()` or
`SHA1()` functions any more, for example, so an app that calls them in SQL fails on it. This is why an
import from Railway keeps the series it ran (Railway's `mysql:8` becomes MySQL 8.4).

Before a deployment stops the database for another image, Servera reads which server last opened
the data (MySQL's `mysql_upgrade_history`, MariaDB's `mariadb_upgrade_info`) and refuses, with the
database left running:

| Refused when | Why |
| --- | --- |
| The image is MySQL and the data MariaDB's, or the reverse | Neither opens the other's files. Create a database of the other kind and copy the data. |
| The image is an older release than the data's (beyond a patch release) | MySQL does not start on it; MariaDB starts but does not support it. |
| A MySQL image more than one LTS release ahead (8.0 data on 9.7) | MySQL upgrades one LTS at a time: 8.0 to 8.4, then 9.7. |

## Browse, query and check

### Data

**Postgres.** The tables (and views) are on the left, grouped by schema, with an estimate of their
rows. The chosen table shows 50 rows a page with each column's name and type, the primary key
marked, NULL told apart from an empty value, and numbers aligned to the right. **Filter** adds
conditions (contains, is, is not, greater or less than, is NULL); clicking a column header sorts.

A row opens on the right with every value in full and JSON indented. In a table with a primary key,
**Edit** turns the values into fields, **Delete Row** marks it, and **+ Row** opens a new one. Changes
are *staged*: the grid shows them in blue ("2 changes to apply") until **Apply**, which saves them in
one transaction. Each change must still find its row by primary key, or nothing is saved and the
grid says which change no longer matches. Tables without a primary key are read-only here.

**MySQL and MariaDB.** The same grid, with the tables of every database but the server's own
(`mysql`, `sys`, the schemas), the app's database first. Row counts on the left are InnoDB's
estimates; the page counts exactly when that takes under three seconds. Binary values (`BLOB`,
`VARBINARY`) read as hex (`0x00FF`), `BIT` as a number and spatial values as text; these, and
generated columns, are not edited here. An `auto_increment` key can be left empty in a new row.
Each change must find its row, or nothing is saved: an update that changes nothing still counts
as its row, and a change that no longer finds one rolls the whole batch back.

**MongoDB.** The collections of every database but `admin`, `config` and `local`, grouped by
database, with their document counts. The chosen collection shows 20 documents a page as cards, in
the shell's notation (`ObjectId("…")`, `ISODate("…")`, `NumberDecimal("…")`), each a tree: objects
and arrays open and close (the first two levels start open, a longer one closed with how many it
holds), short lists of plain values stay on one line, a long text shows its start until **Show all**,
and values are coloured by kind; a card opens or closes every level at once and copies its `_id` (an
ObjectId's hex). Query results read the same way, and Query runs on the database being browsed. **Filter** takes a
filter the way the shell does (`{ status: "paid", total: { $gt: 10 } }`) and **Sort** a sort
(`{ _id: -1 }` for the newest first). **+ Document** inserts one,
and each card has **Edit** and **Delete**. Editing is Extended JSON (`{"$oid": "…"}`,
`{"$date": "…"}`), the form MongoDB reads back exactly; a document keeps its `_id`. A document
larger than 256 KB shows its `_id` and opens in full on request. Views are read-only.

**Redis.** Keys are found with `SCAN` and a pattern (`user:*`, `?` one character, `[^a]` any but
`a`), never with `KEYS`, which would block a busy server. Each key shows its type, a preview, when it
expires and its size; **Load More** continues the scan. A key opens with its value shown by type:
JSON indented, a hash or a sorted set as a table, a list with its indexes, a stream's latest entries,
an image as an image. Binary values say what they are ("PNG image · 14 KB") instead of showing
bytes. A string can be edited, any key can get an expiry or lose it, and **+ Key** creates one.

### Query

SQL for Postgres, MySQL and MariaDB (several statements run in one transaction; the last one's result
is shown, or how many rows it changed), one mongosh expression for MongoDB, run on the database
chosen beside it (`db.orders.find({ status: "paid" }).sort({ at: -1 })`, an `aggregate`, a
`countDocuments`; a cursor is read up to 200 documents), and a command for Redis
(`HGETALL session:9`, `SCAN 0 MATCH user:* COUNT 100`). ⌘↵ runs it. A statement PostgreSQL runs
only outside a transaction (`CREATE DATABASE`, `VACUUM`, `CREATE INDEX CONCURRENTLY`) runs on its own
when it is the only one. MySQL's `DELIMITER` is the client's command and does not run here.

Queries are **read-only** unless **Allow Writes** is on: PostgreSQL refuses a change in a read-only
transaction; MySQL and MariaDB run only statements that read (`SELECT`, `WITH`, `SHOW`, `EXPLAIN`,
`DESCRIBE`) and in a read-only transaction; a mongosh expression that calls a method that writes
(`insertOne`, `updateMany`, `drop…`, `$out`, `$merge`, `runCommand`) is refused before it runs; and a
Redis command that Valkey marks as writing or administrative is refused before it runs. With writes on, the editor is outlined in blue and **Back Up First** takes a backup in one
click. Writing needs a project admin and is recorded in the audit log (without the query). A query
stops after 30 seconds; a result larger than the browser takes is shortened and says so. The last 20
queries are kept in this browser under **History**.

### Health

Findings first, in words, each with its fix where there is one:

- Postgres: transaction ID age, queries running for more than 30 seconds (**Cancel Query**),
  connections idle in a transaction, connections near the limit, tables that need a vacuum
  (**Vacuum**), how many reads come from memory, indexes that are never used, and whether query
  statistics are on (**Turn On**).
- MySQL and MariaDB: queries running for more than 30 seconds (**Cancel Query**), connections near
  the limit, many reads missing the buffer pool, and tables without a primary key.
- MongoDB: operations running for more than 30 seconds (**Cancel Query**), connections near the
  limit, and a full WiredTiger cache.
- Redis: a failed snapshot or append-only write, memory near its limit and what happens there,
  refused connections, evicted keys, the share of key reads that find the key, fragmentation, and
  slow log entries.

Then the numbers: version and uptime, size, connections, transactions; for Postgres the slowest
queries (from `pg_stat_statements`), every table with its rows, data and index size, dead rows and
last vacuum, and the unused indexes with a copyable `DROP INDEX CONCURRENTLY`; for MySQL, MariaDB and
MongoDB the queries a second, the slow queries or the cache, and the largest tables or collections;
for Redis memory,
keys, clients, persistence, the most called commands and each database.

`pg_stat_statements` is loaded at start in Postgres databases created from now on. For an older one,
**Turn On** stages the change to its start command (blue, like any change); deploy it, then **Turn
On** again creates the extension.

### Settings → Database

**Credentials** (user, password shown on request, database; each copyable), **Password** (reset it in
the database and every service that uses it, see [database passwords](database-passwords.md)), and
for Postgres **Extensions** (above).

### API

All under `/api/v1/services/{id}/database/…?environment={env}`:

| Request | What |
|---|---|
| `GET tables` | tables and views (Postgres, MySQL, MariaDB), collections (MongoDB, `schema` is the database) |
| `GET rows?table=schema.name&offset&limit&sort&desc&filters&full` | a page of rows, `filters` a JSON list of `{c, op, v}` |
| `POST rows {table, changes}` | apply staged changes (`update`/`delete` by `key`, `insert`) |
| `POST query {query, write, database?}` | SQL (Postgres, MySQL, MariaDB), a mongosh expression on `database` (MongoDB), a command (Redis) |
| `GET health` | findings and statistics |
| `POST actions {action, table?}` | `vacuum`, `enable-statements`, `reset-statements` (Postgres); `cancel:<id>` (Postgres, MySQL, MariaDB, MongoDB) |
| `GET extensions`, `POST extensions {name, install}` | Postgres extensions |
| `GET databases` | MongoDB: the databases a query can run on |
| `GET documents?table=database.collection&filter&sort&skip&limit` | MongoDB: a page of documents, as relaxed Extended JSON |
| `GET document?table&id=<_id as Extended JSON>` | MongoDB: one document in full |
| `POST documents {table, op, id?, document?}` | MongoDB: `insert`, `replace` (by `id`), `delete` (by `id`) |
| `GET keys?pattern&cursor&limit`, `GET key?key=<hex>`, `POST key {op, key, value?, ttl?}` | Redis keys |
| `GET version` | what a Postgres runs, its rebuild targets and the latest rebuild |
| `POST rebuild {version, collation}` | start a rebuild (`collation`: `codepoint` or `keep`) |
| `POST rebuild/rollback`, `POST rebuild/finish` | Roll Back or finish a switched rebuild |
| `POST update-image` | stage the newer Servera image of the same major (applied by a deploy) |

