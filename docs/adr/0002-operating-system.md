# 0002. Host operating system

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

The host runs Docker containers for every service, databases on local volumes, a reverse proxy,
and the Servera agent. We want a long support window, first-class Docker Engine support,
cgroup v2, and an OS that Hetzner's `installimage` and most self-hosters already know.

## Decision

**Ubuntu Server 26.04 LTS** (supported until 2031), minimal install, with Docker Engine from
Docker's official apt repository (not the Ubuntu `docker.io` package, not Snap).

Fallback: **Ubuntu 24.04 LTS** if 26.04 is not offered by Hetzner's installer at order time.
The upgrade path 24.04 → 26.04 is supported.

## Alternatives considered

- **Ubuntu 24.04 LTS.** Very safe, but its standard support ends in 2029; we would face a major
  upgrade in the platform's early life.
- **Debian 13.** Equally solid and lighter; fewer self-hosting guides and installers target it, and
  Ubuntu's documentation is what most Servera users will search for.
- **Immutable/container OSes (Flatcar, Talos).** Great for Kubernetes fleets, but too opinionated
  for a single-node Docker host and for users who install Servera on their own servers.

## Consequences

- Servera's installer targets Ubuntu 24.04/26.04 LTS first; Debian support can follow.
- Docker's official docs list Ubuntu 26.04 (Resolute) as a supported release for Docker Engine.
- Host hardening (SSH keys only, firewall, unattended security upgrades) is scripted and
  documented as part of the server bootstrap.
