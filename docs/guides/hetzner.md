# A production server on Hetzner

The path from ordering a Hetzner dedicated server to the first project running on it. The general
steps are in [Installing Servera](installation.md); this guide adds what is specific to Hetzner and
to moving projects in production. Why this server: [ADR 0001](../adr/0001-hosting-provider.md).

## 1. Order

- **Server:** [AX42 configurator](https://www.hetzner.com/dedicated-rootserver/ax42/configurator/),
  type AX42-1, Ubuntu 26.04 LTS, Falkenstein, Primary IPv4. At the login step choose **Public key**
  and paste your `~/.ssh/id_ed25519.pub`: no password is ever sent by email, and the installer turns
  password login off.
- **Off-site backups:** a [Storage Box](https://www.hetzner.com/storage/storage-box/) BX11 in
  **another location** than the server (Helsinki for a server in Falkenstein).

Hetzner shows prices without VAT; Robot adds VAT according to the account's address.

## 2. First login: check the disks

```bash
ssh root@<server-ip>
cat /proc/mdstat
lsblk
```

Hetzner installs its images with software RAID 1 over both disks: every array shows `[2/2] [UU]`. If
there are no `md` arrays, reinstall before anything else: Robot → the server → **Rescue** →
activate (Linux, your key) → **Reset** → `ssh root@<server-ip>` into the rescue system → run
`installimage`, choose Ubuntu 26.04, keep `SWRAID 1` and `SWRAIDLEVEL 1`, save, reboot.

## 3. DNS

At the DNS provider (Cloudflare here), with **DNS only** (grey cloud) for now:

| Type | Name | Value |
|---|---|---|
| A | `servera` (the dashboard, e.g. `servera.example.com`) | server IPv4 |
| A | `*.apps` (generated app domains) | server IPv4 |
| AAAA | both of the above | server IPv6 (Robot → the server → IPs) |

The edge requests certificates when a name is first visited, so these must resolve to the server
before the dashboard is opened.

## 4. Install

Take the newest release from the [releases page](https://github.com/tayfunerbilen/servera/releases)
(a release candidate such as `v0.1.0-rc.3` until the first final release), read its `install.sh`,
and run it with that version:

```bash
VERSION=vX.Y.Z   # the release you chose
curl -fsSLO https://github.com/tayfunerbilen/servera/releases/download/$VERSION/install.sh
sudo bash install.sh --version $VERSION --panel-domain servera.example.com \
  --apps-domain apps.example.com --email ops@example.com
```

The images come from the public registry (`ghcr.io/tayfunerbilen/servera-*`); `--registry-user` and
`--registry-token` are only for a private mirror. A server without access to the registry can
install from an image bundle built on another machine and copied over
(`--images servera.tar --version vX.Y.Z`, see [Installing](installation.md#servers-without-internet-access-or-a-public-address)).

The installer hardens the host (firewall, unattended security upgrades, SSH keys only), sets up the
hourly disk health check ([Disks](disks.md)), and prints the **setup token**.

## 5. The first ten minutes

1. Open `https://servera.example.com`, create the owner with the setup token. The welcome steps
   that follow cover the items below; anything skipped stays on Projects as a checklist.
2. **Settings → Backups:** off-site target = the Storage Box over SFTP, port 23 (enable SSH support
   on the Storage Box in Robot first; a sub-account limited to one folder is best). Pin the host key
   as the [backups guide](backups.md#off-site-storage) shows.
3. **Settings → Backups → Recovery key:** reveal it and store it in a password manager, not on the
   server.
4. **Settings → Cloudflare:** a token for the zones you serve, so domains are set up from the
   dashboard ([Domains](domains.md#setting-up-with-cloudflare)).
5. **Settings → Notifications:** add a channel (Telegram, email, Slack…) and send a test. Disk, RAID,
   memory and offline alerts go there.
6. **Servers:** the node shows "RAID 1 healthy · 2 disks OK" within an hour.

## 6. Move projects

One project at a time, least critical first:

1. **Import from Railway** (with "Copy the database data too"): every environment,
   service, variable and domain comes along ([guide](import-from-railway.md)).
2. **Check** each service on its generated `*.apps` address. Variables that point at public
   addresses still reach Railway until DNS moves; see the import guide.
3. **Move the domains**, one at a time ([Domains](domains.md)): **Set Up with Cloudflare** on each,
   then wait for Live. Move Back returns a domain to Railway in seconds if anything is wrong.
4. **Keep the Railway project** for a few days as the way back, then remove it there.
