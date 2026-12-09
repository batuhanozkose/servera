# High availability for Postgres

A Postgres database can have a **standby**: a copy on another server that follows it as it changes.
If the database's server is lost, one confirmed click makes the standby the database, under the
same name, address and variables, so apps reconnect on their own. Design:
[ADR 0032](../adr/0032-postgres-high-availability.md).

> Comes with the first release after v0.1.0-rc.6. Every server must run that release.

It needs a second server ([Several servers](multi-node.md)). With one server, the protection is
backups: see [Backups](backups.md) and [Disaster recovery](disaster-recovery.md).

## Adding a standby

The database → Settings → Database → **High availability** → **Add Standby** (installation owner).
Servera:

1. gives the database a replication role with a generated password, allows it in `pg_hba.conf`, and
   creates a replication slot whose kept write-ahead log is capped at 10 GB, so a standby that is
   gone can never fill the database's disk. Nothing restarts.
2. creates `<name>-standby` on the least loaded other server, with the database's exact image and
   settings, copies the database there (`pg_basebackup`) and has it follow the database.

The standby is a service of its own on the canvas: read-only (you can browse and query it), with no
backups or restore drills (it is a copy; the database has them). It runs in its environment only.

## In sync

While the standby follows, **every commit waits for it** (synchronous replication), so a takeover
loses no committed write. When the standby stops following (its server is gone, the network between
them drops), the database's own server notices within about 10 seconds and stops waiting: commits
that were waiting complete, and the database keeps working on its own. Once the standby follows
again for 10 seconds, commits wait for it again. The database page says which it is, and how far
behind the standby is.

## When the database's server is lost

The database page shows **<server> is lost**, once the server has been gone for longer than a
restart (about 75 seconds after it lost power: 45 for the control plane to notice, then 30 more), and
offers **Make the Standby the Database**. Type the database's name to confirm.

**Only do it if that server is really off.** If it is running but cut off from the others, the
database there keeps taking writes from whatever reaches it, and those writes are lost: two
databases must never take writes at once, and Servera cannot tell from outside whether a server is
dead or only unreachable. That is also why, with two servers, it asks you instead of deciding.

Then Servera:

1. promotes the standby (it stops following and takes writes) and clears what tied it to the old
   database;
2. gives the standby's data to the database: the database now runs on the standby's server, with its
   usual image and settings; its name, address and variables do not change;
3. keeps the lost server's data as a detached volume, `<name>-previous-<date>`. The High
   availability setting lists it with the command that removes it on its server
   (`docker volume rm servera-vol-…`) once you no longer need anything from it; Servera never
   removes it on its own;
4. takes a base backup on the new server as soon as the database runs there (it shows in the
   Backups tab with the trigger `failover`).

**Backups after a takeover.** Point-in-time recovery starts from a base backup and replays the WAL
archived after it. The previous base backups and the WAL archive were on the lost server; the new
server archives from the promotion on. The base backup in step 4 is what lets you restore to any
time after the takeover right away, instead of after the next daily base backup. To restore to a
time *before* the takeover you need those older files, which only an
[off-site copy](backups.md) still has.

Measured on the dev stack (`scripts/failover-test.sh`), with a client writing a row every 100 ms
through the database's name: after a power cut on the database's server, every commit the client was
told succeeded was in the promoted database, and the client wrote again 80 seconds after the power
cut, without a restart.

## When the lost server comes back

It does not start its old database: databases with a standby, and standbys, run with Docker's restart
policy `no`, so Docker does not start them after a power cut, and the agent starts only what the
control plane says runs there (measured: with `on-failure` or `always`, Docker starts the old
container on its own). Its old data stays, detached. To be protected again, **Add Standby**: a new
standby copies the database, on that server or another.

## Removing a standby

**Remove Standby** deletes the standby and its copy, drops the replication slot, and the database
stops waiting for it. The database does not restart.

## Not yet

- Restoring to a time before a takeover from the off-site copies (the old base backup and WAL, then
  the new timeline) is not tested yet.
- Automatic takeover with three or more servers (a majority decides; step 2b in the ADR).
- Changing the database's major version while it has a standby: remove the standby, upgrade, add a
  standby again.

## Tests

```bash
scripts/standby-test.sh    # copy, follow, read-only, sync and its fallback, fencing, removal
scripts/failover-test.sh   # power cut, promotion, no acknowledged commit lost, point-in-time
                           # recovery after the takeover, the old server back
```
