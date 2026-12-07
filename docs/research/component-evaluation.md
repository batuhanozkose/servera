# Component evaluation (technology due diligence)

- **Date:** 2026-12-07
- **Status:** Research input for upcoming ADRs (orchestration, edge/TLS, builder, registry,
  networking, observability, control plane, data durability). Nothing here is a decision yet.
- **Method:** Every license, version and date below was checked on the web on 2026-12-07
  (project repos, release pages, official docs, distro trackers). Items that could not be
  confirmed from a primary source are marked **[unverified]**. Versions marked "latest seen"
  are the newest found; a newer patch may exist.
- **Scope update (from the user, mid-research):** Servera is **self-hosted only**. There is no
  hosted multi-tenant cloud. Consequences for this document:
  1. Multi-tenant sandboxing (gVisor/Kata/Firecracker) is reduced to a short note (section 11).
  2. **Data durability** (zero data loss is a top requirement) gets its own deep section (section 9).
  3. **Scalability** (adding nodes, moving workloads/volumes, vertical scaling) gets its own
     section (section 10).

Target environment: one 64 GB Ubuntu 26.04 LTS server first, more nodes later. Ubuntu 26.04
(released 2026-04-23) ships Linux 7.0 and supports **only cgroup v2** (cgroup v1 hosts are blocked
from upgrading). Every component below must work on cgroup v2 only.

---

## 0. Summary of recommendations

| # | Category | Recommendation | Runner-up / later option |
|---|----------|----------------|--------------------------|
| 1 | Orchestration | **Docker Engine API (moby v29) driven by our own Go node agent**, behind a `Runtime` interface | containerd directly (later); k3s only if we ever want the K8s ecosystem |
| 2 | Edge proxy + TLS | **Caddy 2.11 driven via admin API**, on-demand TLS with a **local, cache-backed `ask`**, wildcard via DNS-01 for platform subdomains | Custom Go proxy on **certmagic** if Caddy config churn becomes a bottleneck |
| 3 | Builder | **BuildKit (rootless buildkitd) + Railpack frontend**; Dockerfile when present | Cloud Native Buildpacks (pack/Paketo) as optional builder |
| 4 | Registry | **zot** (single binary, OCI-native, Apache-2.0) | CNCF Distribution v3; Harbor is overkill |
| 5 | Private networking | **Kernel WireGuard full mesh managed by the node agent (wgctrl)**, routed per-node subnets, **dual-stack**, agent-embedded DNS for `*.internal` | headscale/Tailscale (tsnet) if NAT traversal is ever needed |
| 6 | Observability | **VictoriaMetrics + VictoriaLogs**, node agent reads cgroup v2 directly and ships logs; vmagent or Vector as shipper | Prometheus (LTS 3.13) if users insist; avoid Loki (AGPL, heavier) unless Servera is AGPL |
| 7 | Control plane | **Postgres as the single source of truth**; pgx + sqlc; **River** job queue; **Connect-RPC (connect-go) over mTLS with our own internal CA**; AES-256-GCM envelope encryption; `age` for backup/export encryption; go-github + ghinstallation | gRPC-go (same protos) |
| 8 | DB backups | **WAL-G** (continuous WAL archiving + base backups, PITR, S3/SFTP) for Postgres; **restic** for volumes/files | pgBackRest for very large Postgres; Barman (GPL) not needed |
| 9 | Data durability | Postgres: **synchronous streaming replica on a second node + WAL-G archive** ; HA via **Patroni + etcd** once >= 3 nodes; volumes: **ZFS snapshots + incremental `zfs send/receive`** to another node, **restic** offsite; strict **3-2-1** with immutable offsite copy and automated restore drills | DRBD 9 for synchronous block replication of non-DB volumes (operationally heavy) |
| 10 | Scalability | Join-token node enrolment, control-plane scheduler with resource reservations, registry-based image distribution, live `ContainerUpdate` for vertical scaling, replica-then-switchover for moving databases, snapshot-sync for moving volumes | — |
| 11 | Isolation (short) | Hardened runc defaults; keep OCI runtime pluggable (gVisor `runsc` possible per service) | Kata/Firecracker not needed for self-hosted |

---

## 1. Orchestration

### Candidates

| Candidate | License (SPDX) | Latest seen | Health | Idle overhead per node |
|-----------|----------------|-------------|--------|------------------------|
| Docker Engine (moby) | Apache-2.0 | 29.9.1 (2026-10-14) | Very active; v29 is a "foundation" release | ~100-250 MB for dockerd + containerd **[unverified, typical observation]** |
| containerd | Apache-2.0 (CNCF graduated) | 2.4 line active since 2026-09-16; 2.3 is LTS (since 2026-04-30); 2.2 EOL 2026-11-06 | Very active | ~30-60 MB **[unverified]** |
| Docker Swarm (SwarmKit, in dockerd) | Apache-2.0 | Ships with Engine 29 | Maintained by Mirantis (support "through at least 2030"); Docker says development "has slowed" | Small delta on top of dockerd **[unverified]** |
| k3s | Apache-2.0 | v1.36.5+k3s1 (2026-09-30) | Very active (SUSE) | **Server ~1.4-1.6 GB, agent ~275 MB** (official resource profiling); minimum 2 GB RAM for a server |
| HashiCorp Nomad | **BUSL-1.1** (since Aug 2023; MPL-2.0 after 4-year change date) | 2.0.6 (2026-09-09); 2.0.0 on 2026-04-21 moved to IBM V.M.F versioning | Active (IBM) | ~50-150 MB client **[unverified]** |

Key facts:

- **Docker Engine v29** (Nov 2025 onward): containerd image store is the default for new installs;
  minimum API version raised to 1.44; Go importers must use `github.com/moby/moby` (the old
  `github.com/docker/docker` path no longer receives updates); experimental **nftables** firewall
  backend that will become default later. **nftables cannot be enabled on a node in Swarm mode.**
