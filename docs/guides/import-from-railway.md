# Import a project from Railway

Servera can recreate a Railway project from Railway's public API: services, their source and
settings, variables (with `${{…}}` references intact), shared variables, domains, volumes and
databases, and optionally their data. It **only reads** from Railway, with one opt-in exception:
copying database data adds a temporary TCP proxy to the Railway database and removes it again
(see below).

## What you need

- A Railway account token: <https://railway.com/account/tokens>. It is used for the import requests
  only and is never stored by Servera.
- If your repositories are private: the [GitHub App](github.md) installed on their owner (or
  `SERVERA_GITHUB_TOKEN`).

## Steps

In the dashboard: **Projects → Import from Railway**, paste the token, pick the project (all of its
environments are selected; untick any you do not want), review, then **Import and deploy**. Under the
hood:

1. **Preview.** `POST /api/v1/import/railway/projects {token}` lists your Railway projects and
   environments. `POST /api/v1/import/railway/plan {token, projectId, environmentIds?}` shows exactly what
   will be created, per environment, with variable *names* only, warnings, and a checklist.
2. **Import and deploy.** `POST /api/v1/import/railway {token, projectId, environmentIds?, deploy?, copyData?}`
   creates a new Servera project with the chosen Railway environments (default: all of them; the older
   `environmentId` picks one) and deploys every service in every environment, databases first
   (`"deploy": false` to only create them). With `"copyData": true` (the
   "Copy the database data too" option), the databases' data comes along too (below).
