# 0038. Importing a Docker Compose file

- **Status:** Accepted
- **Date:** 2026-12-11

## Context

Almost every self-hosted app publishes a `docker-compose.yml`, and most people who move to a PaaS
have one for their own app. Servera could start a repository, an image, a database or one of a
handful of templates (ADR 0030); anything else meant recreating each service by hand, with its
image, port, variables and volumes, and wiring the database again.

Coolify and Dokploy run a Compose file as one unit with `docker compose up`: the stack works, but
its services are not services of the platform (no per-service deploys, scaling, domains or backups).
Railway imports a Compose file dropped on its canvas as separate services, images and volumes only.

## Decision

1. **A Compose file becomes ordinary services.** Each Compose service is a Servera service with its
   own deployments, logs, domain, scaling and backups. Nothing runs `docker compose`, and nothing
   ties the services to the file afterwards.
2. **Parsed by compose-go**, the library Docker Compose itself uses: interpolation with defaults
   and required values, YAML anchors, `extends` within the file, normalized ports, commands,
   volumes and resource limits. Services behind a profile are left out, as `docker compose up`
   leaves them out, and listed as such.
3. **From a paste, a file or a URL.** A URL is fetched by the control plane through the outbound
   guard (a GitHub page link becomes its raw file), at most 256 KiB. Files next to the Compose file
   (`.env`, `env_file`, build contexts, mounted files) are not there; what they would have given is
   asked for or listed.
4. **Preview before anything is created.** The server turns the file into a plan without side
   effects: every service with what it becomes, what it connects to, and what is not carried over.
   The dashboard draws the plan as the canvas will look, and the person changes the choices there
   (which services become managed databases, which get a domain or a TCP proxy, the variables).
   Import then creates what the preview showed, in one request.
5. **Databases become managed databases.** A service running an official Postgres, MySQL, MariaDB,
   Redis or Valkey, or MongoDB image whose version Servera offers becomes that database template:
   backups, point-in-time recovery, the browser, upgrades and high availability. Its credentials
   are carried into the template's variables (`POSTGRES_PASSWORD`, `MYSQL_ROOT_PASSWORD`…), so the
   apps that use them keep working, and the template's own volume path replaces the file's. Init
   scripts mounted from files are not carried. Each can be kept as a plain container instead.
6. **Names stay reachable.** A service's slug is its Compose name, so `db:5432` in another service's
   variables keeps resolving on the private network; a name that is not a valid host name gets an
   alias that is.
7. **What maps to what:**

   | Compose | Servera |
   |---|---|
   | `image` | image source |
   | `build` | a service without a source, to connect to its repository |
   | `environment` | variables; a value equal to a managed database's credential becomes a reference to it (`${{db.POSTGRES_PASSWORD}}`) |
   | `${VAR}` without a value | asked for, with *Generate* for secrets |
   | `ports` (published) | a domain for an HTTP port, a TCP proxy offered for a database or other TCP port |
   | `expose`, the image's exposed port | the service's port |
   | named or anonymous `volumes` | volumes at the same paths |
   | bind mounts of directories | volumes at the same paths, starting empty |
   | `command`, `entrypoint` | start command; `command` keeps the image's entrypoint, read from the registry |
   | `deploy.replicas`, `deploy.resources.limits` | replicas, CPU and memory limits |
   | `restart` | restart policy |

8. **Never silent.** Everything else (bind-mounted files, the Docker socket, `network_mode`,
   `privileged`, `cap_add`, `devices`, `secrets`, `configs`, healthcheck commands, `depends_on`
   conditions…) is listed under the service it belongs to as not carried over, with what to do
   instead where there is something.

## Alternatives considered

- **Running the file with `docker compose up`**, as Coolify and Dokploy do: faithful, but the
  services would be outside Servera's model, without per-service deploys, scaling, domains,
  backups, standbys or moves between servers.
- **Writing a parser:** Compose's interpolation, merge and normalization rules are large and
  change; compose-go is the reference implementation, Apache-2.0.
- **Keeping database images as plain containers:** simplest, but it gives up the backups and
  recovery that are the reason to run a database on Servera.

## Consequences

- Templates can become Compose files too: the catalog's apps then come through this importer, and
  a template is a Compose file with a little metadata.
- A Compose service that needs a file mounted into it (an `nginx.conf`) needs that file in its
  image or in a variable; the preview says so.
- An imported database's data starts empty, as a new database does. Data comes along through the
  Railway importer's copy ([ADR 0025](0025-moving-from-railway.md)) or a dump restored from the
  database's Backups tab.
