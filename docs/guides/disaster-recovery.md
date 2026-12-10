# Disaster recovery

This runbook brings a Servera installation back on a **new server** after the old one is lost.
Practice it once before you need it.

## What you must have kept outside the server

| Item | Where it comes from | Why |
|---|---|---|
| `/opt/servera/.env` (at least `SERVERA_SECRET_KEY`) | the installer created it | decrypts every variable in the control-plane database |
| The **recovery key** (`AGE-SECRET-KEY-1…`) | Settings → Backups → Recovery key | decrypts off-site backups |
| Access to the off-site storage | your Storage Box / S3 account | holds the encrypted backups |

Without `SERVERA_SECRET_KEY`, the configuration can be restored but variable values (passwords, API
keys) cannot be decrypted and must be entered again. Without the recovery key, off-site backups
cannot be decrypted at all.

## Off-site layout

```
<prefix>/control-plane/<time>-<id>.dump.age            control-plane database (daily, 14 kept)
<prefix>/backups/<environment>/<service>/<file>.age     database backups (logical and base)
<prefix>/wal/<environment>/<service>/<segment>.age      Postgres WAL for point-in-time recovery
```

## Steps

1. **Provision** a new Ubuntu server and point DNS at it (dashboard and wildcard app domain).
2. **Install Servera** with the same domains ([installation](installation.md)). Do not open the dashboard yet.
3. **Restore the secrets:** replace the new `/opt/servera/.env` values `SERVERA_SECRET_KEY` and
   `SERVERA_NODE_TOKEN` with the saved ones (keep the new `SERVERA_DB_PASSWORD`).
4. **Restore the control-plane database** (newest dump):
   ```bash
   # on your laptop or the new server, with age installed
   age -d -i recovery-key.txt -o control-plane.dump <time>-<id>.dump.age
   cd /opt/servera
   docker compose stop servera-server servera-agent
   docker exec -i servera-db pg_restore -U servera -d servera --clean --if-exists --no-owner < control-plane.dump
   docker compose up -d
   ```
5. **Sign in** with your old account. Projects, services, variables and domains are back; the node
   shows as `local`. Services have no running deployment yet.
6. **Restore each database** in a new service: open the database → Backups → Point-in-time recovery,
   choose the latest time (or a known-good one). Servera reads base backups and WAL from off-site
   storage. For MySQL/MongoDB, create the service and restore the newest logical backup.
7. **Restore each bucket**: open it → Bucket → **Restore from copy**. The bucket is created again
   with the same name and a new key, its objects come back from the off-site copy, and the services
   that use it are redeployed with the new key ([buckets](buckets.md)).
8. **Redeploy the apps** (each builds from its last commit). Point app variables at the restored
   databases if their names changed.
9. **Verify**, then remove the empty original database services.

## Recovery objectives (single server)

| | Postgres | MySQL / MongoDB / Redis |
|---|---|---|
| Data loss (RPO) | about 1 minute (WAL shipping interval) | up to the backup schedule: a day by default, an hour when hourly ([how often](backups.md#how-often)) |
| Time to recover (RTO) | server provisioning + install + restore time; minutes for small databases | same |

A synchronous standby on a second server ([high availability](high-availability.md)) reduces
Postgres data loss to zero: no acknowledged commit is lost when the database's server is.
