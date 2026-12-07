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

See [ADR 0016](../adr/0016-build-isolation.md); checked by `scripts/build-security-test.sh`.

- Symlinks that resolve outside the source are removed before the agent reads it; the root directory
  and Dockerfile must resolve inside it.
- Git credentials are sent only to `https://<host>/<owner>/` of the repository; submodules may only use
  HTTPS; repository URLs with credentials are rejected; GitHub tokens are never sent to other hosts.
- Build caches (Railpack and Dockerfile cache mounts) are per service.
- Only BuildKit's built-in Dockerfile frontend runs (`# syntax=` is ignored).
- BuildKit is reachable only through a unix socket shared with the agent and runs on its own network,
  so build steps cannot reach the database, the agent or BuildKit's API.

## Control plane

- Passwords: argon2id. Sessions and API tokens: random 256-bit, stored as SHA-256 hashes; tokens can
  be scoped to projects and a role ([API tokens](../guides/api-tokens.md)).
- Cookie sessions are `HttpOnly`, `SameSite=Lax`; state-changing requests also require a same-origin
  `Origin` header. Login is rate-limited.
- Variables and frozen deployment environments are encrypted with AES-256-GCM, bound to their row id.
- The audit log records who changed what, never secret values.

## Runtime

- Containers run with `no-new-privileges` and an init process; Servera only touches Docker objects
  labelled `dev.servera.managed=true`.
- Each environment has its own network; across nodes, the WireGuard mesh and per-environment firewall
  rules keep environments apart ([ADR 0009](../adr/0009-networking.md), [ADR 0011](../adr/0011-multi-node.md)).
- Agents authenticate with per-node tokens; the agent is the only component with the Docker socket.

## Known limits

- The control plane's API port is published on `127.0.0.1` for health checks; Docker routes to
  published ports from any container. It is the same authenticated API the edge serves publicly.
- BuildKit runs privileged (rootful). Rootless BuildKit or per-build sandboxes are planned for
  installations shared by mutually untrusting teams.
- Servera is designed for one organization per installation. Workspaces separate projects and roles,
  not hostile tenants on shared nodes.

## Reporting a vulnerability

Until `SECURITY.md` and a disclosure address exist, report privately to the repository owner rather
than in a public issue.
