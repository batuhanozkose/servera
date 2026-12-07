# 0004. Orchestration: our own node agent on Docker Engine

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Servera must run well on a single server and scale to many, with zero-downtime deploys,
volumes pinned to nodes that can later be moved, and no data loss. Options: Kubernetes (k3s),
Docker Swarm, HashiCorp Nomad, or our own agent on top of Docker Engine.

Findings ([component-evaluation.md](../research/component-evaluation.md),
[competitive-landscape.md](../research/competitive-landscape.md)):
- k3s costs ~1.5 GB RAM per server node and brings a large operational surface for self-hosters.
- Swarm development has slowed; Coolify is removing it; overlay traffic is unencrypted; volumes
  stay pinned; nftables mode is unavailable in Swarm.
- Nomad is BUSL-1.1 (not open source).
- The field is converging on "agent per host + mesh + per-node proxy" (Railway, Coolify v5, Uncloud).

## Decision

A Go **node agent** on every server drives the **Docker Engine API** and converges the node to a
**desired state** computed by the control plane (see the architecture overview). The runtime is
behind an interface so containerd can replace Docker later without changing the control plane.

## Consequences

- Full control over placement, health, zero-downtime switching and volume moves.
- We own the scheduler and the failure handling; it must be tested with failure drills (M13).
- Single-node installs carry almost no overhead beyond Docker itself.
