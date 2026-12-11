# Volumes

A volume is storage that survives deploys and restarts: a database's data, or what an app writes to
a directory such as `/data`. A database gets one when it is created; an app gets one from Settings →
Storage → Add Volume, with the path to mount it at.

## The volume's sheet

The strip under a service's card on the canvas, and the row in its Settings → Storage, open the
volume in a sheet of its own:

- **Metrics**: how much it holds, over the last hour, 6 hours, a day or a week, and how much that
  changed over the window. Below, the disk of the server it is on: this volume, everything else on
  that disk, and what is free.
- **Backups** (an app's volume): whether and how often it is backed up, how the copy treats the
  running app, its backups, and Restore (below). A database's volume is backed up as the database,
  in the database's own Backups tab.
- **Settings**: where it is mounted and in which service, which server keeps it, and its removal.

## Backups

An app's volume (uploads, an n8n or Gitea data directory, a SQLite file) is backed up as a compressed
copy of its files ([ADR 0035](../adr/0035-volume-backups.md)), stored like a database's backups: on
the server that keeps the volume, checked with a SHA-256, and, with off-site storage set up (Settings →
Backups), encrypted and copied off the server.

- **On by default for new volumes**: every day, kept 7 days. Volumes made before this release stay
  off until you turn them on; their Backups tab says *Not backed up* with **Turn On**.
- **How often** (every day, every 6 hours, every hour, off) and **Keep for** (3 to 90 days) apply at
  once, no deploy needed. More than one a day are thinned after two days to one a day.
- **Back Up Now** takes one at any time, scheduled or not.
- **While the volume is copied**:
  - *Keep the app running* (default): no interruption. A file written during the copy may be copied
    half-written; the backup then names the files that changed ("1 file changed while copied:
    app.db").
  - *Pause the app*: its containers are frozen while the files are copied, so every file is as it was
    at one moment. Requests wait meanwhile. Choose it for SQLite and other single-file databases.
- **Restore** replaces the volume's contents with a backup. What the volume holds now is backed up
  first (*Before a restore*), the app stops while the files are put back and starts again after, on
  the same deployment. Owners, modes and times are kept; the archive's checksum is verified first,
  from the server's copy or the off-site one.

Each backup is a full copy: a volume of 20 GB kept 7 days takes about 7 times its compressed size on
the server, and off-site. Volume backups need agents from this release: a server with an older agent
says so (Settings → Updates → Upgrade Servers).

## Size

A volume has no size of its own to set: it is a directory on its server's disk and grows into that
disk's free space. Servera warns when a server's disk runs low (`node.disk_low`, see
[alerts](alerts.md#notification-channels-and-platform-alerts)), whatever fills it. To give a volume
more room, free space on that server or move the service to a server with more (below).

## Servers

A volume stays on the server it was created on. With more than one server, moving its service
(Settings → Scale → Server) copies the volume to the new server over the encrypted mesh, checked
before the service starts there ([multi-node](multi-node.md)).

## Deleting a volume

An app's volume can be deleted from its sheet once the app is stopped, and the next deploy starts
without it. A database needs its volume; it goes when the database is deleted, and the database's
backups stay where they are. Deleting a service, an environment or a project deletes its volumes.

The data of a deleted volume stays on its server for a day, then is removed and the space comes
back ([ADR 0039](../adr/0039-removing-deleted-volumes.md)). Within that day an administrator can
still copy it out on the server, by the volume's ID:

```bash
docker run --rm -v servera-vol-<volume-id>:/data -v "$PWD":/out alpine tar -czf /out/volume.tgz -C /data .
```

The day is `SERVERA_VOLUME_GC_GRACE` on the control plane. The collection runs every hour;
`POST /api/v1/system/volume-gc` (installation owner) runs it now and says what each server freed.
A volume a container still uses is never removed.
