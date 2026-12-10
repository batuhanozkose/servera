# 0032. Highly available Postgres

- **Status:** Accepted (2026-12-09); step 2a built (2026-12-10); step 2b open
- **Date:** 2026-12-09

## Context

Step 2 of [ADR 0031](0031-surviving-a-node-loss.md). Stateless services now survive the loss of a
node; a database does not: its data is on one node's volume, and losing the node leaves it down
until the node comes back or a backup is restored elsewhere (minutes to hours, and point-in-time
recovery loses up to the last archived WAL segment, at most a minute).

Postgres already runs with `wal_level=replica` and archives WAL continuously, so a streaming standby
on another node is mostly configuration. The hard part is deciding **when to promote it**, safely.

### The constraint that decides the design

Promoting a standby is only safe when the old primary can no longer accept writes. Otherwise both
take writes (split brain) and committed data diverges with no way to merge it. A node that stopped
answering may be dead, or alive and only cut off: from outside, the two look the same.

Every safe automatic failover therefore needs a **majority** that can tell the old primary to stop,
or that the old primary itself consults before writing:

- Patroni keeps a leader lease in a consensus store (etcd, Consul): the primary demotes itself when
  it cannot renew the lease; the standby is promoted only after the lease expired. Railway runs it
  with 3 data nodes, 3 etcd members and 3 HAProxies.
- pg_auto_failover uses a separate monitor; with two data nodes and a monitor, the monitor is the
  third vote.

Servera's control plane runs on one node. With **two nodes**, the control plane's node plus one
other, there is no majority anywhere:

- If the primary runs beside the control plane and that node dies, nothing is left to promote the
  standby.
- If the primary runs on the other node and that node is only cut off from the control plane, the
  control plane cannot tell it from a dead one. Promoting the standby would be split brain unless
  the old primary stops writing on its own when it loses the control plane, but then losing the
  control plane's node also stops the database on the healthy node, which is worse than no HA.

So with two nodes, **automatic failover cannot be both safe and useful**. With three nodes (or two
and a small witness), it can.

## Decision

1. **A standby for every Postgres that asks for it** (Settings → Database → High availability), on
   another node: streamed from the primary over the mesh, synchronous while it is connected (no
   committed transaction is lost on failover), asynchronous while it is not (the primary never
   blocks waiting for a standby that is gone). Its lag is shown. It serves reads at
   `<name>-replica` if wanted.
2. **Two nodes: failover is one confirmed click.** When the primary's node is lost, the database
   page says so and offers **Promote the standby**, with what it knows (the standby's lag when the
   node was last heard from: zero while synchronous). The person confirms that the old node is
   really gone or switched off. The service's private address (ADR 0028) moves to the new primary,
   so clients reconnect to the same name. When the old node comes back, its old primary is
   stopped before it can start, kept as a volume until the person discards it, and a new standby
   is built from the new primary.
3. **Three or more nodes: failover is automatic**, with a lease: the primary's agent holds a lease
   granted by a majority of the nodes' agents (not the control plane alone), and Postgres is
   stopped from writing on its node when the lease cannot be renewed. The standby is promoted only
   after the lease has expired plus a safety margin. Losing the control plane's node then still
   fails over when the other two nodes are a majority. (Step 2b; it reuses everything from 1 and 2.)
   *Designed in [ADR 0033](0033-automatic-takeover.md)*, which narrows it: the majority decides,
   the control plane carries the takeover out, and the primary no longer stops waiting for its
   standby on its own.
4. **Backups and PITR follow the primary**: WAL archiving runs on whichever node is primary, and a
   promotion starts a new timeline that point-in-time recovery understands. *Built:* the base
   backups and the archive were on the lost node, so the promoted database takes a base backup as
   soon as it runs on its new node (trigger `failover`); recovery to any later time works from
   that node alone (`scripts/failover-test.sh`). Recovery to an earlier time needs the off-site
   copies: the old node's base backup and WAL, then the new timeline. The old node ships its WAL
   once a minute, so its last stretch never got off-site; the standby therefore archives the WAL it
   receives (`archive_mode=always`) into its own archive, pruned on every shipping round to what the
   database has not shipped yet (and emptied without off-site storage), and the promoted database
   ships it first. Recovery follows the newest timeline from the segment where its history file
   says it begins, including the last, unfinished segment before the takeover, which only the new
   timeline's copy has (`scripts/takeover-pitr-test.sh`).

### How it is built (step 2a)

- **The standby is a service of its own**, `<name>-standby`, shown on the canvas beside the
  database with a link to it: its own volume on another node, its own deployments, logs and
  metrics, reusing what every database has. It has no backups or restore drills of its own (it is a
  copy), and the database page shows it under High availability. Deleting the database deletes it.
- **Streaming:** the primary gets a replication role with a generated password and a physical
  replication slot, `servera_standby`, whose retained WAL is capped (`max_slot_wal_keep_size`), so a
  standby that is gone for good can never fill the primary's disk. The standby starts empty, takes
  `pg_basebackup` from the primary's private name (ADR 0028: the same name wherever the primary
  runs), and follows it with `hot_standby` on.