- **Swarm status 2026:** no EOL announced. Mirantis extended Swarm support five years in July
  2025 (MKE 3, at least to 2030). Docker's own docs describe Swarm as functional but slowed.
  Signals against building on it: **Coolify deprecated Swarm and will remove it in v5**, replacing
  it with native Compose replicas and its own scaling; users report v29 Swarm issues (overlay
  attach, ingress forwarding, Traefik Swarm provider "client version too old") **[user reports,
  not confirmed bugs]**. Dokploy still uses Swarm for multi-node.
- **Nomad:** BUSL-1.1 is not an OSI license. Even for self-hosted only, bundling a BUSL scheduler
  as the core of an open-source product is a reputational and legal risk, and Consul (its usual
  companion) is BUSL as well.
- **k3s:** gives the whole K8s ecosystem (CloudNativePG, Longhorn, cert-manager) but costs
  ~1.5 GB per server node, K8s operational complexity, and forces our product model into K8s
  objects. Not justified for a Railway-like UX on 1-N small/medium servers.
- **containerd directly:** lower overhead and no dockerd, but we would re-implement networking
  (CNI), log handling, healthchecks, port publishing and volume management that Docker already
  provides.

### Recommendation

**Docker Engine API, driven by our own Go node agent** (`github.com/moby/moby/client`). Keep a
narrow internal `Runtime` interface (create/start/stop/update/inspect/logs/stats/networks/volumes)
so a containerd backend can be added later without touching the scheduler. Do not use Swarm (no
overlay, no swarm services); the scheduler lives in our control plane. Plan for the nftables
firewall backend (Swarm-free hosts can enable it). This is also what Railway-like self-hosted
tools converge on (Coolify drives plain Docker over SSH and is dropping Swarm).

Pros: smallest learning curve, battle-tested, rich API (incl. live `ContainerUpdate` for CPU and
memory limits), Compose-compatible mental model, low overhead on a 64 GB box.
Cons: we own scheduling, rollout, health-based restarts across nodes, and cross-node networking
(see section 5); dockerd is a root daemon.

---

## 2. Edge proxy and automatic TLS

### Candidates

| Candidate | License | Latest seen | Fit |
|-----------|---------|-------------|-----|
| Caddy | Apache-2.0 | v2.11.9 (Nov 5; page shows no year, **2026 inferred**), v2.11.8 (Nov 4), v2.11.7 (Oct 3) | Best fit: admin API, on-demand TLS, ARI, multi-issuer, cluster via shared storage |
| certmagic (library under Caddy) | Apache-2.0 | tracks Caddy | Embeddable in a custom Go proxy |
| Traefik | MIT | 3.8.0 (2026-11-23 per Wikipedia), 3.7.20 (2026-11-24) **[3.8.0 date unverified on GitHub]** | Good router, weak for thousands of dynamic custom domains |
| Envoy / Envoy Gateway | Apache-2.0 | Envoy 1.39.x (1.39.0 on 2026-07-14); Envoy Gateway 1.10.0 (2026-11-05) | No built-in ACME; K8s-oriented; overkill |

Findings:

- **Caddy on-demand TLS:** a certificate is obtained during the first handshake for an unknown
  name, gated by the `ask` endpoint (permission module). Important 2026 operational lesson from
  the Caddy forum (Sept 2026, Caddy 2.11.4): **Caddy consults `ask` before loading a certificate
  from storage, not only before issuing.** When `ask` was down during an unattended restart, 155
  hostnames with valid stored certificates went offline. Matt Holt confirmed this is intended and
  said `ask` must be a reliable local endpoint. The reporter fixed it with a custom permission
  module backed by a periodically reloaded allowlist with a fallback snapshot.
  **Design consequence:** our `ask` must be served by the local node agent from a local cache
  (never a remote call into the control plane), or implemented as a Caddy permission module.
- **certmagic:** Apache-2.0; on-demand via `DecisionFunc`; instances sharing the same `Storage`
  form a cluster (storage must support atomic locking); full **ARI (RFC 9773)** support; DNS-01
  via any **libdns** provider; claims to scale to hundreds of thousands of certificates per
  instance; default internal rate limit of 10 obtain/renew events per minute (tunable).
- **Traefik:** on-demand issuance was a v1 feature and is deprecated; v2/v3 request certificates
  for domains in router config. OSS Traefik stores ACME data in a local `acme.json`; community
  answers for 10,000+ domains suggest issuing certs externally. Fine as an internal router, not as
  the multi-domain TLS terminator.
- **Envoy:** excellent data plane, but certificates must come from elsewhere (SDS); C++; adds a
  second control plane to build.

### Let's Encrypt in 2026 (what matters for a PaaS)

Rate limits (official page, updated 2026-08-05), token-bucket based:

| Limit | Value | Refill | Override possible |
|-------|-------|--------|-------------------|
| New orders per account | 300 / 3 h | 1 per 36 s | Yes |
| New certs per registered domain (global, all accounts) | 50 / 7 days | 1 per 202 min | Yes |
| New certs per exact identifier set | 5 / 7 days | 1 per 34 h | No |
| Authorization failures per identifier per account | 5 / h | 1 per 12 min | No |
| Consecutive authz failures per identifier | 1,152 | 1/day, reset on success | No |
| New accounts per IPv4 | 10 / 3 h | — | No |

- **ARI renewals are exempt from all rate limits**; non-ARI renewals of the same identifier set are
  exempt from the orders and registered-domain limits. Overrides for hosting providers are
  available via a form ("takes a few weeks").
- **Implication 1:** auto-generated app hostnames under one base domain (e.g.
  `app-x.apps.example.com`) all count against **one** registered domain's 50/week bucket. Use a
  **wildcard certificate via DNS-01** for the platform base domain (certmagic + libdns).
