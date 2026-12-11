# 0039. Removing the data of deleted volumes

- **Status:** Accepted
- **Date:** 2026-12-11

## Context

Deleting a volume, or the service, environment or project it belongs to, only marked its record
deleted. The Docker volume, and every file in it, stayed on the server for good. The guide said the
opposite ("everything at its path goes with it"). A long test that creates and deletes projects
filled 73 GB of a server's disk with 273 such volumes in two days; on a real installation the same
happens more slowly, every time a database or an app with a volume is deleted.

A move between servers had the same gap: the copy on the old server was kept so that moving back
could overwrite it rather than copy into nothing, and was never removed.

Removing data is the one thing that cannot be undone, so how it is decided matters more than how
it is done.

## Decision

1. **A day of grace.** A deleted volume's data stays on its server for
   `SERVERA_VOLUME_GC_GRACE` (24 hours by default) after the deletion. In that window an
   administrator can still copy it out by hand (`docker run -v servera-vol-<id>:/data ...`). The copy
   a move leaves on the old server goes 24 hours after the move.
2. **The control plane names what to remove; the agent removes only that.** Every hour the control
   plane lists, per server, the Docker volumes due (`volume_gc`), and the agent removes those
   names and nothing else. The image collection (ADR 0031) works the other way round, with a list of
   what to keep; for data that is not safe enough: a control plane that lost its records, or one
   pointed at the wrong database, would empty every server. Here it can at worst name a volume it
   believes deleted.
3. **Docker is the last guard.** The agent removes without force, so Docker refuses a volume any
   container (even a stopped one) still mounts; the refusal is reported and the volume stays, to be
   tried again an hour later. Names that are not Servera volumes (`servera-vol-<uuid>`) are refused.
4. **Each copy is recorded.** `purged_at` records that a deleted volume's server no longer holds
   it; `moved_from_node` is cleared once the old server no longer holds the copy. A volume the
   server reports it never had counts as removed. An agent without the `volume-gc` feature is
   skipped until it is upgraded.
5. `POST /api/v1/system/volume-gc` (installation owner) runs the collection now and says what each
   server freed, for an administrator who needs the space before the hour comes round.

Backups are not touched: a database's backups stay where they are when the database is deleted, as
before.

## Consequences

- Disk space comes back a day after a deletion, without anyone doing anything.
- Upgrading removes, within the first hour, every volume deleted more than a day before, on every
  server: possibly a lot of data at once. That is what deleting them promised; the upgrade notes
  say so.
- A volume deleted by mistake can be recovered by hand for a day, not later. There is no restore
  button: a deleted service's settings are gone too, and bringing a volume back without them would
  be a half measure.
- Moving a service back to a server more than a day after it left copies the whole volume again
  instead of overwriting the stale copy; the result is the same.
