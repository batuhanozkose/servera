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
- **Settings**: where it is mounted and in which service, which server keeps it, and its removal.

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

An app's volume can be deleted from its sheet once the app is stopped: everything at its path goes
with it, and the next deploy starts without it. A database needs its volume; it goes when the
database is deleted, and the database's backups stay where they are.
