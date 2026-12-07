# Competitive and architecture landscape

- **Date:** 2026-12-07
- **Scope:** open-source, self-hostable PaaS projects that compete with or inform Servera
  (Coolify, Dokploy, CapRover, Dokku, Kamal, Kubero, Canine, newer 2025-2026 entrants), plus
  what Railway has published about its own architecture.
- **Framing:** Servera is **self-hosted only**. Competitors' hosted offerings are listed as
  context, not as something Servera will match. Extra weight is given to **data durability**
  (backups, replication and failover, volume safety across nodes, real data-loss reports) and
  **scaling** (adding nodes, moving workloads between servers).
- **Method:** GitHub API (stars, licenses, releases, commit authors, issue search as of
  2026-12-07), official docs and repos, release notes, Railway's engineering blog and incident
  reports, Hacker News threads (via the Algolia API), and secondary reviews. Anything taken from
  a single secondary source, or that could not be confirmed against a primary source, is marked
  **(unverified)**.

## TL;DR

- **Nobody in open source does database durability well.** Coolify, Dokploy and Dokku run
  scheduled logical dumps (`pg_dump`-style) to S3. CapRover backs up only its own config.
  Kamal backs up nothing. None of them offers point-in-time recovery (PITR), streaming
  replication or automatic failover for one-click databases. Railway itself now ships
  pgBackRest PITR and Patroni/etcd/HAProxy HA. **This is the biggest gap Servera can fill.**
- **Every competitor pins volumes to a single node.** Coolify refuses multi-server deploys for
  apps with persistent storage. CapRover pins persistent apps to their node. Dokploy's new HA
  mode refuses apps with mounts. Swarm local volumes are node-local. No project offers a
  guided "move this stateful service, with its data, to another server" flow.