- **Implication 2:** each customer custom domain is a separate registered domain; the practical cap
  is 300 new orders / 3 h per account, which is ample for self-hosted installs.
- **Certificate lifetimes are shrinking:** LE's opt-in `tlsserver` profile issues 45-day certs
  since 2026-05-13; default validity drops to 64 days on 2027-02-10 and 45 days on 2028-02-16.
  CA/B Forum SC-081v3: 200 days (Mar 2026) -> 100 (Mar 2027) -> 47 (Mar 2029). ARI support is
  therefore mandatory, not optional (certmagic has it).
- **No more TLS client auth EKU** in LE certificates (default profile from 2026-02-11, `tlsclient`
  profile retired 2026-07-08) and **no OCSP URLs** since 2025-05-07. Do not use public certs for
  agent <-> control-plane mTLS; run our own internal CA.

### Recommendation

**Caddy as the edge proxy, configured through its admin API (JSON) by the node agent**, with:
on-demand TLS for custom domains gated by a **local, cache-backed `ask`** (agent-served on
localhost, or a small Caddy permission module reading a local allowlist file); a **DNS-01 wildcard**
for the platform base domain; certmagic storage shared across edge nodes (implement the
certmagic `Storage` interface on Servera's Postgres with advisory locks, or use a shared
filesystem) **[a ready-made Postgres storage module was not verified]**; a second ACME issuer
configured as fallback (certmagic supports multiple issuers) **[specific fallback CA terms not
verified]**. Re-evaluate a custom Go proxy on certmagic only if Caddy config reload churn or
feature gaps appear.

---

## 3. Builders

| Candidate | License | Latest seen | Status |
|-----------|---------|-------------|--------|
| Railpack (railwayapp/railpack) | MIT | **v0.45.0 (Dec 2, 2026)**, v0.44.0 (Nov 26), v0.43.1 (Nov 23) [year inferred] | Very active; ~1.3k stars; Railway's default builder; successor to Nixpacks |
| Nixpacks | MIT | — | **Maintenance mode**, "not under active development"; README points to Railpack |
| Cloud Native Buildpacks (pack) + Paketo | Apache-2.0 | pack 0.40.11 **[date unverified]**; Paketo Ubuntu 26.04 builders (2026-08-06) | **CNCF graduated 2026-08-11**; Paketo warns it needs more maintainers |
| BuildKit (moby/buildkit) | Apache-2.0 | **v0.35.1 (Nov 19, 2026)**, v0.35.0 (Nov 11) with Dockerfile frontend 1.29.0 | Very active; rootless images published (`*-rootless`) |

Railpack details:

- Supported languages (docs): Node (incl. Bun, Vite/Astro/Next.js/CRA static), Python, Go, PHP,
  static HTML, Java, Ruby, .NET, Deno, Rust, Elixir, Gleam, C/C++, Zig, shell scripts.
- **Usable outside Railway as a BuildKit frontend:** `railpack prepare` (or `plan`) produces a
  `railpack-plan.json`; then build with `docker buildx build --build-arg
  BUILDKIT_SYNTAX=ghcr.io/railwayapp/railpack-frontend -f railpack-plan.json .` or
  `buildctl build --frontend=gateway.v0 --opt source=ghcr.io/railwayapp/railpack-frontend`.
  The docs have a "Running Railpack in production" guide written for platforms and recommend
  pinning the frontend version to the CLI version that generated the plan.
- Build-time secrets via BuildKit secret mounts (`secrets-hash` busts cache); cache mounts are
  typed `shared`/`locked` and not persisted in the image.
- **Production adopters outside Railway:** Coolify bundles Railpack with a matching frontend
  image; the `rise` deploy CLI uses it. A Go package is published on pkg.go.dev, but the docs do
  not document embedding as a library **[library API stability unverified]**. Prefer invoking
  the pinned CLI + frontend image.
- Maturity caveat: still 0.x with weekly releases; pin versions and keep a Dockerfile escape hatch.

BuildKit: run `buildkitd` (rootless variant) as a long-lived service on one or more builder
nodes; use registry cache export (`type=registry`) so caches survive node loss and are shared;
multi-arch via native arm64 builder nodes or QEMU/binfmt (slow).

### Recommendation

**BuildKit (rootless buildkitd) as the build engine; Dockerfile if the repo has one, otherwise
Railpack via its BuildKit frontend**, with Railpack CLI + frontend versions pinned together.
Keep CNB/Paketo as an optional builder (good for Java/enterprise users; slower, larger images).
Do not adopt Nixpacks. Run builds on a dedicated cgroup slice with CPU/memory caps so builds do not
starve production containers on the single-server setup.

---

## 4. Container registry

| Candidate | License | Latest seen | Notes |
|-----------|---------|-------------|-------|
| zot (project-zot) | Apache-2.0 | v2.1.23 (FreeBSD port 2026-11-07; GitHub showed v2.1.20 on 2026-08-04) | CNCF Sandbox; OCI-native; single binary; ~3.2k stars |
| CNCF Distribution | Apache-2.0 | v3.1.1 (2026-05-01, CVE-2026-41888 fix); v3.1.0 (2026-04-06) | The classic `registry` image; minimal features |
| Harbor | Apache-2.0 | 2.16.0 (2026-11-10); 2.15.5 (2026-11-12); 2.14.6 (2026-10-23) | Full product (UI, RBAC, scanning, replication); multiple services plus its own Postgres/Redis |

### Recommendation

**zot**: one lightweight process, OCI-native storage, S3 or local backends, pull-through mirroring
and garbage collection **[feature list from prior knowledge; the GitHub landing page only
confirms OCI-native]**. A registry is mandatory once there is more than one node (Dokploy
documents the same requirement). Distribution v3 is an acceptable fallback; Harbor is overkill for
an embedded internal registry.