- **Promotion is a volume handover:** the standby is promoted (`pg_promote`), stopped, and its
  volume becomes the database's volume on that node; the database deploys there with its usual
  settings. The service, its name, address and variables do not change, so apps reconnect to the
  same name. The lost node's volume is kept, detached, as the database's previous data until the
  person discards it.
- **The standby follows the database** (image, start command, extensions): a deployment of the
  database that changes them deploys the standby first and waits for it, PostgreSQL's order for an
  update, before the database is stopped; if the standby cannot run them, the database's deployment
  fails and the database keeps running untouched. Going back to an older release of the same major
  (read from `postgres --version` of both images) deploys the database first. A control-plane loop
  (every 30 s) catches up what did not happen then: the standby's node was offline, the database
  was restored after a failed deployment. The standby's settings are recorded only once it runs
  them.
- **Settings a standby needs at least as high as its primary** (`max_connections`,
  `max_worker_processes`, `max_wal_senders`, `max_prepared_transactions`,
  `max_locks_per_transaction`): measured on PostgreSQL 18, a standby below its primary pauses replay
  and, restarted with its old values, does not start at all. The standby's start command therefore
  sets each, on every start, to the highest of the database's start command, the data directory's
  record (`pg_controldata`) and the database's values now (`SHOW` over the replication connection);
  higher is harmless. A value the database raises with `ALTER SYSTEM` and a restart pauses the
  standby until its next start: the same loop restarts a standby whose replay paused while the
  database has a higher value (one paused by hand is left alone).
- **Fencing on the way back.** Docker starts a container whose policy is `on-failure` again after a
  power cut (it counts the unclean stop as a failure), measured on the dev stack: `on-failure` and
  `always` came back on their own, `no` stayed stopped. A database with a standby, and its standby,
  therefore run with Docker's policy `no`, and the agent restarts them after a crash, but only while
  the control plane's desired state says they run there. A node that comes back after a promotion
  starts nothing of the old primary: its desired state no longer has it, and the agent removes it.
  The cost: after a reboot of the whole installation, such a database waits for the control plane.
  Databases without a standby keep `always`, which Docker starts after a reboot too.

### Alternatives

- **Patroni with etcd.** Proven, and what Railway runs. It needs three etcd members, so three
  nodes, for any failover at all; it brings its own configuration, REST API and restart logic
  next to Servera's agent, and every database container grows a Patroni process. Servera already
  places, starts, addresses and fences containers; a lease among its own agents does what etcd
  would do here, for the one thing it is needed for.
- **pg_auto_failover.** Needs a monitor that must itself not be a single point of failure.
- **Automatic failover with two nodes, decided by the control plane.** Rejected: split brain on a
  partition, or a stopped database when the control plane's node dies (above).

## Consequences

- With two servers, a database survives the loss of either node with one confirmed click and no
  lost transaction (while the standby was in sync), instead of a restore.
- Automatic failover needs a third server. The dashboard says so where it offers HA.
- A standby doubles the database's memory and disk on its node.
- Tests: a database under write load from long-running clients (scripts/client-matrix), a node
  frozen as in scripts/node-loss-test.sh, promotion, the old node returning and being turned into
  a standby, PITR across the new timeline, and that a returning old primary never accepts a write.

## Measured (step 2a)

- `scripts/standby-follow-test.sh`: from Servera's 18.7 image to the official 18.7 the standby went
  first, to 18.6 the database went first and the standby followed within a minute, back to 18.7 the
  standby went first, each time both on the same digest and in sync again; an image the standby's
  node could not pull failed the database's deployment with the database still in the same
  container, writable; `max_connections` in the start command reached the standby first;
  `max_worker_processes` raised with `ALTER SYSTEM` and a restart paused the standby, which the
  control plane restarted and which caught up 19 s after the restart; `pg_cron` was loaded on the
  standby too; with the standby's node frozen the database deployed alone, and the standby followed
  once back; once in step, nothing was written or deployed again.
- `scripts/takeover-pitr-test.sh`: with off-site storage unreachable for node 2's last two WAL
  segments, and node 2 then frozen, the promoted database shipped the complete one from the
  standby's archive with the new timeline's history; recovery to a time in it, from node 2's
  off-site base backup, had the row before and not the one after; recovery to a time in the last,
  unfinished segment before the takeover likewise.

On the dev stack, with node 2 frozen by `docker pause` (its processes, containers and WireGuard
stop; its connections stay open, as when a server loses power):

- `scripts/standby-test.sh`: enabling a standby left the database's container in place; 1000 rows
  copied, 500 new ones on the standby within a second; read-only; following again after the
  database restarted; with the standby's server frozen, a commit waited 8 s and then completed
  asynchronously, and commits waited for the standby again once it was back; a standby volume
  without `standby.signal` refused to start; a cloned environment had no standby; removing it
  dropped the slot and gave the database its restart policy back without recreating it.
- `scripts/failover-test.sh`: with the database on node 2 and a client on node 1 writing a row every
  100 ms through the database's name, promotion was refused while node 2 was connected, allowed 73 s
  after the power cut, and every one of the client's acknowledged commits was in the promoted
  database; the client wrote again 80 s after the power cut without restarting; node 2, back, did
  not start the old primary and kept its data as a detached volume; a new standby on node 2 followed
  the promoted database.
