# 0009. Private networking

- **Status:** Accepted (single node), Proposed (multi-node)
- **Date:** 2026-12-07

## Decision

- **Single node:** one Docker bridge network per environment (`servera-env-<id>`). Only the services of
  that environment, the edge proxy and the agent are attached. Names: `<service>`,
  `<service>.servera.internal`, `<service>.railway.internal`.
- **Multi node (planned):** a kernel WireGuard mesh managed by the agent (wgctrl), routed per-node
  subnets, IPv4 and IPv6 from day one, and an agent-provided DNS resolver for `*.internal` names so a
  service on node A reaches a database on node B by the same name. Docker overlay networks are not used
  (they require Swarm).
- Installer configures Docker's `default-address-pools` so hundreds of environment networks fit.

## Consequences

- Isolation between projects is enforced by separate bridges today; the mesh must preserve it with
  per-environment firewall rules.