---

## 5. Private networking across nodes

| Candidate | License | Latest seen | Notes |
|-----------|---------|-------------|-------|
| Kernel WireGuard + `wgctrl-go` | GPL-2.0 (kernel), MIT (wgctrl) | wgctrl status "Complete" on wireguard.com | Simple, fast, in-kernel; we manage keys/peers |
| Tailscale (`tsnet`) / headscale | BSD-3-Clause / BSD-3-Clause | headscale v0.29.7 (2026-10-30, security release); min client 1.80 | NAT traversal, ACLs; extra control server |
| Nebula (Slack) | MIT | v1.11.0 **[date unverified]**; 1.10.3 packaged Feb 2026 | Userspace, own PKI, lighthouses |
| Docker overlay | Apache-2.0 | — | **Requires Swarm mode**; VXLAN; no nftables in Swarm |
| CoreDNS (for internal DNS) | Apache-2.0 | 1.14.6 (July 2026); 1.14.7 reported **[unverified]** | Mature; or embed DNS in the agent |

Reference design (Railway): private networking uses **WireGuard tunnels with internal DNS**
`<service>.railway.internal`, originally an **IPv6-only mesh**. Railway's experience is
instructive: IPv6-only caused apps bound only to IPv4 to fail and Alpine images to have DNS
resolution problems, and **environments created after 2025-10-16 get both IPv4 and IPv6**.

### Recommendation

- **Kernel WireGuard full mesh between nodes, configured by the node agent via `wgctrl`**; the
  control plane distributes peer public keys and endpoints. Full mesh is fine up to a few dozen
  nodes.
- **Routed, not overlaid:** each node owns a container subnet (e.g. IPv4 `10.<cluster>.<node>.0/24`
  and an IPv6 ULA `/64` per node); routes to other nodes' subnets go via `wg0`. Each project gets
  its own Docker bridge network per node; project isolation enforced with nftables rules generated
  by the agent.
- **Dual-stack from day one** (learned from Railway).
- **Internal DNS:** small authoritative DNS server embedded in the node agent (or CoreDNS with a
  plugin) answering `<service>.<project>.internal` with the IPs of that service's healthy
  containers; container `resolv.conf` points to the node-local resolver. Musl/Alpine compatibility
  must be tested (Railway issue).
- headscale/Tailscale only if users need nodes behind NAT without public IPs (later option).

---

## 6. Observability

| Candidate | License | Latest seen | Notes |
|-----------|---------|-------------|-------|
| VictoriaMetrics (single node) | Apache-2.0 (enterprise build separate) | v1.156.0 (2026-11-09) | Low RAM/disk; Prometheus-compatible ingest and query |
| VictoriaLogs | Apache-2.0 | v1.52.0 (via Helm chart 2026-07-16) **[newer likely]** | Single binary; LogsQL; low resource use |
| Grafana Loki | **AGPL-3.0-only** (some Apache-2.0 exceptions per LICENSING.md) | 3.7.x (3.7.0 on 2026-03-26; 3.7.6 on 2026-08-05) | Heavier; object storage oriented |
| Prometheus | Apache-2.0 | 3.16.0 (2026-11-05) **[per endoflife.date]**; 3.13 is LTS (2026-07-01) | Reference; local TSDB |
| Vector | MPL-2.0 (Datadog-maintained) | 0.63.0 | Strong log/metric shipper; Rust |
| OpenTelemetry Collector | Apache-2.0 | contrib >= v0.164.0 (OTTL stable) | **Core Collector has not reached 1.0** as of the sources found |
| cAdvisor | Apache-2.0 | — | Extra daemon; some cgroup v2 metric gaps reported |

Container metrics: on cgroup v2 every container has `memory.current`, `memory.stat`
(`inactive_file` for working set), `cpu.stat` (`usage_usec`), `io.stat`. Reading these directly
from the node agent is a handful of file reads per container and avoids running cAdvisor; we then
own the definitions (e.g. working set = usage - inactive_file, matching cAdvisor). No benchmark of
cAdvisor's own overhead was found **[overhead comparison unverified]**.

### Recommendation

**VictoriaMetrics + VictoriaLogs (single-node binaries)**, both Apache-2.0, both scale out later
(VictoriaMetrics cluster). The **node agent reads cgroup v2 directly** and exposes Prometheus
metrics; vmagent (or the agent itself) remote-writes. Logs: Docker `local`/`json-file` driver ->
agent tails per container and ships to VictoriaLogs with project/service/deployment labels (or
use Vector as shipper). Accept OTLP from user apps via an OTel Collector only when tracing is added.

---

## 7. Control-plane building blocks (Go)

| Component | License | Latest seen | Notes |
|-----------|---------|-------------|-------|
| River (riverqueue/river) | **MPL-2.0** (River Pro is a separate commercial product) | **[latest release not captured]**; ~6.0k stars | Transactional enqueue in Postgres; fits "Postgres as source of truth" |
| connect-go (Connect-RPC) | Apache-2.0 | **v2.0.0 out** (v1.21.0 last v1; v1 and v2 can coexist) | gRPC-compatible protocol; works with plain `net/http` + TLS |
| grpc-go | Apache-2.0 | **[not checked]** | Alternative transport for the same protos |
| pgx v5 | MIT | v5.11.0 (around Sept 2026) | Note CVE-2026-41889 affected 5.9.x packaging; stay current |
| sqlc | MIT | v1.31.1 (2026-04-22) | Type-safe query codegen for pgx |
| go-github | BSD-3-Clause | v88 (2026-05-21); v89 reported **[unverified]** | GitHub REST client |
| ghinstallation | Apache-2.0 **[version unverified]** | — | GitHub App JWT -> installation tokens |
| age (filippo.io/age) | BSD-3-Clause **[version unverified]** | — | File encryption for backups/exports |

### Recommendation

