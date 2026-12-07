# 0007. Data durability

- **Status:** Accepted (staged rollout)
- **Date:** 2026-12-07

## Context

"No data loss" is a top product principle. No open-source competitor offers point-in-time recovery,
replication or failover for its one-click databases; the most common real-world data loss is simply
that no backup schedule was configured.

## Decision

Layered, on by default:

| Layer | What | Status |
|---|---|---|
| 1 | Daily logical backups for every database template, 14-day retention | ✅ shipped |
| 2 | Manual backup, one-click restore with sha256 verification and an automatic safety backup before restore | ✅ shipped |
| 3 | Final backup before deleting a database or project; abort the delete if it fails; soft delete | ✅ shipped |
| 4 | Atomic backup writes (temp file, fsync, link; never overwrite) | ✅ shipped |
| 5 | Off-site copies (S3-compatible / SFTP e.g. Hetzner Storage Box), encrypted with `age`, retried until uploaded | ✅ shipped |
| 6 | Continuous WAL archiving + point-in-time recovery for Postgres (built-in `archive_command` + `pg_basebackup`, shipped by the agent; restores into a new service) | ✅ shipped |
| 7 | Automated restore drills that restore the latest backup into a scratch container and verify it | M6 |
| 8 | Synchronous standby on a second node (RPO 0); Patroni + etcd automatic failover with 3+ nodes | M6/M13 |
| 9 | Volume snapshots and incremental replication (ZFS send/receive) for non-database volumes | M6/M13 |
| 10 | Control-plane database: daily dump, 14 kept, encrypted off-site copy; documented and tested restore ([disaster recovery](../guides/disaster-recovery.md)) | ✅ shipped |

Implementation note: we use Postgres' own archiving and `pg_basebackup` instead of WAL-G so the
official Postgres image works unchanged and the agent owns encryption and upload for every backup
kind. WAL-G stays an option for very large databases.

We document honestly what each setup guarantees: a single node with WAL archiving can lose the last
seconds of writes if the disk dies; zero loss needs a synchronous replica on another machine.

## Consequences

- Backups consume disk; retention is per service and enforced by the scheduler.
- The UI must make backup state visible (last successful backup, failures alert).