3. **Copy volume files** of apps by hand (see "What is not imported"); databases are copied by step 2 when you choose it.
4. **Check** each service on its generated `*.<your base domain>` address.
5. **Switch DNS** of your custom domains to the Servera server, one at a time
   ([Moving a domain from Railway](domains.md#moving-a-domain-from-railway)). Each domain shows
   **Points to Railway** until then, and its Set Up panel gives the record to create. Certificates are
   requested on the first HTTPS request after the switch.
6. Keep the Railway project running until you have verified everything, then remove it on Railway.

### Before the DNS switch: what talks to what

Imported variables keep their values, so an app configured with its public addresses
(`PUBLIC_API_URL=https://api.example.com`) still calls the **Railway** copy of that service until DNS
moves. That is what makes the switch seamless, but while testing it means a front end on Servera can
read from and write to the production back end on Railway. Point such variables at the Servera
services' generated domains (or their private `*.servera.internal` names) while you test, if that
matters.

## Copying database data

### During the import (recommended)

With **Copy the database data too**, for each Postgres, MongoDB and Redis database Servera:

1. waits until its own copy of the database runs;
2. adds a TCP proxy to the Railway database through Railway's API (an environment patch committed
   without redeploying anything), unless one exists already;
3. copies the database into Servera after a safety backup of the target, with the user, password and
   database name the import carried over: Postgres and MongoDB stream a dump over TLS
   (`sslmode=require` for Postgres); Redis is copied by **replication**: the Servera Valkey becomes a
   replica of the Railway Redis, takes a full copy (every key type, with its expiry) and is detached
   again. Railway's Redis 8 writes a newer snapshot format than Valkey reads by default, so the copy
   relaxes Valkey's `rdb-version-check` for its duration only. Railway's Redis proxy is plain TCP, as
   its own `REDIS_PUBLIC_URL` is;
4. removes the TCP proxy it added, whether the copy worked or not (if that fails, the log says where to
   remove it by hand);
5. restarts the Servera services that reference the database, so they see the data.

Progress is written to the database service's deployment log. The connection URL exists only in
memory during the copy; it is never stored or logged. While the proxy exists (usually under a minute),
the Railway database is reachable from the internet with its password.

### By hand, from a connection URL

For Postgres, MongoDB and Redis services, Servera can pull the whole database from a connection URL
(`redis://default:…@host:port` for Redis):

```
POST /api/v1/services/{id}/import-data?environment={env}
{"sourceUrl": "postgresql://postgres:…@…proxy.rlwy.net:12345/railway"}
```

On Railway, the URL is the database's `DATABASE_PUBLIC_URL` variable (it needs the TCP proxy enabled).
Servera first takes a **safety backup** of the target database, then replaces it with the source in
**one transaction**: the source's roles are created (with their password hashes, so apps that connect
as their own role keep working; roles that exist are left alone), the target's own schemas are
dropped, and the source is loaded with its owners and grants. The transaction is committed only once
the whole dump has arrived, so a failure anywhere leaves the target exactly as it was. A target that
already has the schema (an app's migrations ran first) is fine. The source URL is passed as an environment variable of the
command, never logged or stored. Stop writes on the source (or accept that later writes are not copied)
and repeat the import right before switching DNS.

Volume files of non-database services still have to be copied by hand (for example
`railway ssh` + `tar`), an automated volume copy is planned.

## Environments

Every Railway environment becomes a Servera environment of the same name; `production` (else the first)
is the project's main one. As on Railway, each environment keeps its own:

- **services**: a service that exists only in `development` on Railway exists only there in Servera too
  (it is not shown, and cannot be deployed, in `production`);
- **settings**, including the **branch**: an app on `main` in production and on `development` in
  development keeps both, and a push to each branch deploys only its environment;
- **variables, shared variables, domains and TCP proxies**, with references pointing at that
  environment's services (`${{Postgres-dev.DATABASE_URL}}`);
- **data**: each database is copied from its own Railway environment when you choose to copy data.

The canvas is laid out from the connections: a service sits below the services that use it, so apps
come first and the databases they share at the bottom. Railway's API does not expose its own card
positions, but its connection lines come from the same variable references, so the picture matches;
drag the cards wherever you like afterwards.

A generated domain outside the main environment gets the environment's name:
`<service>-<project>-<environment>.<base domain>`.

## How settings are mapped

| Railway | Servera |
|---|---|
| GitHub source (repo, branch, root directory, watch paths) | repository source, auto-deploy on |
| Docker image | image source |
| Postgres / Redis / MySQL / Mongo template images | Servera database templates (Postgres 18, Valkey, MySQL 8.4, MongoDB 8) with the **same user names, passwords and database names**, so connection strings stay valid |
| Builder `RAILPACK` / `DOCKERFILE` (+ path) / `NIXPACKS` | Railpack / Dockerfile / Railpack (with a warning) |
| `RAILWAY_DOCKERFILE_PATH` variable | Dockerfile build with that path (Railway uses it whatever the builder setting says) |
| Build, start and pre-deploy commands | same (multiple pre-deploy commands are joined with `&&`) |
| Health check path and timeout, restart policy and retries, replicas, cron, draining seconds | same |
| Variables and shared variables | same, references kept: `${{Postgres.DATABASE_URL}}`, `${{shared.X}}`, `${{VAR}}` |
| `RAILWAY_PRIVATE_DOMAIN`, `RAILWAY_PUBLIC_DOMAIN`, IDs and names | provided by Servera under the same names (plus `SERVERA_*`) |
| `<service>.railway.internal` private hostnames | resolve on Servera's private network; a Railway private name that differs from the service name (`precious-elegance`, `acmeapi`) is kept as an alias (`networking.aliases`) |
| Custom domains (+ target port) | custom domains |
| `*.up.railway.app` domains | a generated `<service>-<project>.<base domain>` domain |
| Volume mount paths | volumes |

## What is not imported (the plan tells you)

- **Volume files of apps** (not databases): Railway's API cannot read them. Copy them with
  `railway ssh` (it needs an SSH key registered on the Railway account) and `tar`, before switching.
- **Sealed variables**: Railway never reveals them; set them again in Servera.
- **Railway-only addresses**: TCP proxy host/ports (proxies are recreated with new ports, see [TCP proxies](tcp-proxy.md)), static egress IPs.
  Variables that name a `*.up.railway.app` domain of a service in the same environment
  (`VITE_API_URL`, a CORS list) are rewritten to that service's Servera domain; the plan's warnings
  list them. Those addresses stop working when the Railway project goes away, and until then they would
  send the copy's traffic to Railway.
- **Not yet supported settings**: app sleeping, multi-region placement, CDN/edge rules.
  Each one appears as a warning on the service it affects.
- PR environments are skipped (they come and go with pull requests).
- **Canvas groups** (Railway's named groups of cards): not kept; the canvas is laid out from the
  connections instead.
- **Railway database extras**: image auto-updates (`source.autoUpdates`), the high-availability
  conversion offer, volume size and usage alerts. Servera's database templates pin their images and
  take a daily backup of every database (14 days), which covers Railway's daily and weekly volume
  backup schedules.

## Note on Railway config files

Railway stops reading `railway.json` / `railway.toml` on 2027-01-01. Values from those files override the
dashboard at deploy time on Railway but are not part of the API data. Servera reads the same files at
build time with the same precedence ([config as code](config-as-code.md)), so an imported service keeps
behaving as it did; the build log lists any keys Servera ignores.
