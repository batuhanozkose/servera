# Security model

What Servera protects, from whom, and how. Each control links to the decision or guide behind it.
Run the test scripts named here against a dev stack to check a control still holds.

## Trust boundaries

| Actor | Trusted with | Must not reach |
|---|---|---|
| Owner and members (dashboard, CLI, API tokens) | the projects their role and token scope allow | other workspaces, installation settings unless admin |
| Application code (running containers) | its own environment's network and volumes | other environments, the control plane's internals, the node |
| Build code (Dockerfile, Railpack steps, repository content) | its own source and its service's build cache | node files, other services' caches, the database, the agent, Git credentials for other hosts |
| Worker nodes (agent with a node token) | the workloads placed on them | other nodes' secrets, the control plane database |
| The internet | the public edge (dashboards, apps, TCP proxies) | everything else |

## Builds

See [ADR 0016](../adr/0016-build-isolation.md); checked by `scripts/security-test.sh`.

- Symlinks that resolve outside the source are removed before the agent reads it; the root directory
  and Dockerfile must resolve inside it.
- Git credentials are sent only to `https://<host>/<owner>/` of the repository; submodules may only use
  HTTPS; repository URLs with credentials are rejected; GitHub tokens are never sent to other hosts.
- Build caches (Railpack and Dockerfile cache mounts) are per service.
- Only BuildKit's built-in Dockerfile frontend runs (`# syntax=` is ignored).
- BuildKit is reachable only through a unix socket shared with the agent and runs on its own network,
  so build steps cannot reach the database, the agent or BuildKit's API.

## Control plane

- A fresh installation accepts the owner account only with the setup token the installer generates
  (`SERVERA_SETUP_TOKEN`), compared in constant time; without it the first visitor of a new server
  could claim it ([installation](../guides/installation.md)).
- The dashboard is served with a strict Content-Security-Policy (scripts only from its own files,
  no framing) and, over HTTPS, HSTS.
- Passwords: argon2id. Sessions and API tokens: random 256-bit, stored as SHA-256 hashes; tokens can
  be scoped to projects and a role ([API tokens](../guides/api-tokens.md)).
- Cookie sessions are `HttpOnly`, `SameSite=Lax`; state-changing requests also require a same-origin
  `Origin` header. Over HTTPS the cookie is `__Host-servera_session` (Secure, host-only, `Path=/`),
  so apps on sibling subdomains of the dashboard (`*.example.com` next to `app.example.com`) cannot
  set or overwrite it; `SameSite` alone does not separate them, as they count as the same site. Sessions expire after 30 idle days and at the latest 90 days after sign-in;
  expired ones are deleted daily.
- Sign-in is rate-limited per client address (taken from `X-Forwarded-For` only when the request
  comes from the edge proxy) and failed attempts per account, so guessing from many addresses is
  slowed too.
- CLI logins (device flow) require typing the code shown in the terminal; the approval page shows
  the requesting client, address and time. A code can be approved once.
- The backup recovery key and the backup destination can only be read or changed from a dashboard
  session; restricted tokens cannot see nodes or GitHub. See [API tokens](../guides/api-tokens.md).
- Rotating a node's token or removing the node disconnects its agent immediately. Uploaded source
  is served only to the node building it.
- Variables and frozen deployment environments are encrypted with AES-256-GCM, bound to their row id.
- The audit log records who changed what, never secret values.
- Outbound requests to user-chosen URLs (webhooks, notification channels, Git polling) refuse
  loopback, private, link-local and CGNAT addresses at connection time, ignore proxy variables and
  report errors without the URL's path ([alerts](../guides/alerts.md#private-and-local-receivers)).
  Webhooks follow no redirects.
- The Railway importer keeps the user's Railway token in memory only, for the import request and,
  when data copying is chosen, until the copy ends. The temporary TCP proxy it adds to a Railway
  database is removed whether the copy succeeds or not; the database URL is never stored or logged.
- GitHub webhooks are accepted only with a configured secret and a valid signature, and only for a
  full commit id.

## Object storage

See [ADR 0017](../adr/0017-object-storage.md); checked by `scripts/storage-test.sh`.

- Each bucket and environment has its own access key, limited to that bucket; there are no public
  buckets. Garage's admin API is reachable on the system network only.
- Deleting a bucket, its environment or project revokes the keys at once; data goes 48 hours later.
- Off-site copies of bucket contents are encrypted with the installation's recovery key.

## Runtime

- Health checks do not follow redirects (a redirect counts as healthy), so an app cannot point the
  agent at another address.
- Containers run with `no-new-privileges`, without the `NET_RAW` capability (no packet spoofing or
  sniffing on the environment network), with an init process and a limit of 4096 processes; Servera
  only touches Docker objects labelled `dev.servera.managed=true`.
- Traffic from containers to link-local addresses (cloud metadata services such as
  `169.254.169.254`) is dropped by the node firewall.
- The agent joins every environment network (for health checks); its only listener, the edge's
  on-demand TLS check, answers the edge alone.
- Each environment has its own network; across nodes, the WireGuard mesh and per-environment firewall
  rules keep environments apart ([ADR 0009](../adr/0009-networking.md), [ADR 0011](../adr/0011-multi-node.md)).
- Agents authenticate with per-node tokens; the agent is the only component with the Docker socket.

## Known limits

- The control plane's API port is published on `127.0.0.1` for health checks; Docker routes to
  published ports from any container. It is the same authenticated API the edge serves publicly.
- BuildKit runs privileged (rootful). Rootless BuildKit or per-build sandboxes are planned for
  installations shared by mutually untrusting teams.
- Installation administration (nodes, backups, GitHub, notification channels) belongs to the owner
  of any workspace. Before one installation serves several organizations, this needs a dedicated
  administrator flag.
- Servera is designed for one organization per installation. Workspaces separate projects and roles,
  not hostile tenants on shared nodes.

## Reporting a vulnerability

Until `SECURITY.md` and a disclosure address exist, report privately to the repository owner rather
than in a public issue.