- **Postgres is the control plane's single source of truth** (desired state, deployments,
  domains, secrets ciphertext, audit log) with **pgx + sqlc**; **River** for jobs
  (deploys, builds, cert checks, backups) so enqueueing is transactional with state changes.
- **Agent <-> control plane:** Connect-RPC over HTTP/2 with **mTLS from our own internal CA**
  (agents enrol with a one-time join token, receive a short-lived client cert, auto-rotate). Agents
  dial out to the control plane (bidi streaming for commands and status) so nodes need no inbound
  control port. Public CAs no longer issue client-auth certs (section 2).
- **Secrets:** envelope encryption: per-project data keys (AES-256-GCM) wrapped by a key
  encryption key held outside the database (file with strict permissions, systemd credential, or an
  external KMS later). Store only ciphertext + key version in Postgres; support key rotation.
  Use **age** for encrypting backup bundles and exports.
- **GitHub:** GitHub App (not OAuth tokens) with go-github + ghinstallation; webhooks verified with
  the app secret; short-lived installation tokens per clone.

---

## 8. Database backups

| Tool | License | Latest seen | PITR | Targets | Notes |
|------|---------|-------------|------|---------|-------|
| WAL-G | Apache-2.0 | **v3.0.10 (2026-11-18)** | Yes (continuous WAL archive + base backups) | S3-compatible, GCS, Azure, Swift, SSH/SFTP, filesystem **[target list from docs knowledge]** | Go single binary; also MySQL/MariaDB, MongoDB, Redis and others **[multi-DB list not re-verified]**; 3.0.10 adds `wal-send` (serve archived WAL over the replication protocol) and `backup-push --wait-for-archive` |
| pgBackRest | MIT | **2.60.1 (2026-11-16)**; 2.60.0 (2026-10-18) | Yes | S3, GCS, Azure, SFTP, POSIX | Very robust for large DBs (parallel, delta restore); **2.59.3 (2026-10-04) fixed weak encryption subkeys/salts**: upgrade before relying on repo encryption |
| Barman | **GPL-3.0** (EDB) | 3.20.x (3.20.0 on 2026-08-27) | Yes | SSH/rsync, streaming, barman-cloud to S3/Azure/GCS | Python; needs a backup server; 3.19 can restore directly from object storage |
| restic | BSD-2-Clause | **0.20.0 (2026-11-19)** | n/a (file-level snapshots) | S3, SFTP, REST server, B2, Azure, GCS, local | Dedup + encryption; ideal for volumes and dumps |

Context: PostgreSQL 19 was released on 2026-11-19; WAL-G, pgBackRest (2.60.1 adds PG19rc2) and
Patroni-based tooling already track it.

### Recommendation

**WAL-G as the default Postgres backup engine** (Go, single binary, Apache-2.0, PITR, S3 and SFTP),
with `archive_command`/`archive_library` continuous archiving, scheduled base backups, retention
policies and `--wait-for-archive` so a backup is only "done" when its WAL is safe. Offer
**pgBackRest** as an alternative for very large databases. **restic** for generic volumes,
logical dumps (MySQL/Mongo/Redis), and the control plane's own config/keys. Barman adds a GPL
Python dependency without a clear win.

---

## 9. Data durability (zero data loss is a top requirement)

### 9.1 What "zero data loss" can and cannot mean

- **RAID 1 NVMe** protects against a single disk failure only.
- **WAL archiving alone has RPO > 0**: the current, not yet archived WAL segment is lost if the
  server dies (bounded by `archive_timeout`, e.g. 60 s).
- **True RPO = 0 against loss of a whole server requires synchronous replication to a second
  machine**: either a synchronous standby (`synchronous_commit = on` or `remote_apply` with
  `synchronous_standby_names`) or a synchronous WAL receiver (`pg_receivewal --synchronous`
  registered as a synchronous standby). Trade-off: every commit waits for a network round trip;
  if the only sync standby is down, writes block unless the policy allows degrading.
- **On a single-server installation, Servera must say clearly that RPO to server loss is
  "archive interval", not zero.** Zero data loss becomes available from the second node on.

### 9.2 Postgres replication and automatic failover (self-hosted, plain Docker)

| Option | License | Latest seen | Fit with plain Docker | Verdict |
|--------|---------|-------------|-----------------------|---------|
| **Patroni** | MIT | **4.1.5 (2026-08-12)** | Runs as the container entrypoint wrapping Postgres (repo ships Dockerfile/compose); needs a DCS | **Recommended** for HA |
| pg_auto_failover | PostgreSQL License (Microsoft copyright) | Debian 2.2-4 (May 2026) **[upstream release cadence unverified]** | Monitor node + keeper per node; simpler than Patroni | Viable, but the monitor is a single point of failure and upstream activity looks quiet |
| repmgr | GPL-3.0 (EDB) | 5.4.x branch **[latest unverified]** | Works; no consensus/fencing, split-brain prevention is on you | Not recommended |
| CloudNativePG | Apache-2.0 | 1.28.x ended 2026-06-29; 1.30.x current; native Barman Cloud being moved to a plugin (removal in 1.31 or 1.32, sources conflict) | **Kubernetes only** | Not applicable unless we adopt k3s |
| Autobase (ex postgresql_cluster) | MIT Community Edition + commercial Enterprise Edition | 2.12 (Nov 2026) | Ansible automation around Patroni | Useful reference design, not a dependency |
| Stolon | — | **[status unverified]** | — | Not considered |

**DCS for Patroni:** etcd (Apache-2.0; v3.7.0 released 2026-07-08, 3.6.14 maintained). Avoid
Consul (BUSL). Patroni's built-in Raft (pysyncobj) exists as an extra **[deprecation status
unverified]**.

Recommended topology:

