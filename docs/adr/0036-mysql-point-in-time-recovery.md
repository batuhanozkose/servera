# 0036. Point-in-time recovery for MySQL and MariaDB

- **Status:** Accepted
- **Date:** 2026-12-10

## Context

Postgres databases can be restored to any second since their oldest base backup (ADR 0007's WAL
archive). MySQL and MariaDB had only daily dumps: losing the server, or a bad `DELETE`, lost up to a
day of writes. Both servers write every change to their binary log (MySQL 8 and later by default;
MariaDB only when started with `--log-bin`), which is what a point-in-time recovery replays.

The official `mysql` image does not ship `mysqlbinlog`, the usual tool to turn binary logs back into
SQL. MariaDB's image ships `mariadb-binlog`.

## Decision

1. **Binary logs on.** MySQL has them by default. New MariaDB databases start with
   `--log-bin=binlog --server-id=1 --binlog-format=ROW --binlog-expire-logs-seconds=604800`; an
   existing MariaDB turns them on from its Backups tab, which stages that start command (deployed like
   any change).
2. **Dumps record where they are in the log.** With binary logs on, the daily dump runs with
   `--source-data=2` (MySQL) or `--master-data=2` (MariaDB): the file and position the dump is
   consistent with are written as a comment, read by the agent and kept with the backup.
3. **The log leaves the database every minute.** Each minute the agent rotates the binary log if it
   grew (`FLUSH BINARY LOGS`), copies every closed file into the server's backup directory with its
   SHA-256 and the time of its first and last event, and uploads it encrypted off-site when a target is
   set. Files are kept as long as the oldest dump they start from; the database keeps its own for 7
   days (MariaDB) or 30 (MySQL's default).
4. **A restore makes a new database**, as for Postgres: same image, same variables, on the source's
   server. The newest dump taken before the target time is restored into it, then the logs from the
   dump's position are replayed up to the target. The cut is computed by Servera from the log's event
   headers (a fixed binary format): it is the start of the first transaction that committed after the
   target second, so the restored data is exactly what was committed by then.
5. **Replaying.** MariaDB: `mariadb-binlog --start-position --stop-position … | mariadb`. MySQL, with no
   `mysqlbinlog` in its image: the files are placed as relay logs and the server's own replication SQL
   thread applies them, `START REPLICA SQL_THREAD UNTIL RELAY_LOG_FILE …, RELAY_LOG_POS …`, under
   another server id (a replica skips events with its own); replication is reset afterwards. The
   database applies its own log format, whatever its version writes.
6. **Before replaying, the source's newest changes are shipped** (when it is running), so a target a
   minute ago is reachable.

## Alternatives considered

- **Our own image with `mysqlbinlog`:** another image to build, sign and keep in step with MySQL's
  releases, for a tool the server's own applier replaces.
- **`mysqlbinlog` from MariaDB for MySQL logs:** MariaDB's tool does not read MySQL 8's newer events
  (compressed transactions, partial JSON updates).
- **A live replica as the archive:** recovery to a second needs the log either way, and a replica
  copies a mistake within a second.

## Consequences

- The restorable window starts at the oldest dump with a recorded position: databases dumped before
  this release, or with binary logs off, start being restorable at their next backup.
- Shipping every minute leaves up to about a minute of writes at risk when the server is lost, as
  for Postgres.
- `scripts/mysql-pitr-test.sh` restores MySQL and MariaDB to a second between two writes, across a
  log rotation, and checks a target beyond the shipped log is refused.
