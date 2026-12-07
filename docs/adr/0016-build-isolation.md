# 0016. Build isolation

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Builds run untrusted code (the repository's Dockerfile, Railpack's install and build steps) on the
same node as the agent, which holds the node token, the mesh key and backups in
`/var/lib/servera`. A security review found five ways a hostile repository could reach beyond its
own build:

1. Symlinks in the source were followed by the agent itself while preparing the build (the root
   directory, the Dockerfile, `railway.json`, and every file Railpack reads such as `Procfile`), so a
   symlink to a node file could turn its content into the image's start command.
2. The Git credential was sent in a global HTTP header, so a submodule on another host received it;
   the static `SERVERA_GITHUB_TOKEN` was also sent for repositories that are not on GitHub.
3. All builds shared one cache namespace: a `RUN --mount=type=cache` (or Railpack's caches) could
   read and poison another service's dependency cache.
4. A `# syntax=` line hands the whole build to a frontend image of the author's choice, which can
   use any cache mount on the builder.
5. BuildKit listened on TCP without authentication on the control plane's network, and RUN steps
   shared that network: a build could reach the database, the agent and BuildKit's own API
   (including other builds' history and build arguments).

## Decision

- **Escaping symlinks are removed** after checkout or upload, before anything reads the source:
  every symlink that resolves outside the source is deleted and named in the build log. Links
  inside the source and dangling links (nothing can be read through them, such as `/app/...` paths
  that only exist in the image) stay. The root directory and the Dockerfile are resolved and must
  stay inside the source.
- **Credentials are scoped:** the header is configured for `https://<host>/<owner>/` only, only
  HTTPS remotes are allowed for the repository and its submodules (`protocol.allow=never`,
  `protocol.https.allow=always`), the control plane never sends a GitHub token for another host, and
  repository URLs with embedded credentials are rejected.
- **Caches are per service:** Railpack's cache key is `servera-<service id>`, and every Dockerfile
  cache mount gets an id under the same prefix (an explicit `id=x` becomes
  `servera-<service id>/x`). The rewritten Dockerfile goes to BuildKit from a separate directory; the
  source is untouched.
- **Only the built-in Dockerfile frontend runs:** `# syntax=` lines are ignored (logged), by setting
  the frontend's `cmdline` attribute, which disables forwarding to another frontend image.
- **BuildKit is private to the agent:** it listens on a unix socket in a volume shared only with the
  agent, and runs on its own network `servera-build`, so RUN steps reach the internet but not the
  database, the agent or the control plane's internal names.

## Alternatives considered

- **Failing builds that contain escaping symlinks:** safer to reason about, but breaks repositories
  with absolute links meant for the image (`/app/node_modules/...`). Removing only links that
  resolve to an existing node path keeps those working.
- **Requiring users to prefix cache ids (Railway's approach):** pushes a security property onto every
  Dockerfile author and fails open when they forget. Rewriting is transparent.
- **A BuildKit daemon per build or per project:** the strongest isolation, but it loses caching across
  builds and costs a daemon start per build. Rootless BuildKit and per-build sandboxes stay on the
  hardening list for multi-tenant installations.
- **TLS client certificates for BuildKit over TCP:** more moving parts (CA, rotation) for no gain
  while the agent and BuildKit always run on the same host.

## Consequences

- Dockerfiles that need a newer or experimental frontend (`docker/dockerfile:1-labs`) get the
  frontend bundled with BuildKit (v0.35); BuildKit upgrades bring new Dockerfile features.
- Each service starts with a cold cache once, and services no longer share downloaded packages.
- The control plane's API port is published on the host for health checks, and Docker routes to
  published ports from any container. That is the same public API the edge serves, with the same
  authentication, so it gives a build nothing it could not get from the internet.
- `scripts/build-security-test.sh` checks all of the above against a running installation.
