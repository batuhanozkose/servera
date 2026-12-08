# Disks and RAID

A dedicated server keeps its data on its own disks, so a disk failure has to be noticed and handled
quickly. Servera watches two things on every node and alerts on both
([alerts](alerts.md#notification-channels-and-platform-alerts)):

- **RAID arrays** (Linux software RAID, `md`): read by the agent from `/proc/mdstat` every minute.
  An array with fewer active disks than it should have raises `node.raid_degraded`.
- **SMART**: the installer adds a host timer, `servera-disk-health`, that asks every disk for its own
  health once an hour (`smartctl`) and writes the result to `/var/lib/servera/host-health/smart/`.
  The agent reads it from there; it has no access to the disks themselves. A failing verdict,
  reallocated or pending sectors, NVMe media errors or critical warnings, or 90% of an SSD's rated
  wear raise `node.disk_failing`.

**Servers** shows the result per node: "RAID 1 healthy · 2 disks OK, 3% worn", or the problem in
words. On a cloud VM there is usually neither RAID nor SMART, and nothing is shown.

Run the check by hand with `sudo systemctl start servera-disk-health` and look at the raw state with
`cat /proc/mdstat` and `sudo smartctl -a /dev/nvme0`.

## When a disk fails (RAID 1)

The server keeps running on the remaining disk; nothing is lost yet, but one more failure would
lose everything since the last off-site backup. Act the same day.

1. **Check the backups.** Settings → Backups: the last off-site copy should be recent. Take one now
   if not (Settings → Backups → Back Up Now, and each database's Backups tab).
2. **Find the failed disk.** `cat /proc/mdstat` shows the missing member as `_` (`[U_]`), and
   `sudo mdadm --detail /dev/md2` lists which device is gone. Note the healthy disk's serial number:
   `sudo smartctl -i /dev/nvme0 | grep Serial`.
3. **Take the failed disk out of every array**, partition by partition (here `/dev/nvme1n1`):
   `sudo mdadm /dev/md0 -r /dev/nvme1n1p1`, and the same for each array in `/proc/mdstat`. If a
   partition still counts as active, mark it failed first with `--fail`.
4. **Ask the provider to replace it.** At Hetzner: Robot → the server → **Support** → "Drive
   failure", give the serial number of the **healthy** disk (so it is the one they keep) and pick a
   time. The swap takes about 30 minutes of downtime; apps stop and start again with the server.
5. **Copy the partition layout and add the new disk** (the new disk is `/dev/nvme1n1` here, the
   healthy one `/dev/nvme0n1`; check with `lsblk` first, getting this backwards erases the good disk):
   ```bash
   sudo sgdisk --backup=/root/parts.sgdisk /dev/nvme0n1
   sudo sgdisk --load-backup=/root/parts.sgdisk /dev/nvme1n1
   sudo sgdisk -G /dev/nvme1n1
   sudo mdadm /dev/md0 -a /dev/nvme1n1p1
   sudo mdadm /dev/md1 -a /dev/nvme1n1p2
   sudo mdadm /dev/md2 -a /dev/nvme1n1p3
   ```
   Repeat for every array in `/proc/mdstat`, matching partition numbers.
6. **Make both disks bootable**: `sudo grub-install /dev/nvme1n1` (BIOS) or, on UEFI, copy the EFI
   partition as Hetzner describes for your image.
7. **Wait for the rebuild.** Servers shows "recovery 37%"; the `node.raid_ok` alert arrives when every
   array is complete.

Hetzner's own guide: [Exchanging hard disks in a software RAID](https://docs.hetzner.com/robot/dedicated-server/raid/exchanging-hard-disks-in-a-software-raid/).

## When SMART warns

A disk with reallocated sectors or media errors usually keeps working for a while, but it is
wearing out. Make sure backups are current, then have it replaced as above at a convenient time.
An SSD that has used 90% of its rated endurance should be replaced before it reaches 100%.
