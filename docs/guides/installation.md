# Installing Servera on a server

Servera runs on one Ubuntu server to start with; more nodes can be added later.

## Requirements

- Ubuntu Server **24.04 LTS or 26.04 LTS**, amd64 or arm64, a fresh install is best
- 2 GB RAM minimum (production: as much as your apps need, plus ~1 GB for Servera)
- 20 GB free disk minimum
- Ports 80 and 443 reachable from the internet, root access over SSH
- DNS (at your DNS provider):
  - `A`/`AAAA` record for the dashboard, e.g. `servera.example.com` → server IP
  - wildcard record for apps, e.g. `*.apps.example.com` → server IP

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/tayfunerbilen/servera/main/scripts/install.sh -o install.sh
less install.sh   # read it first
sudo bash install.sh --panel-domain servera.example.com --apps-domain apps.example.com --email ops@example.com
```

> Until the repository is published, copy `scripts/install.sh` to the server and pass
> `--repo <url-of-your-clone>` (and `--ref <branch>`).

The installer is idempotent. It:

1. checks the OS version, architecture, memory, disk, ports and DNS;
2. installs Docker Engine from Docker's official repository and sets `live-restore` (containers keep
   running while Docker itself restarts or upgrades), log rotation and address pools for many
   private networks;
3. enables unattended security upgrades and a firewall that allows only SSH, HTTP and HTTPS
   (skip with `--no-firewall`);
4. writes `/opt/servera/.env` with freshly generated secrets (mode 600) and keeps it on upgrades;
5. builds the Servera images from source and starts the stack;
6. waits until the control plane is healthy.

Open `https://servera.example.com` right away and create the owner account: the first visitor
becomes the owner.

## After installing: four things to do

1. **Back up `/opt/servera/.env` outside the server.** `SERVERA_SECRET_KEY` decrypts every variable.
2. **Settings → Backups:** add off-site storage (a Hetzner Storage Box over SFTP, or S3-compatible
   storage). See [backups](backups.md).
3. **Settings → GitHub:** create the GitHub App so private repositories build and pushes deploy
   instantly ([GitHub](github.md)).
4. **Save the recovery key** shown on the Backups section. Off-site backups are encrypted with it; it is
   the one thing you need to restore them on a brand-new server.

## Files and directories

| Path | Contents |
|---|---|
| `/opt/servera/.env` | configuration and secrets |
| `/opt/servera/compose.yaml`, `caddy.json` | stack definition (replaced on upgrade) |
| `/opt/servera/src` | source used to build the images |
| `/var/lib/servera/backups` | local backups (off-site copies are separate) |
| Docker volumes `servera-*` | control-plane database, certificates, build cache, CLI uploads (`servera-server-data`, kept 14 days) |
| Docker volumes `servera-vol-*` | your services' volumes |

## Upgrading

`sudo /opt/servera/upgrade.sh --version <tag>` (or the installer again with `--version <tag>`):
the control-plane database is backed up first and the upgrade rolls back automatically if the new
version is not healthy. See [Upgrading Servera](upgrading.md).

## Uninstalling

`docker compose -f /opt/servera/compose.yaml down` stops Servera but keeps every volume and backup.
Deleting data is deliberately a manual step: remove the `servera-*` volumes, the containers labelled
`dev.servera.managed=true`, `/opt/servera` and `/var/lib/servera` yourself after taking final backups.
