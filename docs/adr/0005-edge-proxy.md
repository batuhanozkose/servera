# 0005. Edge proxy and TLS: Caddy driven by the agent

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Every node needs an HTTP(S) entry point with automatic certificates for generated and custom
domains, atomic configuration changes and no dependency on the control plane at request time.

## Decision

- **Caddy 2.11** runs on every node (`servera-edge`). The agent renders the full configuration from
  the desired routes and loads it atomically with `POST /load`; Caddy keeps the previous config if a
  load fails and persists the last good config (`--resume`) across restarts.
- The admin API listens on a **unix socket** shared only with the agent, so workloads that share an
  environment network with the proxy cannot reconfigure it.
- Custom domains use ACME (Let's Encrypt). On-demand certificate permission (`ask`) is answered by the
  **agent from its cached desired state**, never by the control plane, because Caddy consults `ask`
  even for certificates it already has; a control-plane outage must not take domains offline.
- Generated domains under the platform's base domain will use a **wildcard certificate via DNS-01**
  (Let's Encrypt allows 50 certificates per registered domain per week).
- `*.localhost` routes are plain HTTP for local development.

## Alternatives considered

Traefik (no on-demand TLS anymore, file-based certificate storage, most-reported failure mode among
competitors), Envoy (no built-in ACME), a custom Go proxy on certmagic (more work, may revisit).

## Consequences

- Certificate storage is per node for now; multi-node needs shared storage (a Postgres-backed Caddy
  storage module) so any node can serve any domain.