- **1 node:** single Postgres + WAL-G continuous archiving to offsite S3 (RPO ~ `archive_timeout`).
- **2 nodes:** primary + **synchronous** standby on the other node + WAL-G archive. Failover is
  manual/assisted (no quorum with 2 nodes; automatic failover would risk split brain).
- **>= 3 nodes:** Patroni with a 3-member etcd cluster run by Servera on three nodes; synchronous
  mode (`synchronous_mode: true`, optionally `synchronous_mode_strict`) gives RPO = 0 with
  automatic failover; the edge/internal DNS points `<db>.<project>.internal` at the current
  leader via Patroni's REST API health checks.

### 9.3 Volumes for non-database services

| Approach | License | Latest seen | RPO | Notes |
|----------|---------|-------------|-----|-------|
| **ZFS snapshots + incremental `zfs send/receive`** | CDDL-1.0 (OpenZFS) | OpenZFS 2.4.x (2.4.5 adds Linux 7.3); Ubuntu 26.04 ships zfs-linux 2.4.1 | Snapshot interval (e.g. 1-5 min) | Atomic, cheap snapshots; efficient incremental replication; also the mechanism for moving volumes between nodes. One report of a 26.04 + kernel 7.0 + ZFS 2.4.1 "experimental" warning **[resolution unverified]** |
| DRBD 9 (+ LINSTOR) | GPL-2.0 (kernel module) | drbd 9.3.3 / 9.2.19 (2026-07-01), 9.3.4 / 9.2.20 announced; drbd-reactor 1.12.0 (2026-07-20) | **0 with protocol C** | Synchronous block replication; out-of-tree module (upstreaming DRBD 9 in progress); operationally complex; must not be used underneath Postgres in addition to streaming replication |
| Longhorn | Apache-2.0 | 1.11 (Jan 2026); V2 engine GA reported for 1.12 **[unverified]** | 0 (sync replicas) | **Requires Kubernetes**; not applicable |
| restic | BSD-2-Clause | 0.20.0 (2026-11-19) | Backup interval | Offsite, encrypted, deduplicated; not replication |

Recommendation: **ZFS as the recommended (not mandatory) storage backend for volumes** on nodes,
with Servera-managed snapshot schedules, incremental replication to a second node, and **restic**
offsite backups. Ext4/XFS fallback gets restic-only protection. Databases use their native
replication, never block-level replication. DRBD stays an advanced option for users who need RPO=0
on non-DB volumes.

### 9.4 Control-plane state durability

- **Postgres (recommended)**: the control plane already needs Postgres for River and relational
  state. Make it durable with the same mechanism offered to users: WAL-G archive from day one, a
  synchronous standby from the second node on, Patroni once there are three nodes.
- **etcd/raft as the primary store (not recommended):** better quorum semantics, but a second data
  model, small value-size limits, and still needs backups. We use etcd only as Patroni's DCS.
- The **KEK and internal CA private key** are not in Postgres; they must be part of the
  restic/age-encrypted control-plane backup with a documented recovery procedure.

### 9.5 3-2-1 pattern applied

- **3 copies:** live data (NVMe RAID 1) + replica/snapshot on a second node (or a local snapshot
  on single-node installs) + offsite backup.
- **2 media/failure domains:** different machines (and ideally a different provider/location).
- **1 offsite, immutable:** S3-compatible object storage at another provider with
  versioning/object lock **[provider support varies; verify per provider]**; backups encrypted
  (WAL-G/pgBackRest native encryption or age/restic).
- **Automated restore drills:** scheduled job restores the latest base backup + WAL into a scratch
  container, runs checks, reports RPO/RTO. A backup is not counted until a restore succeeded.

---

## 10. Scalability

- **Scale-out (adding nodes):** `servera node join <token>` -> agent enrols with mTLS, reports
  capacity (CPU, RAM, disk, arch, labels), receives WireGuard peers and its container subnet.
  The control-plane scheduler places services by reserved CPU/memory (bin-packing with
  anti-affinity for replicas). Images come from the internal registry (zot), so any node can run
  any build. Stateless services scale horizontally with N replicas across nodes; the edge proxy
  load-balances over the WireGuard network.
- **Edge scale-out:** several edge nodes running Caddy with shared certmagic storage; DNS
  round-robin or a floating IP in front **[floating IP depends on provider]**.
- **Moving stateless workloads:** start on new node, wait healthy, switch upstream, stop old
  (zero downtime).
- **Moving databases:** add a streaming replica on the target node, wait for catch-up, controlled
  switchover (Patroni `switchover` or a manual promote), repoint internal DNS, remove old replica.
  Downtime = seconds of switchover.
- **Moving generic volumes:** incremental ZFS send while the service runs, stop service, final
  incremental send (small), start on target. Downtime = final delta. Without ZFS: restic restore
  or rsync with downtime.
- **Vertical scaling of a service:** Docker `ContainerUpdate` changes CPU/memory limits on a running
  container (cgroup v2) without restart; Postgres settings that depend on memory
  (`shared_buffers`) need a restart, done via switchover when replicas exist.
- **Vertical scaling of a node:** drain node (move workloads as above), resize/replace, rejoin.
- **Observability scale:** VictoriaMetrics single node -> cluster; VictoriaLogs similarly.
- **Control plane scale:** stateless API replicas on several nodes behind the edge; Postgres HA
  as in 9.4; River workers scale with API replicas.

---

## 11. Isolation (short note; hosted multi-tenant cloud is out of scope)

- Default: runc with Docker's default seccomp profile, dropped capabilities, `no-new-privileges`,
  read-only root where possible, per-project networks and nftables isolation, cgroup v2 limits.
- Docker `userns-remap` remains available but the daemon still runs as root and bind-mount
  ownership gets complicated; rootless Docker is an alternative with networking limits. Optional,
  not default.
