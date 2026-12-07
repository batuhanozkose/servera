# 0015. Release images and safe upgrades

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

The installer built Servera from source on every server: slow, dependent on Node and Go
toolchains in the build, not reproducible between servers, and impossible once the repository
became private (the server cannot clone it without credentials). Upgrades restarted the stack
with new images; schema migrations are forward-only, so a broken new version could leave the
control plane neither on the new nor able to go back to the old version.

## Decision

1. **Release images.** A version tag (`v1.2.3`, `v1.2.3-rc.1`) runs `.github/workflows/release.yml`:
   tests, then multi-arch images (`linux/amd64`, `linux/arm64`; the Go and web stages cross-compile,
   only the final stages are per platform) pushed to `ghcr.io/<owner>/servera-server` and
   `servera-agent` with SBOM and provenance attestations, signed with cosign keyless (GitHub
   OIDC). Tags: `v1.2.3`, `v1.2` and `latest` for final releases. A GitHub release carries the CLI
   for Linux, macOS and Windows with `checksums.txt`, and the release is only published once its
   images exist.
2. **The agent image carries the stack definition** (`compose.yaml`, `node-compose.yaml`,
   `caddy.json`) and `upgrade.sh`, so a server needs only the registry, never the source.
3. **Upgrades go through `upgrade.sh`:** verify the new images are present, back up the control-plane
   database with `pg_dump` (checked with `pg_restore --list`, last 10 kept), switch the images,
   then wait until `/healthz` reports the new version and the agent has reconnected. If that does not
   happen within the timeout, restore the database from the dump and start the previous images.
   Worker nodes switch only the agent (`--agent-only`) and roll back the same way.
4. **Images are pinned by version in `/opt/servera/.env`** (`SERVERA_SERVER_IMAGE`,
   `SERVERA_AGENT_IMAGE`); the production compose files refuse to start without them.
5. **Building from source stays available** (`install.sh --build`) for development and forks.

## Alternatives considered

- **Keep building on the server** with a deploy key: slow upgrades, toolchains on production hosts,
  and every server builds something slightly different.
- **Down-migrations for rollback:** every migration would need a tested inverse; restoring the
  pre-upgrade dump is simpler and covers data changes a migration made.
- **Self-updating agents driven by the control plane:** convenient for many nodes; deferred until
  the scale-out milestone, `install.sh --join` / `upgrade.sh --agent-only` per node until then.

## Consequences

- While the repository is private, its packages are private too: servers log in to GHCR with a
  token that has `read:packages` (`install.sh --registry-user … --registry-token …`). After the
  open-source release, images become public and no token is needed.
- Rolling back restores the control-plane database to the moment before the upgrade: changes made
  in the dashboard during a failed upgrade (minutes) are lost; running apps and their data are not
  affected, because app data lives in the apps' own databases and volumes.
- `scripts/upgrade-test.sh` proves a good upgrade and an automatic rollback from a version that
  corrupts data and crashes.