- **Docker Swarm is losing.** Coolify has deprecated Swarm and will remove it in v5. Dokploy
  is built on Swarm, but Traefik runs only on the manager, so the manager is a single point
  of failure for ingress (Dokploy's own HA PR says so). CapRover is Swarm-only with a bus
  factor of one.
- **The industry is converging on "agent per host + WireGuard mesh + gossip state +
  per-node proxy".** Coolify v5 (Laravel control plane → Flux broker → `coold` agent driving
  Podman, firewall, DNS and Corrosion), Uncloud (WireGuard + Corrosion CRDT + Caddy, no control
  plane) and Railway (custom Temporal-based orchestrator, WireGuard IPv6 private mesh, home-built
  edge proxy) all land on variations of this design. Kubernetes-based PaaSes (Kubero, Canine,
  Dokku's k3s scheduler) exist but have small user bases.
- **Builds: Nixpacks is in maintenance mode; Railpack (MIT, Go, BuildKit) is the successor.**
  Coolify (beta since v4.1), Dokploy and Dokku already support Railpack. Dockerfile remains the
  universal fallback.
- **Routing/TLS: Traefik dominates (Coolify, Dokploy), but it is the most complained-about
  component** (config resets, not starting after reboot, hard to debug). Caddy is the common
  alternative (Coolify option, Uncloud, ZaneOps). Kamal and Railway both wrote their own proxies
  after outgrowing Traefik (Railway went Traefik → Envoy → custom).
- **Security is a real differentiator.** Coolify disclosed 11 critical root-level command
  injection CVEs in January 2026 (~52,890 exposed hosts per Censys). Dokploy shipped a
  hardcoded internal Postgres password on a shared overlay network until January 2026. Railway
  had a build-infrastructure breach in October 2026 affecting env vars of ~100,000 workspaces.
- **Licensing churn is a trust issue.** Dokploy moved from a custom "adapted Apache" license to
  Apache-2.0 core + a source-available license for `proprietary/` (Jan 2026). Sealos uses a
  "Sustainable Use License". ZaneOps is MIT core + commercial `ee/`. Servera's README still
  says the license is "to be decided"; decide it before the first release.

## Summary comparison

Stars and activity from the GitHub API on 2026-12-07. "Orchestration" means how containers
are placed and run, not the UI.

| Project | License (SPDX) | Stack | Orchestration | Routing + TLS | Builds | Multi-node | DB durability | Stars | Activity |
|---|---|---|---|---|---|---|---|---|---|
| **Coolify** v4 | Apache-2.0 (unchanged) | PHP/Laravel, Livewire; v5 adds Inertia/React | Plain Docker / Compose over SSH. Swarm deprecated. v5: Podman via `coold` agent | Traefik (default, v3.8) or Caddy, per server; Let's Encrypt | Nixpacks, Railpack (beta), Dockerfile, Compose, static | Standalone servers via SSH. Same image to N servers via registry; no LB; no persistent storage; no Compose | Scheduled dumps to local/S3; volume backups since v4.2/4.3; no PITR, no replication | ~68k | Very high (release every few days); one dev ~80% of commits |
| **Dokploy** | Apache-2.0 core + Dokploy Source Available License for `proprietary/` (changed Jan 2026) | TypeScript (Next.js), internal Postgres + Redis | Docker Swarm (always) + Compose | Traefik (v3.8, on manager); Let's Encrypt | Nixpacks, Railpack, Heroku/Paketo buildpacks, Dockerfile, static | Swarm cluster (needs external registry) + remote servers via SSH; HA mode for stateless apps only (v0.31.8) | Scheduled DB backups to S3; volume backups (optionally stop container); no PITR, no replication | ~39k | High; 3 main devs |
| **CapRover** | Apache-2.0 (GitHub shows NOASSERTION because LICENSE is the short header) | TypeScript/Node | Docker Swarm (always) | nginx + Let's Encrypt | `captain-definition`/Dockerfile, images; one-click apps | Swarm workers; persistent apps pinned to their node | Config-only backup; DB data explicitly excluded | ~15k | Active again in 2026 (v1.16); one dev ~90% of commits |
| **Dokku** | MIT | Go + Bash plugins | `docker-local` (default), `k3s` (multi-node), Nomad, legacy Kubernetes | nginx (default), Caddy, HAProxy, Traefik, OpenResty; letsencrypt plugin / cert-manager on k3s | Herokuish, Cloud Native Buildpacks, Dockerfile, Nixpacks, Railpack, Lambda | k3s scheduler: `cluster:add` over SSH; only primary is the git remote | Official datastore plugins: S3 backups with encryption, clone, upgrade; no PITR | ~32k | Steady; one dev |
| **Kamal** 2 | MIT | Ruby | Plain Docker over SSH, no scheduler | `kamal-proxy` (Go) per host; Let's Encrypt only for a single server | Dockerfile via buildx (local/remote builder) | Deploys to many hosts; no cross-host LB | "Accessories" for DBs; no backups | ~15k | Moderate (v2.12, Jun 2026) |
| **Kubero** | GPL-3.0 | NestJS/Vue + Go CLI, K8s operator | Kubernetes | Ingress + cert-manager/Let's Encrypt | Dockerfile, buildpacks, Nixpacks, "runpacks" | Whatever the cluster gives | Operator add-ons (CloudNativePG etc.); built-in add-ons not HA | ~4.5k | Low: last release v3.1.1 (Sep 2025), recent commits are template bumps |
| **Canine** | Apache-2.0 (landing page says MIT; repo LICENSE says Apache) | Ruby on Rails | Kubernetes (any cluster; k3s-on-VPS guide) | Automatic Let's Encrypt (mechanism (unverified)) | Dockerfile or buildpacks | Cluster-level | Helm-chart add-ons; backups (unverified) | ~3k | Active; small team |
| **Uncloud** | Apache-2.0 | Go | Docker hosts + WireGuard mesh + Corrosion (CRDT SQLite); **no control plane** | Caddy with cluster-shared cert storage | Compose; build+push via "unregistry" | Core design: any number of machines, NAT traversal | Docker volumes managed per machine; no DB features | ~5.7k | Active; pre-1.0 (v0.22) |

## Per-project notes

### Coolify

- **License:** Apache-2.0, never changed. Repo: `coollabsio/coolify`.
- **Stack:** PHP/Laravel control plane with Livewire UI in v4. v5 work adds an Inertia + React
  UI (PR "feat(v5): add Inertia React infrastructure management", in v4.3.0 notes).
- **Release state:** v4.0.0 stable shipped 2026-04-27 after ~2 years of betas. Minor releases
  since: v4.1 (05-18), v4.2 (07-21), v4.3 (08-12), v4.4 (10-06), v4.5 (10-23), v4.6 (11-02),
  v4.7 (11-09), v4.8.0-rc.1 (11-29). Very fast cadence.
- **Orchestration (v4):** Coolify connects to servers over SSH as root (or sudo) and runs plain
  Docker / Docker Compose. Docker Swarm support was "experimental" and is now **deprecated, to
  be removed in v5**. Coolify's docs say parts of the Swarm integration "were never fully
  implemented".
- **Orchestration (v5, in progress):** Official architecture docs in the repo
  (`docs/v5/architecture/`, ADR 0001 "Accepted") describe:
  Laravel control plane (owns intent, state machines, placement, secrets, proxy config) →
  **Flux** (connection broker; holds long-lived agent streams; Laravel talks to it over a Unix
  socket) → **`coold`** on each host (dials out over gRPC, so hosts can sit behind NAT; owns
  Podman, firewall, embedded DNS/service discovery, and writes endpoint rows to **Corrosion**,
  Fly.io's gossip-replicated SQLite). `coold` exposes a closed set of validated primitives
  (`images.pull`, `containers.create`, `firewall.allow`, ...), never raw Podman passthrough.
  No v5 release date. The `coold` repo is not public (404).
- **Routing/TLS:** Traefik (default; v3.8 since v4.7.9) or Caddy (via caddy-docker-proxy), chosen
  per server. Let's Encrypt via the proxy. v4.4 added traffic analytics from proxy access logs.
- **Builds:** Nixpacks, Railpack (beta since v4.1.0), Dockerfile, Docker Compose, static sites,
  pre-built images. v4.5 fixed Railpack leaving idle BuildKit builders running.
- **Multi-node:** "Multi-server" means building on a primary or build server, pushing to a
  registry, and having additional standalone servers pull the same image. Per the docs:
  Coolify **does not distribute traffic** (bring a cloud load balancer); **apps with persistent
  storage cannot attach extra servers**; Compose apps are not supported; servers must share CPU
  architecture and proxy type. v4.8.0-rc.1 adds up to 20 replicas **on one server** with
  proxy load balancing (round robin, least connections, sticky sessions). Server transfer to
  another Coolify instance exists (v4.5).
- **Databases and backups:** One-click Postgres, MySQL, MariaDB, MongoDB, Redis, KeyDB,
  Dragonfly, ClickHouse; experimental SQLite (v4.4). Scheduled logical backups to local disk or
  S3-compatible storage. Scheduled **volume and directory-mount backups** added in v4.2/v4.3.
  Database imports via API (v4.4). Automatic backup of Coolify's own DB before updates (v4.5).
  No PITR, no replication, no automatic failover. Docs state plainly that instance restore
  does not include app data, and that volumes do not survive disk failure or server loss.
- **Config as code:** `coolify.json` per environment arrives in v4.8.0-rc.1 (destructive
  changes wait for approval).
- **Hosted (context only):** Coolify Cloud is a hosted control plane only: $5/month including
  2 servers, $3/month per extra server; you bring your own servers.
- **Pain points (evidence):**
  - **Security:** 11 critical CVEs disclosed January 2026, mostly command injection to root
    (CVE-2025-66211 and CVE-2025-66210 at CVSS 10.0 via Postgres init scripts and DB import;
    CVE-2025-64424 via the git source field; CVE-2025-64420 leaks the root SSH key). Censys
    counted ~52,890 exposed hosts. v4.7.6 (Nov 2026) again urged immediate updates for
    upstream PHP/nginx/Node CVEs.
  - **Zero-downtime deploys** were the most-cited complaint in the April 2025 HN thread (382
    points): "Any pending request when you update an app is simply killed."
  - **Compose surprises and "magic variables"**: compose files that work locally fail due to
    Coolify's network setup (HN).
  - **Proxy config drift:** Traefik static config resets on its own (issue #6495).
  - **Containers disappearing:** a healthy container removed during control-channel activity
    (#11521); starting an SSL-enabled database deleted the container but reported success
    (#11312, #11356).
  - **Backup edge cases:** S3 backup to Cloudflare R2 failing while local succeeds (#7779);
    deleting a database leaves its backups on disk and S3 with nothing to prune them (#12537).
  - **Footprint:** idle RAM of 500 MB to 1.2 GB on a 4 GB VPS (secondary source, (unverified)).
  - **Bus factor:** `andrasbacsai` authored ~1,790 of ~2,190 commits since 2026-09-01.

### Dokploy

- **License:** changed on **2026-01-21**. Before: a custom "adapted Apache 2.0" that caused
  confusion (HN thread in 2024 on misuse of "open source"; GitHub discussion #3). After:
  unmodified **Apache-2.0** for everything outside `proprietary/` directories, and the
  **Dokploy Source Available License (DSAL)** for `proprietary/` (paid for production use).
  Proprietary today: SSO, audit logs, custom roles, whitelabeling, license keys. Dokploy
  committed to "never moving functionality from our open source license to our paid
  license". Community concern: the old license explicitly promised multi-node, Compose,
  schedules, previews and multi-server would stay free; that clause is gone. GitHub reports
  the repo license as NOASSERTION.
- **Stack:** TypeScript (Next.js app, Hono in parts), with its own Postgres and Redis.
- **Orchestration:** Docker Swarm is always initialized; applications run as Swarm services;
  Compose apps run as Compose or Swarm stacks.
- **Routing/TLS:** Traefik with Let's Encrypt, middlewares, basic auth. v0.31.5 (Nov 2026)
  moved Traefik to start from systemd at boot and upgraded to v3.8.0.
- **Builds:** Nixpacks, Railpack, Heroku and Paketo buildpacks, Dockerfile, static.
- **Multi-node:** two models. (1) **Remote servers** over SSH, each a separate target, plus
  dedicated build servers. (2) **Swarm cluster**: needs an external registry, open ports
  2377/7946/4789 (Swarm traffic is unencrypted by default, so docs recommend a private network),
  managers and workers added via join tokens; Dokploy does not clean up worker storage.
  v0.31.8 (2026-12-04) added an **HA mode for stateless apps** (≥2 replicas spread across
  nodes, rolling update with rollback). It is blocked for apps with mounts, and its own PR
  states: "Traefik still runs on the manager, so a manager outage stops traffic."
- **Databases and backups:** Postgres, MySQL, MariaDB, MongoDB, Redis. Scheduled DB backups to
  S3 (per-destination encryption added in v0.31.8). **Volume backups** of named volumes to S3,
  with an option to stop the container during backup for consistency (bind mounts not
  supported; restore fails if the target volume exists). No PITR, no replication.
- **Hosted (context only):** Dokploy Cloud with servers included, $19.99 to $159.99/month;
  "Dokploy Connect" for bring-your-own-server; Enterprise on request. v0.31.7 added "Cloud
  Servers" sold through Dokploy Cloud.
- **Pain points (evidence):**
  - **Hardcoded internal Postgres password** in the installer and code, on a shared overlay
    network reachable from app containers (#3449, fixed 2026-01-21 with a migration script).
  - **Internal Postgres corruption** ("could not locate a valid checkpoint record") after
    repeated spontaneous Dokploy restarts (#2436).
  - **Traefik not routing after reboot** until "Reload webserver" is clicked (#1802, 54
    comments).
  - **Env vars silently removed** on a Dokploy Cloud remote deploy (#4817).
  - Preview deployment vulnerability (HN, July 2025); v0.31.5 closed "admin account takeover
    paths".
  - HN (Aug 2025, 98 points): praised polish and first-try proxy setup; criticized thin docs
    ("had to read the source"), API keys with access to all projects, port 3000 left open
    after setup, weak support for paying customers.
  - 587 open issues and 262 open PRs (GitHub page, Dec 2026).

### CapRover

- **License:** Apache-2.0 (the LICENSE file is the 13-line header, so GitHub shows
  NOASSERTION). Copyright BigZee Ventures LLC.
- **Stack:** TypeScript/Node backend, separate frontend repo.
- **Orchestration:** Docker Swarm always (single-node Swarm by default).
- **Routing/TLS:** nginx as reverse proxy and load balancer; Let's Encrypt. v1.16.0 fixed API
  connection resets during nginx reloads.
- **Builds:** `captain-definition` file (Dockerfile-based), Dockerfile, images, plus a
  community one-click-app catalog. No Nixpacks/Railpack/buildpacks support found in docs
  (unverified).
- **Multi-node:** add Swarm workers; stateless apps spread by Swarm. Docs: "CapRover pins
  persistent apps to the node that holds their local data"; apps with mounted data default to
  stop-first updates; "migrate data before moving a persistent app".
- **Backups:** the built-in backup covers `/captain/data` (config, certs, registry) only.
  Docs: database contents and Docker volumes are **not** included.
- **Commercial:** a "CapRover Pro" tier exists (2FA, alerting, since ~v1.11); price
  (unverified).
- **Pain points:** solo maintainer (`githubsaturn` ~1,958 of all commits; 87 of ~100 in 2026);
  single admin user in the OSS dashboard; one-click catalog apps break on newer upstream
  versions (Cloudron forum). Development was described as stalled in 2025 reviews, but v1.16
  (Nov 2026) shipped a redesigned dashboard and health diagnostics.

### Dokku

- **License:** MIT. Stack: Go and Bash plugins. Maintainer `josegonzalez` writes almost all
  commits.
- **Orchestration:** pluggable schedulers: `docker-local` (default), **`k3s`** (built in since
  0.33; replaces the old external Kubernetes scheduler), Nomad, `null`. Release v0.38.34
  (2026-10-30).
- **Multi-node (k3s):** `scheduler-k3s:initialize` creates a cluster on the Dokku host;
  `scheduler-k3s:cluster:add` joins workers or servers over SSH; server nodes give etcd HA.
  Requires a registry. Only the initial server is the git push remote. Ingress is ingress-nginx
  (default) or Traefik; TLS via built-in cert-manager HTTP-01 (no wildcards without your own
  issuer). Volumes via StorageClass or hostPath.
- **Routing/TLS (single host):** nginx default; Caddy, HAProxy, Traefik, OpenResty available;
  letsencrypt plugin.
- **Builds:** Herokuish (Heroku buildpacks), Cloud Native Buildpacks (`pack`), Dockerfile,
  Nixpacks, Railpack (CLI installed separately, needs BuildKit), Lambda.
- **Databases:** official plugins (e.g. `dokku-postgres`) with scheduled S3 backups,
  symmetric or GPG encryption, `clone`, and major-version `upgrade`. No PITR or replication.
- **Commercial:** **Dokku Pro**, a self-hosted web UI and JSON API, $849 one-time (early-bird),
  one production + two pre-production servers.
- **Pain points:** no open-source web UI; Heroku-era mental model; multi-node requires adopting
  k3s; `storage:destroy` removed a storage entry without confirmation (#8701, fixed).

### Kamal (37signals)

- **License:** MIT. Ruby gem, Kamal 2.12.0 (2026-06-18).
- **Orchestration:** none in the scheduler sense. Imperative SSH commands run plain Docker on
  listed hosts ("designed around imperative commands, like Capistrano").
- **Routing/TLS:** Kamal 2 replaced Traefik with **kamal-proxy** (Go, ~1.1k stars) in late 2024
  because Traefik's declarative, label-based config forced polling and immutable config.
  Automatic Let's Encrypt **"requires that we are deploying to one server"**; multi-host
  deployments must supply custom certificates. kamal-proxy balances only containers on its own
  host; cross-host load balancing is your problem.
- **Builds:** Dockerfile only, via `docker buildx` (local or remote builder, local registry
  option).
- **Databases:** "accessories" (plain containers with volumes). No backups, upgrades or
  failover; community `kamal-backup` exists.
- **Pain points:** HN (kamal-proxy launch, 242 points): NIH criticism; a Caddy maintainer called
  the proxy "undercooked" (certificate handling, X-Forwarded-For spoofing) and noted autocert
  cannot scale horizontally without shared cert storage. A 2025 post titled "Kamal Deployment:
  The Newest Form of Self-Torture" (HN). Kamal is a deploy tool, not a PaaS: no UI, no DB
  management.

### Kubero

- **License:** GPL-3.0. NestJS/TypeScript backend, Vue UI, Go CLI, Kubernetes operator; state
  stored in etcd (no separate DB).
- **Builds:** Dockerfile, buildpacks, Nixpacks, "runpacks". TLS via cert-manager + Let's Encrypt.
- **Databases:** built-in operator add-ons (MySQL, Postgres, Redis, MongoDB, ...), Bitnami-based
  ones deprecated and "not high-availability ready"; community add-ons include CloudNativePG,
  Percona, Crunchy.
- **Activity:** last release v3.1.1 (2025-09-17); commits since are mostly template version
  bumps. Treat as low-activity.

### Canine

- **License:** Apache-2.0 per repo LICENSE and README (the canine.sh landing page says MIT;
  inconsistent). Ruby on Rails app.
- **Model:** "a developer-friendly PaaS for your Kubernetes": git-push deploys, web/worker/cron
  services, volumes, custom pod templates, add-ons from Helm charts (Artifact Hub), SSO
  (SAML/OIDC/LDAP), MCP server, CLI. Installs via Helm or Docker Compose; k3s-on-a-VPS guide.
- **Hosted (context only):** Canine Cloud free for one cluster, $20 per additional cluster.
- **Activity:** active (Nov 2026 commits), ~3k stars, 16 contributors.

### Newer 2025-2026 entrants

| Project | License | Stack / design | Notes |
|---|---|---|---|
| **Uncloud** (`psviderski/uncloud`) | Apache-2.0 | Go; Docker hosts joined by a WireGuard mesh with NAT traversal; cluster state in **Corrosion** (Fly.io's CRDT SQLite); no central control plane or quorum; Caddy ingress with cluster-shared cert storage; Compose format; "unregistry" to push images straight to hosts | ~5.7k stars, v0.22 (Nov 2026). The most interesting architecture in this list. Not a PaaS UI. |
| **ZaneOps** | MIT core + commercial `ee/` | Python; Docker Swarm + Caddy | ~1.4k stars; v1 announced Feb 2025. |
| **Swiftwave** | Apache-2.0 | Go; Swarm-based lightweight PaaS | ~0.9k stars, active. |
| **Haloy** | MIT | Go; deploy to your own server | ~0.4k stars, created Nov 2025. |
| **Disco** | MIT | Python daemon | Positions itself for teams "outgrowing Render and Heroku". |
| **Sidekick** | GPL-3.0 | Go; "your own fly server on your VPS" | ~7.6k stars but no pushes since Feb 2026. |
| **Komodo** | GPL-3.0 | Rust; build and deploy across many servers | ~13k stars; ops tool, not Railway-like. |
| **Sealos** | Sealos Sustainable Use License (not OSI) | Go; Kubernetes "cloud OS" with Railway-like deploys | ~18k stars; license excludes it from "open source". |
| Long tail | mostly MIT/Apache | single-binary Go PaaSes (Mist, Slasha, Levelrail, Grua, Devpush, Skyline-on-Dokploy, ...) | Many launched in 2026 with near-zero traction. Strong signal of demand and of AI-agent-oriented positioning ("operable by coding agents", MCP servers). |

## What Railway has published about its own architecture

Railway is the UX reference for Servera, and its engineering blog and incident reports are
unusually detailed. Key facts, all from Railway's own blog, changelog or docs unless marked.

### Orchestration and runtime

- **Custom, non-Kubernetes orchestrator built on Temporal** (Sep 2023, "So You Think You Can
  Scale?"). A push triggers a Temporal workflow that builds an image into Railway's own registry;
  a deployment workflow picks region, target "stacker" hosts and replica count, deploys each
  replica as a sub-workflow, and gates on health checks. Replicas are spread across machines.
- Temporal is also used for destructive operations: volume deletion is a
  `delayedDeleteVolumeInstanceWorkflow` with a **48-hour grace period**, admin + 2FA gating, admin
  emails, and a cancel signal; final teardown runs a recursive **ZFS destroy** on the compute
  host (Aug 2025).
- Volumes appear to be **ZFS datasets on hosts**, and backups are ZFS snapshots (support answer,
  (unverified) as an official design statement).
- Metal Gen 2 (June 2026) introduced dedicated **storage nodes** (12 NVMe each, 4x100G NICs) and
  a storage cluster on a high-bandwidth fabric; the July 2 2026 US-East incident shows compute
  hosts reaching storage over the network. Exact storage software is not published.

### Networking

- **Private networking:** encrypted **WireGuard** mesh per project environment, IPv6 addressing,
  internal DNS `<service>.railway.internal`; environments created after 2025-10-16 also get IPv4.
  Not available during builds. A network control plane pushes new container IPs to proxies and
  DNS over gRPC within milliseconds; DNS returns AAAA records and callers pick a replica.
- **Edge proxy history:** Traefik → **Envoy** with a custom Go control plane (March 2023) →
  **home-rolled edge proxy** (beta May 2024, fleet migration Oct 2024). Reason: Envoy's
  threading model made config updates slow, and traffic cutover could take ~45 s at Railway's
  scale. Anycast edge terminates TLS and looks up routes.
- **Networking control plane evolution, learned through outages:**
  - Apr 23 2025: a Cloud SQL maintenance window crashed the global control plane; instances
    lost in-memory routes and could not refetch them. Fix: regional control planes, a persistent
    route cache, faster startup.
  - May 19 2026: Google Cloud suspended Railway's account. The networking control plane still
    ran on GCP; once edge route caches expired, workloads on AWS and Railway Metal returned 404s
    even though they were running. ~8 h platform-wide outage; users could not reach their
    backups. Fix: demote GCP to backup only, keep routing populated from surviving paths.
  - Sep 30 2026: a routing service binary rolled out before its schema migration; proxies
    treated failed lookups as "domain does not exist" instead of using the last known route,
    and private DNS (same service) failed too. Fix: schema-gated rollouts, serial ordering,
    per-region shard rollouts.
- eBPF-based network flow observability into ClickHouse (2026 post); a Rust + WASM CDN (2026).

### Builds

- **Nixpacks → Railpack** (Mar 2025, "Why We're Moving on From Nix"). Problems with Nixpacks:
  Nix ties versions to nixpkgs commits (only latest majors practical, updates broke builds),
  one huge `/nix/store` layer, cache busted by an injected deployment ID. Railpack is Go,
  generates a **BuildKit LLB graph** directly (analyze → JSON plan → BuildKit), uses **Mise**
  for versions, locks resolved versions after a successful build, uses BuildKit secrets, and
  keys cache on hashes of only the env vars a build uses. Images ~38% smaller (Node) and ~77%
  smaller (Python). Nixpacks README now says "Maintenance Mode... We recommend using Railpack".
  Railpack: MIT, ~1.3k stars, v0.45.0 (2026-12-02).
- **Builder v3** (May 2026): replaced a `docker buildx` autoscaler on GCP VMs with long-lived
  **microVM build cells running `buildkitd`** on a static bare-metal pool (256 vCPU hosts split
  into 8 cells of 32 vCPU / 64 GB), "1-of-3-on-the-ring" scheduling to keep BuildKit caches warm,
  cgroup v2 slices so builds cannot starve `buildkitd`. ~66k builds/hour peak. Hypervisor not
  named.

### Railway Metal (leaving GCP)

- Started January 2024; first California site ~9 months later. Reasons: GCP was an
  "existential risk", egress pricing, poor upstream incident transparency and support.
  Design: colocation cages, dual power feeds, ≥2 ISPs per region, BGP/FRR/SONiC on whitebox
  switches (L3-only), Redfish + PXE automation, internal tools Railyard and MetalCP.
- Metal Gen 2 (June 2026): AMD EPYC Zen 5c, dual 100G, own dark fiber between sites; ~40% of
  workloads ran on GCP/AWS "cloud burst" in June 2026, up from near-zero at end of 2025.
- GCP was still in the control-plane path until the May 2026 suspension.

### Databases

- Managed Postgres (Nov 2026 post): incremental copy-on-write snapshots (daily/weekly/monthly
  plus on-demand); **PITR via pgBackRest** (weekly full, daily differential, continuous WAL to a
  bucket, ~4 weeks); PITR restores into a new service while the source stays online; **HA via
  Patroni + etcd + HAProxy** (GA 2026-03-27; default 3 data nodes, 3 etcd, 3 HAProxy);
  **PgBouncer** pooling; managed major upgrades via `pg_upgrade` with a backup before and after;
  live volume resize. Limits: restoring an HA cluster yields a single node.
- Data-loss report (Aug 2026, community thread): a user's volume file was empty after a US-West
  storage incident; Railway found no snapshot because no backup schedule had been configured,
  and the data was not recovered. Lesson: **backups must be on by default**.

### Security

- Oct 20-22 2026 breach: privilege escalation in build infrastructure, attacker decrypted a
  subset of secrets; ~1.85% of workspaces (~100,000) had env vars potentially exposed; builds
  halted, builder infrastructure rebuilt from validated source. Earlier: migrated 3M+ variables
  to envelope encryption to remove a KMS dependency.

## Cross-cutting analysis: orchestration, routing and build choices in practice

### Orchestration

| Choice | Who | What works | What hurts in practice |
|---|---|---|---|
| Plain Docker over SSH | Coolify v4, Kamal, Dokku (docker-local) | Simple, debuggable, low overhead | Every operation is a shell command string run as root → Coolify's command-injection CVEs. No scheduler, so "multi-server" means "copy the same image to N boxes"; no LB, no volume mobility. |
| Docker Swarm | Dokploy, CapRover, ZaneOps, Swiftwave | Built into Docker, replicas and rolling updates for free | Local volumes pin services to nodes; overlay traffic unencrypted by default; ingress proxy pinned to the manager (Dokploy SPOF); Swarm is in maintenance mode upstream (unverified) and Coolify is abandoning it. |
| Kubernetes / k3s | Kubero, Canine, Dokku k3s, Sealos | Real scheduler, operators (CloudNativePG), cert-manager | Small user bases; operational weight a solo self-hoster does not want; Kubero has stalled. |
| Custom agent + mesh + gossip state | Coolify v5 (`coold` + Flux + Corrosion, Podman), Uncloud (WireGuard + Corrosion + Caddy), Railway (Temporal orchestrator + WireGuard + own control plane) | NAT-friendly outbound agents, narrow privileged surface, no etcd quorum (Uncloud) | More to build; Railway's outages show the routing control plane becomes the critical path. |

### Routing and TLS

- **Traefik** (Coolify default, Dokploy): label/file-driven, widely known, but generated config
  drifts or resets (Coolify #6495), it fails to come up correctly after reboots (Dokploy #1802,
  fixed by systemd start in v0.31.5), debugging is hard, and users report higher memory than
  nginx/Caddy (Traefik community forum, (unverified) benchmark).
- **Caddy** (Coolify option, Uncloud, ZaneOps): simplest automatic HTTPS; Uncloud solved the
  multi-node problem with cluster-shared certificate storage.
- **nginx** (CapRover, Dokku default): stable, but reload-based config changes caused
  connection resets (CapRover v1.16 fix).
- **Custom proxies** (kamal-proxy, Railway edge): both teams left Traefik because declarative
  label config and slow reconciliation got in the way of fast, imperative cutovers. Kamal's
  proxy still cannot do Let's Encrypt across more than one server.
- **Key multi-node lesson:** certificate storage and routing tables must be shared (or
  replicated) across nodes, and proxies must keep serving the **last known good** routes when
  the control plane is unavailable (Railway 2025 and 2026 incidents).

### Builds

- Nixpacks is in maintenance mode; Railpack is the maintained successor and already supported
  by Coolify (beta), Dokploy and Dokku. Buildpacks (Herokuish/Paketo/CNB) remain in Dokku,
  Dokploy and Kubero. Dockerfile is universal. Kamal is Dockerfile-only.
- Railway's lessons apply directly to a self-hosted builder: run BuildKit, keep caches warm and
  local, pass secrets as BuildKit secrets, never bust the cache with per-deploy IDs, lock tool
  versions after a successful build, and isolate builds (cgroups/microVMs) because the builder
  was the entry point of Railway's October 2026 breach.

## Data durability deep dive

| Project | DB backups | PITR | Replication / failover | Volume backups | Volumes across nodes | Instance/control-plane backup |
|---|---|---|---|---|---|---|
| Coolify | Scheduled logical dumps to local/S3 (Postgres, MySQL, MariaDB, MongoDB, ClickHouse, SQLite) | No | No | Yes, since v4.2/4.3 (local or S3, retention) | Pinned; multi-server blocked for persistent storage | Auto backup of Coolify DB before updates (v4.5); docs: instance restore excludes app data |
| Dokploy | Scheduled to S3, encrypted per destination | No | No (HA mode is stateless apps only) | Named volumes to S3, optional container stop | Swarm local volumes pinned | System backup = Dokploy Postgres + `/etc/dokploy`, not app data (secondary source) |
| CapRover | None built in | No | No | No | Pinned to node | Config only (`/captain/data`) |
| Dokku | Plugin: S3, encryption, clone, upgrade | No | No | No (unverified) | k3s StorageClass/hostPath | n/a |
| Kamal | None | No | No | No | n/a | n/a |
| Kubero | Depends on operator add-on | Via CloudNativePG if chosen | Via operator | Cluster-dependent | Cluster storage | etcd |
| Railway (reference) | CoW snapshots daily/weekly/monthly | Yes (pgBackRest + WAL) | Patroni/etcd/HAProxy | Snapshots (opt-in schedule) | Network storage cluster | 48 h soft-delete for projects and volumes |

Reported data-loss or corruption incidents found:

- Dokploy #2436: Dokploy's own Postgres volume corrupted after repeated spontaneous restarts.
- Coolify #11312 / #11356: start on an SSL-enabled DB deleted the container and reported
  success. #11521: healthy app container removed during control-channel activity.
- Coolify #12537: deleting a DB orphans its backups (the opposite failure: storage leak, but
  also no lifecycle).
- Railway (Aug 2026): file on a volume empty after a storage incident; unrecoverable because no
  backups were configured.
- Kamal (secondary): deploys touching volume-backed accessory containers can lose data if
  volumes are not pinned (unverified).
- No confirmed CapRover or Dokku data-loss bug found in issue search beyond old (2013-2017)
  reports.

## Scaling deep dive

- **Adding nodes:** Dokploy (Swarm join + registry), CapRover (Swarm join), Dokku
  (`scheduler-k3s:cluster:add` over SSH) and Uncloud (`machine add`, WireGuard auto-config) all
  support adding nodes. Coolify v4 only adds standalone deploy targets.
- **Spreading one app across nodes:** Dokploy (Swarm replicas, HA preset), CapRover (Swarm),
  Dokku k3s, Uncloud. Coolify needs an external load balancer; Kamal needs one too.
- **Moving a workload between servers:** nobody offers a data-aware move. Coolify offers
  cloning and instance-to-instance transfer; CapRover's docs say "migrate data before moving a
  persistent app"; Swarm-based tools pin stateful services. This is a concrete gap.
- **Ingress HA:** Dokploy's Traefik on the manager is a SPOF; Coolify per-server proxies need
  external LB; Kamal is per host; Uncloud runs Caddy on every machine with shared certs;
  Railway uses anycast edge.

## Gaps Servera can win on

Each gap is tied to evidence above. Ordered by expected impact for a self-hosted product.

1. **Durable databases by default.** Ship one-click Postgres with continuous WAL archiving and
   PITR to S3-compatible storage (pgBackRest or WAL-G), on by default, plus logical dumps for
   portability. No open-source competitor has PITR; Railway's own data-loss thread shows what
   happens when backups are opt-in. Offer optional streaming replica + automatic failover
   (Patroni-style) for multi-node installs, which only Railway (hosted) and k8s operators offer.
2. **Restore that is proven, not assumed.** Scheduled automatic restore tests into a scratch
   container with a pass/fail signal, restore-to-new-service (Railway's model) so the source
   stays online, and clear UI on what a backup does and does not include. Competitors' docs all
   warn that instance backups exclude app data, which users discover too late.
3. **Data-aware workload moves.** A "move service to node B" flow that snapshots and streams the
   volume (e.g. ZFS send/receive or restic), shows expected downtime, verifies checksums, then
   cuts over. Every competitor pins volumes and leaves migration to the user.
4. **Multi-node without Swarm or Kubernetes, with no ingress SPOF.** Per-node agent with a
   closed primitive set, WireGuard mesh, replicated routing state, and a proxy on every node with
   shared certificate storage (the Uncloud / Coolify v5 / Railway direction). Dokploy's
   manager-only Traefik and Coolify's "bring a cloud LB" are the bar to beat.
5. **Safe destructive operations.** Soft delete with a grace period for services and volumes
   (Railway's 48 h Temporal workflow), backup lifecycle tied to resource lifecycle (fixes
   Coolify #12537), confirmations for volume destruction (Dokku #8701).
6. **Security posture as a feature.** No string-built shell commands (Coolify CVEs), no default
   or hardcoded credentials and per-project network isolation (Dokploy #3449), secrets
   envelope-encrypted, databases private by default, fork-PR previews gated (Coolify added this
   only in v4.8 rc), isolated builders (Railway breach entry point).
7. **Self-healing control plane.** Proxy and agents managed by systemd, reconcile from desired
   state on boot (Dokploy #1802), never auto-remove healthy containers without an audit trail
   (Coolify #11521), back up the control-plane DB before every upgrade.
8. **Zero-downtime deploys by default** with health-gated cutover and connection draining: the
   most-cited Coolify complaint on HN.
9. **Railway import.** Nobody else imports Railway projects (services, variables, domains,
   volumes, DB data). It matches Servera's origin story.
10. **Railway-compatible config as code.** Coolify only just added `coolify.json`; reading
    `railway.json`/`railway.toml` and Railpack config lowers migration friction.
11. **Small idle footprint** (Coolify reportedly idles at 0.5-1.2 GB RAM (unverified)); a Go
    agent plus one control-plane process can do much better.
12. **A clean, stable license from day one** (see lessons).

## Lessons and mistakes to avoid

1. **Do not build the cluster story on Docker Swarm.** Coolify is removing it, Dokploy's HA is
   limited by it, and node-pinned volumes and unencrypted overlays come with it.
2. **Keep the control plane out of the request path.** Railway's three routing outages (Apr
   2025, May 2026, Sep 2026) share one cause: proxies depended on a live control plane.
   Proxies must cache routes persistently and serve last-known-good; a lookup error must never
   be treated as "domain not found"; schema migrations must gate binary rollouts.
3. **Never run interpolated shell strings as root over SSH.** Coolify's January 2026 CVEs came
   from user-controlled fields (git source, Compose values, DB init scripts) reaching shell
   commands. Use a typed agent API with validated primitives (Coolify v5's own ADR reached the
   same conclusion).
4. **No default credentials, no shared networks between platform internals and user apps**
   (Dokploy #3449).
5. **Backups are not real until restored, and must be on by default** (Railway data-loss
   thread; Coolify/CapRover/Dokploy docs all warn their instance backups exclude app data).
6. **Pick an OSI license before the first public release and do not invent one.** Dokploy's
   custom license cost it two years of "is it really open source" threads before switching to
   Apache-2.0 + a separate proprietary directory. Sealos's Sustainable Use License excludes it
   from "open source" lists.
7. **Do not let users hand-edit generated proxy config.** It drifts or gets overwritten
   (Coolify #6495). Expose typed settings and render config from one source of truth.
8. **Avoid hidden magic.** Coolify's "magic variables" and Compose rewriting confuse users
   whose files work locally. Prefer explicit, documented transforms.
9. **Do not bet on Nixpacks.** It is in maintenance mode; use Railpack (MIT, maintained by
   Railway) and Dockerfile, and copy Railpack's version locking and cache-keying lessons.
10. **Mind the bus factor.** Coolify (~80%), CapRover (~90%) and Dokku are effectively
    single-maintainer projects; keep Servera's surface small enough to sustain.
11. **Do not ship a proxy that only does Let's Encrypt on one server** (Kamal). Multi-node TLS
    needs shared certificate storage or a single ACME owner.
12. **Isolate builds.** Railway's breach started with privilege escalation in build
    infrastructure. Builds run untrusted code; run them unprivileged, in separate cgroups or
    VMs, with no access to other tenants' secrets.
13. **Keep the dashboard off the public internet by default.** Censys found ~52,890 exposed
    Coolify instances when the CVEs landed.

## Open questions and unverified items

- Coolify v5 release date and migration path from v4: none published (milestone has no due
  date).
- Exact Railway storage software (ZFS on compute hosts vs. networked storage nodes in Gen 2) is
  not published; the ZFS details come from a blog post on deletion and a support answer.
- Docker Swarm upstream status ("maintenance mode") was not verified against a Docker/Mirantis
  primary source in this pass.
- CapRover Pro pricing; CapRover build methods beyond `captain-definition`/Dockerfile.
- Canine's TLS mechanism and backup story; Canine license inconsistency (MIT on landing page,
  Apache-2.0 in repo).
- Idle RAM figures for Coolify and Dokploy come from secondary comparison articles.

## Sources

### Coolify
- https://github.com/coollabsio/coolify (repo, license, stars via GitHub API)
- https://github.com/coollabsio/coolify/releases (v4.0.0 through v4.8.0-rc.1 notes)
- https://github.com/coollabsio/coolify/blob/main/docs/v5/architecture/README.md
- https://github.com/coollabsio/coolify/blob/main/docs/v5/architecture/adr/0001-control-plane-flux-coold-split.md
- https://github.com/coollabsio/coolify/blob/main/docs/v5/architecture/responsibility-split.md
- https://github.com/coollabsio/coolify-docs/blob/main/content/docs/core/infrastructure/scaling/docker-swarm.mdx
- https://github.com/coollabsio/coolify-docs/blob/main/content/docs/core/infrastructure/scaling/overview.mdx
- https://coolify.io/docs/knowledge-base/server/multiple-servers
- https://coolify.io/docs/core/backup-and-recovery/instance-restore
- https://coolify.io/docs/databases/operations/overview
- https://coolify.io/pricing
- https://thehackernews.com/2026/01/coolify-discloses-11-critical-flaws.html
- https://ccb.belgium.be/advisories/warning-critical-coolify-vulnerabilities-patch-immediately
- https://censys.com/?p=4046
- https://news.ycombinator.com/item?id=43555996 (HN thread, April 2025)
- https://github.com/coollabsio/coolify/issues/6495
- https://github.com/coollabsio/coolify/issues/7779
- https://github.com/coollabsio/coolify/issues/11312
- https://github.com/coollabsio/coolify/issues/11521
- https://github.com/coollabsio/coolify/issues/12537
- https://temps.sh/blog/coolify-review-2026.md (secondary; competitor blog)
- https://www.bitdoze.com/md/coolify-v5-self-hosted-paas-review.md (secondary)

### Dokploy
- https://github.com/Dokploy/dokploy (repo, LICENSE.MD, releases)
- https://dokploy.com/blog/we-are-updating-dokploys-open-source-license
- https://github.com/Dokploy/dokploy/discussions/3
- https://docs.dokploy.com/docs/core/cluster
- https://docs.dokploy.com/docs/core/volume-backups
- https://dokploy.com/pricing
- https://github.com/Dokploy/dokploy/pull/6199 (HA mode for stateless apps)
- https://github.com/Dokploy/dokploy/issues/3449
- https://github.com/Dokploy/dokploy/issues/2436
- https://github.com/Dokploy/dokploy/issues/1802
- https://github.com/Dokploy/dokploy/issues/4817
- https://news.ycombinator.com/item?id=44884077 (HN thread, August 2025)
- https://news.ycombinator.com/item?id=44548952 (preview deployment vulnerability)

### CapRover
- https://github.com/caprover/caprover (repo, LICENSE, releases v1.16.x)
- https://caprover.com/docs/scaling
- https://caprover.com/docs/server/backup
- https://forum.cloudron.io/topic/5132/caprover-mysterious-fails-cloudron-just-works/12
- https://www.flagsmith.com/podcast/caprover
- https://dev.to/locvfx/caprover-has-just-released-a-new-version-1110-and-yet-they-added-pro-version--49o2

### Dokku
- https://github.com/dokku/dokku
- https://dokku.com/docs/deployment/schedulers/scheduler-management/
- https://dokku.com/docs/deployment/schedulers/k3s/
- https://dokku.com/docs/deployment/builders/builder-management/
- https://dokku.com/docs/deployment/builders/railpack/
- https://dokku.com/docs/networking/proxy-management/
- https://github.com/dokku/dokku-postgres
- https://pro.dokku.com/
- https://github.com/dokku/dokku/issues/8701

### Kamal
- https://github.com/basecamp/kamal (releases v2.10-v2.12)
- https://github.com/basecamp/kamal-proxy
- https://kamal-deploy.org/docs/upgrading/proxy-changes/
- https://kamal-deploy.org/docs/configuration/proxy/
- https://news.ycombinator.com/item?id=41608350 (kamal-proxy HN thread)
- https://news.ycombinator.com/item?id=43639026
- https://dev.to/pickuma/kamal-2-review-deploying-containers-without-kubernetes-in-2026-1nb8 (secondary)

### Kubero, Canine
- https://github.com/kubero-dev/kubero
- https://docs.kubero.dev
- https://github.com/CanineHQ/canine
- https://canine.sh
- https://docs.canine.sh

### Newer entrants
- https://github.com/psviderski/uncloud
- https://github.com/zane-ops/zane-ops
- https://github.com/swiftwave-org/swiftwave
- https://github.com/haloydev/haloy
- https://github.com/letsdiscodev/disco-daemon
- https://github.com/MightyMoud/sidekick
- https://github.com/moghtech/komodo
- https://github.com/labring/sealos
- https://news.ycombinator.com/item?id=50731851 (Skyline, built on Dokploy)
- https://hn.algolia.com/api/v1/search?query=self-hosted%20paas&tags=story (2025-2026 Show HN list)

### Railway
- https://blog.railway.com/p/launch-week-01-horizontal-scaling
- https://blog.railway.com/p/how-we-oops-proofed-infrastructure-deletion-on-railway
- https://blog.railway.com/p/introducing-railpack
- https://blog.railway.com/p/new-builder-scale-big
- https://blog.railway.com/p/data-center-build-part-one
- https://blog.railway.com/p/data-center-build-part-two
- https://blog.railway.com/p/railway-metal-gen-2
- https://blog.railway.com/p/gcp-incidents
- https://blog.railway.com/p/envelope-encryption
- https://blog.railway.com/p/managed-postgres
- https://blog.railway.com/p/network-flows-in-railway
- https://blog.railway.com/p/railway-cdn
- https://blog.railway.com/p/incident-report-april-23-2025
- https://blog.railway.com/p/incident-report-may-19-2026-gcp-account-outage
- https://blog.railway.com/p/incident-report-july-2-2026-us-east-services-outage
- https://blog.railway.com/p/incident-report-sept-30-2026-routing-disruption
- https://blog.railway.com/p/preliminary-report-october-security-incident
- https://railway.com/changelog/2024-05-17-new-edge-proxy-beta
- https://railway.com/changelog/2024-10-04-edge-proxy-migration
- https://railway.com/changelog/2026-03-13-highly-available-postgres
- https://docs.railway.com/networking/private-networking/how-it-works
- https://docs.railway.com/networking/edge-networking
- https://docs.railway.com/databases/postgresql-ha
- https://docs.railway.com/railway-metal
- https://github.com/railwayapp/railpack
- https://github.com/railwayapp/nixpacks (maintenance-mode notice)
- https://www.infoq.com/news/2026/05/railway-gcp-account-outage/ (secondary)
- https://www.theregister.com/2025/06/16/railway_pauses_lowest_tiers/ (secondary)
- https://station.railway.com/questions/production-volume-reset-after-outage-63e8ca78 (community thread)
- https://station.railway.com/questions/how-do-automatic-backups-ensure-data-int-badee759 (support answer on ZFS snapshots)

### General comparisons (secondary)
- https://cloudzy.com/blog/coolify-vs-dokploy/
- https://www.bluehost.com/blog/coolify-vs-dokploy/
- https://getdeploying.com/guides/coolify-vs-dokploy
- https://lowendtalk.com/discussion/comment/4152602