- Keep the OCI runtime pluggable per service: **gVisor** (Apache-2.0; release-20261026.0; reported
  as being donated to CNCF in Oct 2026 **[unverified]**) can be selected for untrusted workloads.
  **Kata Containers 4.0** (Apache-2.0, July 2026, Rust runtime) and **Firecracker** (Apache-2.0)
  are not needed for self-hosted. **Sysbox** (Apache-2.0) v0.7.0 (2026-06-02, per a third-party
  listing **[unverified]**) only if users need Docker-in-Docker.

---

## 12. License compatibility (Servera: AGPL-3.0 vs Apache-2.0 undecided)

| Dependency class | Examples | Effect on AGPL-3.0 Servera | Effect on Apache-2.0 Servera |
|------------------|----------|----------------------------|------------------------------|
| Permissive (Apache-2.0, MIT, BSD) | moby, containerd, Caddy, certmagic, BuildKit, Railpack, zot, VictoriaMetrics/Logs, connect-go, pgx, sqlc, WAL-G, pgBackRest, restic, Patroni, etcd, go-github, age, Tailscale/headscale | Compatible (Apache-2.0 is GPLv3-compatible) | Compatible |
| Weak copyleft (MPL-2.0) | River, Vector | Compatible; modified MPL files must stay MPL | Compatible when linked unmodified; publish changes to MPL files |
| CDDL-1.0 | OpenZFS | Used as host software, not linked | Same |
| Strong copyleft, separate programs | DRBD (GPL-2.0), repmgr, Barman (GPL-3.0), Loki (AGPL-3.0) | Fine as separate processes; do not import their code | Fine as separate processes; **never import Loki Go packages** into Apache-licensed code |
| Source-available (not OSI) | Nomad, Consul, Vault, Terraform (BUSL-1.1); Redis 8 (RSALv2/SSPLv1/**AGPLv3** tri-license); MongoDB (SSPL) | Avoid BUSL as a dependency | Avoid BUSL as a dependency |

Notes:

- None of the recommended components force a particular license on Servera; the choice is about
  strategy. AGPL-3.0 prevents third parties from offering a closed hosted Servera; Apache-2.0
  maximizes adoption and includes an explicit patent grant. Apache-2.0 code can be incorporated into
  an AGPL project, not the reverse.
- Managed-database templates run upstream images that the user deploys; Servera does not
  redistribute them as part of its binary. Still: default the "Redis" template to **Valkey**
  (BSD-3-Clause; 9.x line, 9.1 GA 2026-05-19) and label Redis 8's tri-license and MongoDB's SSPL in
  the UI. Prefer official upstream images over third-party catalogs (Bitnami's 2025 catalog change
  **[details not re-verified]**).

---

## 13. Open questions and unverified items

- Exact idle memory of dockerd + containerd, containerd alone, Swarm and Nomad on Ubuntu 26.04:
  measure on the target server.
- Caddy v2.11.9 date (page showed "05 Nov" without a year; assumed 2026).
- Traefik 3.8.0 release date (Wikipedia only).
- zot latest version (2.1.20 vs 2.1.23) and feature list (dedupe, sync, S3).
- VictoriaLogs latest release; Prometheus 3.16.0; pack 0.40.11 date.
- River, grpc-go, ghinstallation, age latest versions (not captured).
- pg_auto_failover upstream activity; repmgr latest; Stolon status.
- OpenZFS on Ubuntu 26.04 kernel 7.0 "experimental" warning: confirm fixed in the packaged version.
- Off-the-shelf certmagic storage backed by Postgres (otherwise we write it).
- gVisor CNCF donation; Sysbox release status.

---

## Sources

Orchestration
- https://docs.docker.com/engine/release-notes/29/
- https://www.docker.com/blog/docker-engine-version-29/
- https://docs.docker.com/engine/network/firewall-nftables/
- https://docs.docker.com/retired/
- https://www.mirantis.com/company/press-center/company-news/mirantis-extends-swarm-support-another-five-years/
- https://www.virtualizationhowto.com/2026/03/is-docker-swarm-still-safe-in-2026/
- https://community.traefik.io/t/traefik-v3-docker-29-no-swarm-nao-ativa-roteamento-lets-encrypt-client-version-too-old/29051
- https://forums.docker.com/t/docker-swarm-ingress-network-is-not-forwarding-packets-to-the-containers/150908
- https://coolify.io/docs/core/infrastructure/scaling/docker-swarm
- https://www.mintlify.com/Dokploy/dokploy/advanced/docker-swarm
- https://containerd.io/releases/
- https://documentation.suse.com/cloudnative/k3s/latest/en/release-notes/v1.36.X.html
- https://docs.k3s.io/reference/resource-profiling
- https://docs.k3s.io/installation/requirements
- https://developer.hashicorp.com/nomad/docs/release-notes/v2-0-x
- https://developer.hashicorp.com/nomad/docs/v2.0.x/ce-license-support
- https://hashicorp.com/blog/hashicorp-adopts-business-source-license
- https://documentation.ubuntu.com/release-notes/26.04/
- https://ubuntu.com/blog/canonical-releases-ubuntu-26-04-lts-resolute-raccoon

Edge proxy and TLS
- https://github.com/caddyserver/caddy/releases
- https://caddy.community/t/caddy-with-on-demand-tls-total-outage-after-an-unattended-restart-when-ask-endpoint-is-down/33898
- https://github.com/caddyserver/certmagic
- https://en.wikipedia.org/wiki/Traefik_Proxy
- https://releasebot.io/updates/traefik
- https://doc.traefik.io/traefik/v3.7/deprecation/releases/
- https://community.traefik.io/t/can-traefik-generate-10-000s-of-letsecrypt-certificates-for-domains-not-just-wildards/22376
- https://doc.traefik.io/traefik/v1.7/configuration/acme/
- https://www.envoyproxy.io/docs/envoy/v1.39.0/version_history/v1.39/v1.39.0.html
- https://gateway.envoyproxy.io/news/releases/
- https://letsencrypt.org/docs/rate-limits/
- https://letsencrypt.org/upcoming-features
- https://letsencrypt.org/2025/12/02/from-90-to-45.html
- https://letsencrypt.org/2025/05/14/ending-tls-client-authentication.html
- https://community.letsencrypt.org/t/upcoming-let-s-encrypt-profile-changes-on-may-13-20th-and-27th/247049

Builders
- https://github.com/railwayapp/railpack
- https://github.com/railwayapp/railpack/releases
- https://railpack.com/platforms/buildkit-frontend
- https://railpack.com/guides/running-railpack-in-production/
- https://railpack.com/llms-full.txt
- https://coolify.io/docs/applications/builds/railpack
- https://niklasrosenstein.github.io/rise/builds.html
- https://github.com/railwayapp/nixpacks
- https://github.com/moby/buildkit/releases
- https://hub.docker.com/r/moby/buildkit
- https://www.cncf.io/announcements/2026/08/11/cncf-announces-graduation-of-cloud-native-buildpacks/
- https://buildpacks.io/history
- https://blog.paketo.io/posts/ubuntu-26.04-resolute-raccoon-on-paketo-buildpacks/
- https://blog.paketo.io/posts/paketo-buildpacks-2025-year-in-review/

Registry
- https://github.com/project-zot/zot
- https://freshports.org/sysutils/zot
- https://www.cncf.io/projects/zot/
- https://www.opentechhub.io/distribution/
- https://releasebot.io/updates/distribution
- https://endoflife.date/harbor

Networking
- https://www.wireguard.com/repositories/
- https://newreleases.io/project/github/juanfont/headscale/release/v0.29.7
- https://pkg.go.dev/tailscale.com/tsnet@v1.98.2
- https://newreleases.io/project/github/slackhq/nebula/release/v1.11.0
- https://docs.railway.com/networking/private-networking/how-it-works
- https://docs.railway.com/private-networking
- https://coredns.io/2026/07/10/coredns-1.14.6-release/

Observability
- https://docs.victoriametrics.com/victoriametrics/changelog
- https://docs.victoriametrics.com/helm/victoria-logs-multilevel/changelog/
- https://github.com/grafana/loki
- https://grafana.com/docs/loki/latest/release-notes/v3-7/
- https://endoflife.date/prometheus
- https://github.com/prometheus/prometheus/releases/tag/v3.13.0
- https://vector.dev/releases/
- https://github.com/vectordotdev/vector
- https://opentelemetry.io/blog/2026/ottl-v1/
- https://bindplane.com/blog/kubecon-europe-2026-opentelemetry-recap-from-amsterdam
- https://docs.docker.com/engine/containers/runmetrics/
- https://gitlab.com/gitlab-com/gl-infra/scalability/-/issues/2024

Control plane
- https://github.com/riverqueue/river
- https://github.com/connectrpc/connect-go/releases
- https://newreleases.io/project/github/connectrpc/connect-go/release/v2.0.0
- https://docs.sqlc.dev/en/latest/reference/changelog.html
- https://github.com/jackc/pgx/releases
- https://tracker.debian.org/pkg/golang-github-jackc-pgx-v5
- https://pkg.go.dev/github.com/google/go-github/v88

Backups and durability
- https://postgresql.org/about/news/wal-g-3010-released-3448
- https://www.postgresql.org/about/news/wal-g-308-released-3219
- https://pgbackrest.org/news.html
- https://www.postgresql.org/about/news/pgbackrest-2600-released-3416/
- https://www.postgresql.org/about/news/barman-3190-and-3191-released-3345/
- https://newreleases.io/project/github/EnterpriseDB/barman/release/release%2F3.20.0
- https://github.com/restic/restic/releases
- https://github.com/patroni/patroni
- https://pypi.org/pypi/patroni
- https://github.com/hapostgres/pg_auto_failover
- https://tracker.debian.org/pkg/pg-auto-failover
- https://github.com/EnterpriseDB/repmgr
- https://cloudnative-pg.io/docs/1.30/release_notes/v1.28
- https://www.enterprisedb.com/docs/postgres_for_kubernetes/latest/rel_notes/1_28_6_rel_notes/
- https://github.com/autobase-tech/autobase
- https://postgresql.org/about/news/autobase-210-released-3357/
- https://etcd.io/blog/2026/july-23-patch-release/
- https://kubernetes.io/blog/2026/07/08/announcing-etcd-3.7/
- https://postgresql.org/about/news/postgresql-19-released-3449
- https://github.com/openzfs/zfs/releases
- https://phoronix.com/news/OpenZFS-2.4.5-Released
- https://packages.ubuntu.com/en/source/resolute/zfs-linux
- https://www.igorslab.de/en/openzfs-2-4-2-kernel-7-0-support-large-data-pools/
- https://github.com/LINBIT/drbd
- https://linbit.com/download/
- https://lists.linbit.com/pipermail/drbd-announce/2026-February/000877.html
- https://www.phoronix.com/news/Linux-Patches-Toward-DRBD-9
- https://longhorn.io/blog/longhorn-v1.11.0/
- https://github.com/longhorn/longhorn/releases/tag/v1.11.0

Isolation and licensing context
- https://docs.docker.com/engine/security/userns-remap/
- https://docs.docker.com/engine/security/rootless/
- https://katacontainers.io/blog/kata-containers-4-0-0-release-overview/
- https://gvisor.dev/blog
- https://groups.google.com/g/gvisor-users/c/ZEAMsobSSiI
- https://dev.co/devops/open-source/sysbox
- https://www.infoq.com/news/2025/05/redis-agpl-license
- https://www.linuxfoundation.org/press/valkey-enhances-efficiency-security-and-modular-performance-with-9.1-release-and-new-ecosystem-integrations
