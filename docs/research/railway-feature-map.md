# Railway feature and data-model map

- **Date:** 2026-12-07
- **Purpose:** Inventory of Railway's product surface so Servera can (a) offer a Railway-like UX and
  (b) import existing Railway projects "with all their settings".
- **Primary sources:** Railway documentation (`https://docs.railway.com`, full text at
  `https://docs.railway.com/llms-full.txt`), the public GraphQL schema at
  `https://backboard.railway.com/graphql/v2` (read-only introspection, 745 types, 272 mutations,
  13 subscriptions, captured 2026-12-07), the config-as-code JSON schema
  (`https://railway.com/railway.schema.json`), and the TypeScript types of the `railway` npm
  package v3.17.0 (Railway's IaC SDK, `railway/iac`), which spell out the `EnvironmentConfig`
  document that the API stores per environment.
- **Method:** Read-only. Nothing on Railway was created, changed, deployed or deleted. The API was
  used for schema introspection only, not to read project data.

Labels used below:

- **[doc]**: stated in the Railway docs (URL given).
- **[schema]**: seen in the GraphQL schema or the IaC SDK types, but not (or barely) documented.
  These are real fields, but they may be beta, internal or subject to change.
- **[inferred]**: our reading. Verify it against a real project before relying on it.

---

## 0. Executive summary

1. **The core object model is small and regular:** Workspace → Project → Environment, and
   Service / Volume / Bucket / Group are project-level identities that get an *instance* per
   environment. Everything that is configurable per environment lives in **one JSON document per
   environment** (`Environment.config`, type `EnvironmentConfig`). Changes are made as **patches**
   that are staged, reviewed and committed ("staged changes"), and each commit gets a message and
   history.
2. **Config as code is in transition.** `railway.json` / `railway.toml` (per-service, read at
   deploy time) is **deprecated**. Existing files stop being read on **2027-01-01**. The
   replacement is project-level **Infrastructure as Code** (`.railway/railway.ts`, with `.py` and
   `.go` in beta), which the CLI evaluates into an `EnvironmentConfig` patch
   (`railway config plan/apply/pull`). Servera should support importing both, but should model
   its own state on the `EnvironmentConfig` shape, not on `railway.json`.
3. **Importer feasibility is high for configuration and low-to-medium for data.** One read
   query, `environment(id) { config(decryptVariables: true) }`, returns almost the whole
   desired state of an environment: services, sources, build and deploy settings, replicas and
   regions, variables with values, shared variables, volumes, buckets, domains, TCP proxies and
   groups. The things that do not come along are sealed variable values, (probably) registry
   passwords and webhook header values, volume and bucket **contents** (need a data-copy path),
   built images, Railway-owned hostnames (`*.up.railway.app`, `*.proxy.rlwy.net`,
   `*.railway.internal`), static egress IPs, and backups.

---

## 1. Object model and hierarchy

```
User ─┬─ personal workspace
      └─ member of Workspace(s)            role: ADMIN | MEMBER | DEPLOYER (TeamRole)
           │  plan: FREE | HOBBY | PRO (+ trial, enterprise), usage limits, SAML/SCIM, access groups,
           │  audit logs, guardrails (policies), trusted domains, API tokens, Slack channel
           │
           └─ Project                      name, description, isPublic, members (ADMIN|MEMBER|VIEWER),
                │                          prDeploys, focusedPrEnvironments, botPrEnvironments,
                │                          baseEnvironmentId (PR base), project tokens, feature flags,
                │                          webhooks/notification rules, canvas groups
                │
                ├─ Service  (identity)     name (≤32 chars), icon, groupId, templateId, kind
                ├─ Volume   (identity)     name
                ├─ Bucket   (identity)     name (S3 name = display name + hash)
                ├─ Group    (canvas)       name, color, icon, isCollapsed
                │
                └─ Environment             name, isEphemeral (PR env), sourceEnvironment, meta (PR info)
                     │                     config: EnvironmentConfig (the desired state, JSON)
                     │                     configEtag, staged patch, patch history, IaC partial ownership
                     │
                     ├─ ServiceInstance    per (service, environment): source, build, deploy, networking,
                     │    │                variables, volume mounts, tracing, CDN, edge rules, limits
                     │    ├─ Deployment    status, meta (commit, branch, config snapshot), snapshotId,
                     │    │    │           creator, canRollback, diagnosis
                     │    │    ├─ DeploymentInstance (replica) and executions (cron runs)
                     │    │    └─ Logs (build, deploy, HTTP), metrics, traces
                     │    ├─ ServiceDomain (generated *.up.railway.app, 1 per service) + targetPort
                     │    ├─ CustomDomain  (many) + targetPort, DNS/cert status
                     │    ├─ TCPProxy      applicationPort → proxy domain:port
                     │    └─ DeploymentTrigger (repo, branch, rootDirectory, checkSuites = wait-for-CI)
                     ├─ VolumeInstance     mountPath, sizeMB, region, state, backups, backup schedules
                     ├─ BucketInstance     region (sjc|iad|ams|sin), S3 credentials (per environment)
                     ├─ Shared variables   `${{shared.X}}`
                     └─ Private network    `<service>.railway.internal` (Wireguard mesh, per env)
```

### 1.1 Workspace (formerly "Team")

- `Team` is fully deprecated in the schema in favour of `Workspace` [schema].
- Roles: **Admin** (full), **Member** (all projects, cannot delete services, volumes or projects
  or manage members), **Deployer** (view projects and deploy through GitHub pushes only)
  [doc: https://docs.railway.com/projects/workspaces].
- Project-level roles: `ADMIN | MEMBER | VIEWER` (`ProjectRole`) [schema].
- Enterprise: SAML, SCIM, **access groups** (roles for groups of people on groups of projects),
  **environment RBAC** (restricted environments, admin-only access to variables, logs and
  settings), **guardrails** (workspace policies: restrict public networking, deploy-source
  allowlist), **audit logs** (exportable via the API), 2FA enforcement
  [doc: https://docs.railway.com/enterprise/access-groups,
  https://docs.railway.com/enterprise/environment-rbac, https://docs.railway.com/enterprise/guardrails,
  https://docs.railway.com/enterprise/audit-logs].
- `preferredRegion` sets the default deploy region for new services [schema][doc:
  https://docs.railway.com/deployments/regions].

### 1.2 Project

- "A collection of services under the same network." Each project has a `production`
  environment by default [doc: https://docs.railway.com/platform/the-basics,
  https://docs.railway.com/environments].
- Project settings: environments (PR environments on/off, focused PR environments, bot PR
  environments, base environment), members, project tokens, shared variables, webhooks,
  transfer between workspaces, danger zone [doc].
- Activity feed: every committed change set is visible with its commit message; deleted buckets
  can be restored from there for 52 hours [doc: https://docs.railway.com/storage-buckets].

### 1.3 Environment

| Type | Behaviour | Source |
|---|---|---|
| Persistent | Isolated copy of all services, created **empty** or by **duplicating** another environment (everything is staged and must be deployed) | https://docs.railway.com/environments |
| PR (ephemeral) | Created when a PR is opened, deleted when it is merged or closed. `isEphemeral=true`; `meta` holds `prNumber`, `prRepo`, `prTitle`, `branch`, `baseBranch`. Generated domains only if the base service has one. Sealed variables are **not** copied. | https://docs.railway.com/environments#pr-environments |
| Focused PR | Only services affected by the PR's changed files (via watch paths / root directory), plus their reference-variable dependencies; the rest are "skipped" (`meta.skippedResourceIds`) and can be deployed manually | same |
| Bot PR | PR environments for PRs opened by GitHub bots (Dependabot, Renovate, coding agents) | same |
| Forked (legacy) | Forks were deprecated in January 2024 in favour of isolated environments plus **Sync** | same |
| Environment fork (new, agent-oriented) | Not in the docs, but exposed by the Railway MCP (`fork-create`, `fork-push`, `release-fork`): a new environment whose **volumes are copy-on-write forks** of the source, with new DB passwords, a sandbox, a `fork/<key>` git branch and a TTL (default 4h). `VolumeConfig.forkFromBaseEnvironment` exists in the config. | [schema] Railway MCP tool descriptions |

- **Sync environments:** pull services or changes from another environment into the current one.
  The result is staged and tagged New / Edited / Removed [doc].
- **Private network isolation:** each environment is its own network namespace
  [doc: https://docs.railway.com/networking/private-networking/how-it-works].
- **Config-as-code overrides** per environment name, plus a special `pr` key for ephemeral
  environments (see section 2.13).

### 1.4 Staged changes / commit model

- Almost every change (variables, service settings, creating or deleting services, volumes or
  buckets, replicas, restores) is collected into a **staged patch** for the environment. The
  canvas shows a banner with the count, and changed items turn purple. "Details" shows a diff
  (old → new). Individual changes can be discarded. An optional **commit message** appears in
  the activity feed. "Deploy" applies and redeploys the affected services; **Alt+Deploy commits
  without redeploying** [doc: https://docs.railway.com/deployments/staged-changes].
- Caveats: networking changes are **not** staged (they apply immediately); adding databases or
  templates does not yet create a commit [doc].
- API: `environmentStagedChanges(environmentId)` returns an `EnvironmentPatch` (`patch`,
  `status: STAGED|APPLYING|COMMITTED|FAILED`, `message`, `appliedBy`, `variablesRedacted`).
  `environmentStageChanges(environmentId, input: EnvironmentConfig, merge)`,
  `environmentPatchCommit(environmentId, patch, commitMessage, skipDeploys)`,
  `environmentPatchCommitStaged`, `environmentPatches` (history), `environmentHistory`,
  `environmentApplyChangeSet(baseConfigEtag, …)` with optimistic concurrency on `configEtag`, and
  `environmentPreviewChangeSet` [schema][doc: https://docs.railway.com/integrations/api/manage-environments].
- **Deploy ordering:** when several services deploy as a batch (template deploy, applying staged
  changes, duplicating an environment, PR environments), Railway orders deploys by
  **reference-variable dependencies** (transitively; cycles deploy in parallel). GitHub push
  deploys are *not* ordered [doc: https://docs.railway.com/deployments/deployment-actions].

**Servera implication:** model the environment as a versioned desired-state document, use
patches with an etag, keep a staged-patch buffer per environment, and keep a history of
committed patches with messages. This is the heart of the Railway UX.

### 1.5 Service

- A deployment target: a container deployed from an image that is built from a GitHub repo, a
  local directory (`railway up`) or a Docker image, or pulled as an image [doc: https://docs.railway.com/services].
- Two behavioural types: **persistent** and **scheduled (cron)**.
- **Functions** are services that run one TypeScript file on Bun
  (`ghcr.io/railwayapp/function-bun:<ver>`). The code is stored **base64-encoded in the start
  command**, with a 96 KB limit, and each deploy creates a version [doc: https://docs.railway.com/functions].
- **Databases** are services created from Railway templates (images plus a volume plus variables).
- Clustered services (HA databases) use `clusterRole: root|replica|internal|edge`,
  `parentServiceId`, `replicaConfig {min,max,step,scalable}` and `clusterDisplay` [schema].
- `Service.kind` currently only has `WEBSITE` [schema]. The IaC SDK classifies services as
  `empty | github | docker-image | database | function | template` [schema].
- Service names: at most 32 characters [doc]. The icon comes from devicons.
- **Deployment approvals:** pushes by GitHub users without a linked Railway account (or a role
  below Deployer) create a deployment in `NEEDS_APPROVAL`, which can be Approved or Rejected
  (`deploymentApprove`) [doc: https://docs.railway.com/services#approving-a-deployment][schema].
- Service files: `railway service files browse|list|download|upload` on the running
  (ephemeral) filesystem [doc].
- Ephemeral disk: 1 GB (Free) or 100 GB (paid) [doc].

### 1.6 Deployment

- Statuses (`DeploymentStatus`): `INITIALIZING, QUEUED, WAITING (wait-for-CI), NEEDS_APPROVAL,
  BUILDING, DEPLOYING, SUCCESS (Active / Completed), FAILED, CRASHED, SLEEPING, SKIPPED,
  REMOVING, REMOVED` [schema][doc: https://docs.railway.com/deployments/reference].
- Actions: view logs, **restart** (same image, no rebuild), **redeploy** (same code and config),
  **rollback** (image + variables of a previous deployment, within the image-retention window),
  **remove**, **abort/cancel**, **stop** [doc: https://docs.railway.com/deployments/deployment-actions][schema].
- Singleton deploys: one active deployment per service (times replicas). The old one gets
  SIGTERM after the new one is healthy; there is an overlap/draining window (see 2.9).
- Railway-initiated redeploys (host migrations) are shown with a banner.
- A deployment stores a **snapshot** (`DeploymentSnapshot.variables`, `variablesRedacted`) and
  `meta` (JSON: commit info, resolved config). `ResolvedFileConfig` records which settings came
  from `railway.json`/`railway.toml` (`propertyFileMapping`) [schema].
- **Skipped builds** (experimental, per-service flag): reuse a cached image when the same source
  was already built, for example a PR merge [doc: https://docs.railway.com/builds/skipped-builds].
- Automatic **deployment diagnosis** by the Railway Agent (`Deployment.diagnosis`) [schema][doc:
  https://docs.railway.com/ai/railway-agent].

### 1.7 Volume

- A persistent disk mounted at one `mountPath` in **one** service. Only **one volume per
  service**, and **no replicas** on services with volumes. Redeploys have a short downtime
  because two deployments may not mount the same volume [doc: https://docs.railway.com/volumes/reference].
- Size defaults to 0.5 GB (Free/Trial), 5 GB (Hobby) or 50 GB (Pro), with self-serve growth up to
  1 TB on Pro. Live (online) resize is possible; shrinking is not. Auto-grow applies to HA
  databases (+50% at 90%). 3,000 read and 3,000 write IOPS [doc].
- Volume limits per project: Free 1, Trial 3, Hobby 10, Pro 20+ [doc].
- Mounted as root (`RAILWAY_RUN_UID=0` for non-root images). Not mounted at build or pre-deploy
  time.
- Region follows the service. A region change triggers a volume **migration** (downtime)
  [doc: https://docs.railway.com/deployments/regions].
- Deletion: soft-deleted, restorable for 48 hours [doc].
- "Wipe volume" deletes the data **and all backups**.
- Files can be reached with `railway volume browse|files list|download|upload`, and over
  `sftp`/`scp` via `railway ssh` [doc: https://docs.railway.com/volumes].
- Per-environment instance: `VolumeInstance {mountPath, sizeMB, currentSizeMB, region, state,
  externalId}` [schema].

**Backups** [doc: https://docs.railway.com/volumes/backups]

- Manual, plus schedules **DAILY (kept 6 days), WEEKLY (27 days), MONTHLY (89 days)**, and several
  schedules can be combined. Incremental, copy-on-write. Lock, delete and restore are supported.
- A restore creates a new volume mounted at the same path, stages the change and keeps the old
  volume unmounted. Restores only work into the **same project and environment**.
- Manual backups are limited to 50% of the volume size.
- API: `volumeInstanceBackupList`, `volumeInstanceBackupScheduleList`, and Create / Delete /
  Lock / Restore / ScheduleUpdate mutations [schema].

**Point-in-time recovery** for Postgres and MySQL (standalone and HA) [doc:
https://docs.railway.com/volumes/point-in-time-recovery]

- Enabling creates a **bucket** (`Postgres-PITR` / `MySQL-PITR`), sets `WAL_ARCHIVE_*` or
  `BINLOG_ARCHIVE_*` variables that reference the bucket credentials, and redeploys.
- Postgres: pgBackRest WAL archiving, weekly full and daily differential base backups (about 4
  weeks kept). MySQL: binlog shipping plus a daily `mysqldump`, 7-day window.
- A restore creates a **new sibling service** `<source>-restored-YYYYMMDD-HHMM`; the source is
  untouched.

### 1.8 Bucket (object storage)

- Private, S3-compatible buckets (Tigris under the hood), with a region fixed at creation
  (`sjc | iad | ams | sin`). Each environment gets **its own bucket instance and credentials**.
  Virtual-hosted URLs (older buckets use path-style). No public buckets, versioning, object lock,
  lifecycle rules or SSE. Presigned URLs, multipart uploads and tagging are supported. Buckets
  are reachable over the public network only. Deleted buckets can be restored for 52 hours
  [doc: https://docs.railway.com/storage-buckets].
- Variables offered for references: `BUCKET, ACCESS_KEY_ID, SECRET_ACCESS_KEY, REGION (auto),
  ENDPOINT (https://t3.storageapi.dev), RAILWAY_BUCKET_NAME, RAILWAY_BUCKET_ID, RAILWAY_PROJECT_*,
  RAILWAY_ENVIRONMENT_*` [doc].
- API: `bucketS3Credentials(bucketId, environmentId, projectId)` returns
  `accessKeyId, secretAccessKey, endpoint, region, bucketName, urlStyle`;
  `bucketInstanceDetails` returns `objectCount, sizeBytes` [schema].
- Pricing: $0.015 per GB-month, with free egress and free API operations [doc].

### 1.9 Domains, TCP proxy, private networking

| Concept | Details | Source |
|---|---|---|
| Railway-provided domain | `*.up.railway.app`. One per service. Generated on demand ("Generate Domain"), with `targetPort` auto-detected from the listening port. Hidden while a TCP proxy exists (UI) | https://docs.railway.com/networking/domains/working-with-domains |
| Custom domain | CNAME plus a **TXT ownership record** (requests return 404 until verified). Wildcards (`*.example.com`, needing an `_acme-challenge` CNAME) are supported, nested wildcards are not. Let's Encrypt ECDSA certificates (90 days, renewed at 30 days left), with issuance attempted for 72 hours. Per-domain `targetPort`. Limits: Trial 1 domain, Hobby 2 per service, Pro 20 per service | same |
| Target ports ("magic ports") | Each domain maps to one internal port, so one service can expose several HTTP ports through several domains | same |
| TCP proxy | `applicationPort` → `<name>.proxy.rlwy.net:<proxyPort>`. Random load balancing across replicas in the nearest region. Can coexist with HTTP domains. Custom hostnames via CNAME (the port stays Railway's) | https://docs.railway.com/networking/tcp-proxy |
| Private networking | Wireguard mesh per environment. DNS `<service-name>.railway.internal` (overridable: `privateNetworkEndpoint` / `privateNetworkEndpointRename`). IPv4+IPv6 for environments created after 2025-10-16, IPv6-only for legacy ones. Works across regions. Not available at build time. `privateNetworkDisabled` exists per environment [schema] | https://docs.railway.com/networking/private-networking/how-it-works |
| Static outbound IPs | Pro plan. Three shared egress IPv4s per service and region (HA), never usable for inbound traffic | https://docs.railway.com/networking/static-outbound-ips |
| IPv6 egress | `ipv6EgressEnabled` per service instance [schema] | — |
| Edge | Anycast edge, HTTP/1.1 and HTTP/2, WebSockets, about 11k RPS per domain, `X-Real-IP` and `X-Forwarded-*` headers, HTTP → HTTPS redirect | https://docs.railway.com/networking/public-networking/specs-and-limits |
| CDN | Per-service edge cache: mode, HTML caching (auto/force/never), default TTL, stale-while-revalidate, purge on deploy (off/html/all), manual purge | https://docs.railway.com/networking/cdn |
| Edge rules | Ordered ruleset JSON (`version: 1`, `rules[] {priority, if, then, enabled, description, id}`), matching on client IP, host, path or header, with actions block, allow, challenge, redirect or override-cache | https://docs.railway.com/networking/edge-rules |
| WAF / Under Attack Mode | Browser challenge, with clearance shared across subdomains of one root domain | https://docs.railway.com/networking/waf |
| Railway Domains | Buy, manage DNS for and transfer domains through Railway, with email forwarding (Hobby 5 / Pro 25 addresses) | https://docs.railway.com/networking/domains/railway-domains |

### 1.10 Variables

| Kind | Syntax / behaviour | Source |
|---|---|---|
| Service variables | Per service instance (service × environment). Raw editor for `.env` or JSON. Suggested from `.env*` files in the repo root. Multiline values allowed | https://docs.railway.com/variables |
| Shared variables | Per environment, project settings. "Sharing" one with a service creates a reference variable in that service | same |
| Reference variables | `${{shared.KEY}}`, `${{ServiceName.VAR}}`, `${{VAR}}` (same service), combinable with literal text, e.g. `https://${{backend.RAILWAY_PUBLIC_DOMAIN}}` | https://docs.railway.com/variables/reference |
| Sealed variables | Value is injected into builds and deploys but is **never visible in the UI and cannot be retrieved through the API**. Cannot be unsealed. Not copied to PR environments, duplicated environments or duplicated services, and not shown in sync diffs | https://docs.railway.com/variables#sealed-variables |
| Template variable functions | `${{secret(len, alphabet)}}`, `${{randomInt(min,max)}}`, evaluated at template deploy time (`VariableConfig.generator`) | https://docs.railway.com/templates/create |
| Variable metadata | `VariableConfig {value, description, defaultValue, isOptional, isSealed, generator, encryptedValue, preserveExisting}` | [schema] IaC types |

Changing variables creates **staged changes**. Variables are available at build time (Dockerfile
needs `ARG`), at runtime, and locally through `railway run` / `railway shell`.

**Railway-provided variables** [doc: https://docs.railway.com/variables/reference]:

- Always set: `RAILWAY_PUBLIC_DOMAIN, RAILWAY_PRIVATE_DOMAIN, RAILWAY_TCP_PROXY_DOMAIN,
  RAILWAY_TCP_PROXY_PORT, RAILWAY_TCP_APPLICATION_PORT, RAILWAY_PROJECT_NAME, RAILWAY_PROJECT_ID,
  RAILWAY_ENVIRONMENT_NAME, RAILWAY_ENVIRONMENT_ID, RAILWAY_SERVICE_NAME, RAILWAY_SERVICE_ID,
  RAILWAY_REPLICA_ID, RAILWAY_REPLICA_REGION, RAILWAY_DEPLOYMENT_ID, RAILWAY_SNAPSHOT_ID,
  RAILWAY_VOLUME_NAME, RAILWAY_VOLUME_MOUNT_PATH`. The IaC SDK also lists `RAILWAY_ENVIRONMENT`
  and `PORT` as referencable.
- `PORT`: injected, and used for the healthcheck. Users may set it themselves when they use
  target ports [doc: https://docs.railway.com/deployments/healthchecks].
- Git (GitHub-triggered deploys only): `RAILWAY_GIT_COMMIT_SHA, RAILWAY_GIT_AUTHOR,
  RAILWAY_GIT_BRANCH, RAILWAY_GIT_REPO_NAME, RAILWAY_GIT_REPO_OWNER, RAILWAY_GIT_COMMIT_MESSAGE`.
- Tracing (when enabled): `OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_EXPORTER_OTLP_PROTOCOL,
  OTEL_EXPORTER_OTLP_HEADERS, OTEL_SERVICE_NAME, OTEL_SERVICE_VERSION`.
- **User-set configuration variables** (these change platform behaviour, so the importer must
  interpret them, not just copy them): `RAILWAY_DEPLOYMENT_OVERLAP_SECONDS,
  RAILWAY_DOCKERFILE_PATH, RAILWAY_HEALTHCHECK_TIMEOUT_SEC, RAILWAY_DEPLOYMENT_DRAINING_SECONDS,
  RAILWAY_RUN_UID, RAILWAY_SHM_SIZE_BYTES`, Railpack ones (`RAILPACK_VERSION, RAILPACK_PACKAGES,
  RAILPACK_BUILD_APT_PACKAGES, RAILPACK_DEPLOY_APT_PACKAGES, RAILPACK_INSTALL_CMD`, …), `NO_CACHE=1`
  [doc: https://docs.railway.com/builds/build-configuration].
- Database templates expose (from the IaC SDK types): Postgres `DATABASE_URL,
  DATABASE_PUBLIC_URL, PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE, PGDATA, POSTGRES_DB,
  POSTGRES_USER, POSTGRES_PASSWORD, SSL_CERT_DAYS`; MySQL `MYSQL_URL, MYSQL_PUBLIC_URL,
  MYSQLHOST, MYSQLPORT, MYSQLUSER, MYSQLPASSWORD, MYSQLDATABASE, MYSQL_DATABASE,
  MYSQL_ROOT_PASSWORD`; Redis `REDIS_URL, REDIS_PUBLIC_URL, REDISHOST, REDISPORT, REDISUSER,
  REDISPASSWORD, REDIS_PASSWORD`; Mongo `MONGO_URL, MONGO_PUBLIC_URL, MONGOHOST, MONGOPORT,
  MONGOUSER, MONGOPASSWORD, MONGO_INITDB_ROOT_USERNAME, MONGO_INITDB_ROOT_PASSWORD` [schema].
  `*_PUBLIC_URL` points at the TCP proxy.

### 1.11 Templates

- A pre-configured group of services (with variables, volumes and variable functions) that can
  start a project or extend an existing one. There is a public marketplace with kickbacks
  (revenue share), private templates, updatable templates (consumers get updates), "eject from
  template repo", and "convert project to template" [doc: https://docs.railway.com/templates,
  https://docs.railway.com/templates/create, https://docs.railway.com/templates/updates].
- `Service.templateId / templateServiceId` link a service to its template.
  `templateSourceForProject(projectId)` returns the template a project came from.
  `Template.serializedConfig` is the template's config JSON [schema].
- `dockerComposeImport(yaml)` mutation: dragging a Compose file onto the canvas creates services
  and volumes (partial Compose support) [doc: https://docs.railway.com/builds/dockerfiles][schema].

### 1.12 Other project-level objects (newer, mostly "Express Release")

- **Feature flags** (`Signal` in the schema): typed flags (`bool | string | number | json`) with
  targeting rules, versioned with rollback, read at runtime via the TypeScript SDK, CLI or MCP
  [doc: https://docs.railway.com/feature-flags].
- **Observability dashboards**, with widgets and monitors (see section 4).
- **Automations**: cloud-agent runs on a schedule, on monitor alerts or on PRs
  [doc: https://docs.railway.com/ai/automations].
- **Sandboxes**: ephemeral Linux VMs with checkpoints
  [doc: https://docs.railway.com/sandboxes].
- **Cloud agents**: persistent coding-agent VMs [doc: https://docs.railway.com/cloud-agents].
- **Clearance**: settings and tokens tied to the WAF challenge (`clearanceDefault`,
  `clearanceTokens`) [schema].

---

## 2. Service settings (complete list)

The canonical per-environment service config, as defined by the `railway` IaC SDK types (= the
`EnvironmentConfig.services[<serviceId>]` JSON stored by the API):

```ts
type EnvironmentConfig = {
  services?: Record<serviceId, ServiceConfig | null>;
  sharedVariables?: Record<name, VariableConfig | null>;
  volumes?: Record<volumeId, VolumeConfig | null>;   // { sizeMB, region, alerts, allowOnlineResize, forkFromBaseEnvironment, isCreated, isDeleted }
  buckets?: Record<bucketId, BucketConfig | null>;   // { region: sjc|iad|ams|sin, isCreated, isDeleted }
  groups?:  Record<groupId, GroupConfig | null>;     // { name, color, icon, isCollapsed, ... }
  privateNetworkDisabled?: boolean; degraded?: string[]; stopServices?: string[];
};
type ServiceConfig = {
  source?:    { image, repo, branch, commitSha, upstreamUrl, rootDirectory, checkSuites,
                autoUpdates: { type: disabled|patch|minor, schedule: [{day,startHour,endHour}], tagMode: semver|sha } };
  networking?: { serviceDomains: Record<domain,{port}>, customDomains: Record<domain,{port}>,
                 tcpProxies: Record<port,{}>, privateNetworkEndpoint: string };
  variables?: Record<name, VariableConfig | null>;
  build?:  { builder: NIXPACKS|DOCKERFILE|RAILPACK|HEROKU|PAKETO, watchPatterns, buildCommand,
             buildEnvironment: V2|V3, dockerfilePath, nixpacksConfigPath, nixpacksPlan,
             nixpacksVersion, railpackVersion };
  deploy?: { startCommand, preDeployCommand: string[], preDeployTimeoutSeconds, numReplicas,
             healthcheckPath, healthcheckTimeout, sleepApplication, runtime: UNSPECIFIED|LEGACY|V2,
             registryCredentials: {username,password}, restartPolicyType: ON_FAILURE|ALWAYS|NEVER,
             restartPolicyMaxRetries, cronSchedule, region,
             multiRegionConfig: Record<region,{numReplicas, stackerAssignment}>,
             limitOverride: { containers: { cpu, memoryBytes, diskBytes } },
             requiredMountPath, overlapSeconds, drainingSeconds, useLegacyStacker, ipv6EgressEnabled };
  configFile?: string;                                         // path to railway.json/toml
  volumeMounts?: Record<volumeId, { mountPath, backupSchedules: (DAILY|WEEKLY|MONTHLY)[] }>;
  isDeleted?, isCreated?, parentServiceId?, groupId?,
  clusterRole?: root|replica|internal|edge, replicaConfig?, clusterDisplay?,
  tracing?: { enabled, autoInstrumentation };
  cdn?: { enabled, defaultTtlSeconds, htmlCaching: auto|force|never, staleWhileRevalidate, purgeOnDeploy: off|html|all };
};
```

Some settings live **outside** `EnvironmentConfig` and must be read separately: resource limits
(`serviceInstanceLimits`), healthcheck type and command, edge rules and WAF (`edgeConfig`), the
GitHub deploy trigger (`deploymentTriggers`), auto-deploy on/off, static egress IPs
(`egressGateways`), and feature flags (`serviceFeatureFlag*`). See section 7.

### 2.1 Source

| Setting | Notes | Source |
|---|---|---|
| GitHub repo + branch | Requires the Railway GitHub App. Autodeploy on push to the linked branch; can be disabled / enabled ("Deploy Latest Commit" on demand). Autodeploy needs at least one project member with contributor access | https://docs.railway.com/deployments/github-autodeploys |
| Root directory | Build and deploy commands run inside it. The config file path does **not** follow it | https://docs.railway.com/builds/build-configuration |
| Watch paths | Gitignore-style patterns, evaluated from `/` (not from the root directory). Commits that touch no matching file produce a **SKIPPED** deployment | same |
| Wait for CI | `checkSuites` on the deployment trigger. The deployment waits in `WAITING` until every GitHub Actions check suite on the commit concludes. Failure skips it, cancelled is tolerated if another suite passed, and there is a 2-hour timeout | https://docs.railway.com/deployments/github-autodeploys#wait-for-ci |
| Docker image | Docker Hub, GHCR, GitLab, Quay, MCR, ECR Public, Artifact Registry | https://docs.railway.com/services |
| Private registry credentials | Pro plan. Username + password (or a GHCR PAT), encrypted at rest | https://docs.railway.com/builds/private-registries |
| Image auto-updates | Docker Hub and GHCR only. `patch` or `minor` for semver tags; digest polling for non-semver tags. Maintenance windows (Weekends / Night 02–06 UTC / Anytime / Custom day+hour windows). Skip-version. Pro: volume backup before update | https://docs.railway.com/deployments/image-auto-updates |
| Local directory | `railway up` uploads and builds (always a full build) | https://docs.railway.com/cli/up |
| Function code | Base64 in the start command, Bun runtime image | https://docs.railway.com/functions |
| Template source | The service came from a template; "eject" forks the template repo into your GitHub | https://docs.railway.com/templates/deploy |
| `upstreamUrl` / `commitSha` | Pinning to a commit, and template upstream tracking | [schema] |

### 2.2 Builder

- **Railpack** (default for new services; open source, `railwayapp/railpack`). Languages: Node,
  Python, Go, PHP, static HTML, Java, Ruby, Deno, Rust, Elixir, shell. Configured through
  environment variables or `railpack.json`. Procfile detection. Version pin via
  `railpackVersion` / `RAILPACK_VERSION` [doc: https://docs.railway.com/builds/railpack].
- **Dockerfile**: used automatically when a `Dockerfile` (capital D) exists at the root.
  `dockerfilePath` / `RAILWAY_DOCKERFILE_PATH` for others. Build args need `ARG`. Cache mounts
  must use `id=s/<serviceId>-<path>` [doc: https://docs.railway.com/builds/dockerfiles].
- **Nixpacks** (legacy, still in the schema): `nixpacksPlan`, `nixpacksConfigPath`,
  `nixpacksVersion`. **Heroku / Paketo** buildpacks are deprecated [schema].
- The `Builder` enum in GraphQL is `HEROKU | NIXPACKS | PAKETO | RAILPACK`. `DOCKERFILE` only
  appears in the config JSON / `railway.json` [schema].
- Build layer caching is not guaranteed; `NO_CACHE=1` turns it off. Builds are free (not
  billed). Image size limit: 4 GB Free/Trial, 100 GB Hobby, unlimited Pro
  [doc: https://docs.railway.com/pricing/plans].

### 2.3 Commands

- Build command (runs after language and package install), start command, and **pre-deploy
  command**. The pre-deploy command runs in a separate container between build and deploy, with
  variables and the private network but **without volumes**. A failure aborts the deploy. There
  is an optional timeout of 1–3600 seconds (default: none). It is stored as an array of one string
  [doc: https://docs.railway.com/deployments/pre-deploy-command].

### 2.4 Healthcheck

- HTTP path. The deploy is only marked active after a 2xx. Default timeout **300 seconds**
  (`healthcheckTimeout` / `RAILWAY_HEALTHCHECK_TIMEOUT_SEC`). It uses the `PORT` variable and the
  Host header `healthcheck.railway.app`. It only runs at deploy time; there is **no continuous
  health monitoring** [doc: https://docs.railway.com/deployments/healthchecks].
- [schema] `ServiceInstance.healthcheckType: HTTP | TCP | EXEC` and `healthcheckCommand` exist
  in the API but are not in the docs (likely new or beta). Import them when set.

### 2.5 Restart policy

- `ON_FAILURE` (default, 10 retries), `ALWAYS`, `NEVER`, plus `restartPolicyMaxRetries`. Free
  and Trial cannot use `ALWAYS` and are capped at 10 retries. With replicas, only the crashed
  replica restarts [doc: https://docs.railway.com/deployments/restart-policy].

### 2.6 Replicas, regions, resources

- `numReplicas` (single region) or `multiRegionConfig {region: {numReplicas}}`. Replica changes
  are staged and applied **without a full redeploy**. Public traffic goes to the nearest region,
  then randomly to a replica (no sticky sessions). Metrics are summed across replicas
  [doc: https://docs.railway.com/deployments/scaling].
- Regions: `us-west2` (California), `us-east4-eqdc4a` (Virginia), `europe-west4-drams3a`
  (Amsterdam), `asia-southeast1-eqsg3a` (Singapore), all "Metal" [doc:
  https://docs.railway.com/deployments/regions]. `regions` query; `Region.deploymentConstraints`
  [schema].
- **Vertical autoscaling by default**: a service may use up to the plan's per-replica maximum
  (for example Pro 24 vCPU / 24 GB per replica), and you pay for actual use. **Replica limits**
  (service settings → Deploy) set hard caps on CPU and memory:
  `serviceInstanceLimitsUpdate {vCPUs, memoryGB}`, and in config `limitOverride.containers {cpu,
  memoryBytes, diskBytes}` [doc: https://docs.railway.com/guides/right-size-cpu-memory][schema].
- `RAILWAY_SHM_SIZE_BYTES` (default 64 MB).

### 2.7 Cron schedule

- 5-field crontab in **UTC**. Runs must be at least **5 minutes apart**. A run is skipped if the
  previous execution is still running. The service is expected to exit. Off-schedule runs are
  possible (`railway cron run`, MCP `run-cron`). Runs are tracked as
  `DeploymentInstanceExecution {status, exitCode, scheduledFor, trigger}`; `nextCronRunAt`
  [doc: https://docs.railway.com/cron-jobs][schema].

### 2.8 Serverless (app sleeping)

- `sleepApplication`. A service sleeps after about 5 minutes **without outbound packets**, and
  wakes on inbound public or private-network traffic. The first request can see a cold start or a
  502. The setting applies on the next deploy. Free-plan services are always serverless
  [doc: https://docs.railway.com/deployments/serverless, https://docs.railway.com/pricing/free-plan].

### 2.9 Deployment teardown / zero-downtime

- `overlapSeconds` (old deploy keeps running after the new one is active) and `drainingSeconds`
  (SIGTERM → SIGKILL), with variable equivalents `RAILWAY_DEPLOYMENT_OVERLAP_SECONDS` and
  `RAILWAY_DEPLOYMENT_DRAINING_SECONDS`. Both default to 0 [doc:
  https://docs.railway.com/deployments/deployment-teardown].
- [schema] `hideUnhealthyReplicas`.

### 2.10 Private and public networking per service

- See section 1.9: generated domain (1), custom domains (n), target port per domain, TCP proxies,
  private DNS name override, static egress IPs, IPv6 egress, CDN config, edge rules, WAF / Under
  Attack Mode.

### 2.11 Observability per service

- Tracing (`tracing.enabled`, `autoInstrumentation`), see section 4.

### 2.12 Volume mount and backup schedule

- `volumeMounts[volumeId].mountPath`, `backupSchedules`. `requiredMountPath` (deploy fails if no
  volume is mounted there) [schema].

### 2.13 Config-as-code file (`railway.json` / `railway.toml`), DEPRECATED

- Read at deploy time from the repo (root, or the path in `railwayConfigFile` / `configFile`,
  which does **not** follow the root directory). It **overrides** dashboard settings for that
  deployment only and does not update the dashboard. Deprecated: new services cannot opt in, and
  existing files stop being read on **2027-01-01** [doc: https://docs.railway.com/config-as-code/reference].
- Override priority: environment-specific block → base config in code → service settings. For
  PR environments: ephemeral environment name → `pr` → base environment of the PR → base config
  → service settings.
- **All fields** (from `railway.schema.json`, `$schema: https://railway.com/railway.schema.json`):

| Section | Field | Type / values |
|---|---|---|
| `build` | `builder` | `RAILPACK` (default), `DOCKERFILE`, `NIXPACKS`, `HEROKU`(dep.), `PAKETO`(dep.) |
| | `watchPatterns` | string[] |
| | `buildCommand` | string \| null |
| | `dockerfilePath` | string \| null |
| | `railpackVersion` | string \| null |
| | `nixpacksConfigPath`, `nixpacksPlan` (`providers`, `phases.*.{name,dependsOn,cmds,nixPkgs,nixLibs,aptPkgs,nixOverlays,nixPkgsArchive,includedFiles,cacheDirectories,paths}`), `nixpacksVersion` | legacy |
| | `buildEnvironment` (only inside `environments.*`) | `V2` \| `V3` |
| `deploy` | `startCommand` | string \| null |
| | `preDeployCommand` | string or string[1] |
| | `preDeployTimeoutSeconds` | int |
| | `numReplicas` | int |
| | `multiRegionConfig` | `{ <region>: { numReplicas, stackerAssignment } }` |
| | `region` | string |
| | `healthcheckPath`, `healthcheckTimeout` | string, number |
| | `restartPolicyType`, `restartPolicyMaxRetries` | `ON_FAILURE\|ALWAYS\|NEVER`, number |
| | `cronSchedule` | string |
| | `sleepApplication` | bool |
| | `overlapSeconds`, `drainingSeconds` | number |
| | `runtime` | `UNSPECIFIED\|LEGACY\|V2` |
| | `registryCredentials` | `{username, password}` |
| | `limitOverride.containers` | `{cpu, memoryBytes, diskBytes}` |
| | `requiredMountPath` | string |
| | `ipv6EgressEnabled` | bool |
| | `useLegacyStacker` (only inside `environments.*`) | bool |
| `environments` | `<envName or "pr">.{build,deploy}` | same fields as above |

### 2.14 Infrastructure as Code (`.railway/railway.ts`), the replacement

- Project-wide, evaluated **by the CLI** (`railway config init|pull|plan|apply|migrate|partials`),
  not at deploy time. It compiles to an `EnvironmentConfig` patch, applies it against
  `configEtag`, and shows a plan diff that redacts values by default [doc:
  https://docs.railway.com/infrastructure-as-code, https://docs.railway.com/infrastructure-as-code/reference].
- DSL: `service(name, {source: github(repo,{branch,rootDirectory}) | image(ref,{autoUpdates}),
  build, start, preDeploy, healthcheck, healthcheckTimeout, replicas: n | {region: n},
  env: {...}, domains: [..|{domain,port}], volumeMounts: {path: volume}, tracing, deploy: {...}})`,
  `fn(name,{codeFile})`, `postgres|mysql|redis|mongo(name)`, `volume(name,{region,sizeMB})`,
  `bucket(name,{region})`, `group(name,[...])`, `preserve()`, `ref()`, `ctx.shared.X`, and
  `ctx.environment` for per-environment differences.
- Multi-repo: **named partials** own subsets of resources (`railway config partials
  list|transfer|release`).
- `railway config pull` is Railway's **own exporter**. It writes editable TS, omits defaults and
  generated domains, and renders existing values as `preserve()`. `--include-variables` inlines
  non-sealed values. Functions are decoded to `.railway/functions/<name>.ts`.
- GitHub Action `railwayapp/config` runs plan on the PR and applies on merge.

**Servera implication:** provide a compatible importer for `.railway/railway.ts` (evaluate the TS
with the `railway` npm package and take its `desiredConfig`), and also for `railway.json` / `.toml`
until 2027 at least.

### 2.15 Deploy approvals and other gates

- `NEEDS_APPROVAL` for pushes by unknown or non-member GitHub authors; a Deployer role or
  higher with GitHub connected skips approval [doc: https://docs.railway.com/services,
  https://docs.railway.com/projects/workspaces].
- Wait for CI (`WAITING`), watch-path skip (`SKIPPED`), and focused-PR skip.
- Agent database operations can require approval in the dashboard
  [doc: https://docs.railway.com/ai/agent-database-tools].

---

## 3. Databases

| Engine | Template image | Main variables | HA option | Source |
|---|---|---|---|---|
| PostgreSQL | `ghcr.io/railwayapp-templates/postgres-ssl:<major>` (SSL-enabled build of the official image) | `DATABASE_URL`, `DATABASE_PUBLIC_URL`, `PG*` | **Patroni + etcd (3/5/7/9) + HAProxy (2–5)**, 2–7 replicas, image `…/postgres-ha/postgres-patroni` | https://docs.railway.com/databases/postgresql, https://docs.railway.com/databases/postgresql-ha |
| MySQL | official `mysql` (moves to Railway `mysql-ha/mysql:<maj.min>` when PITR or HA is enabled) | `MYSQL_URL`, `MYSQL*` | **Group Replication** (3/5/7/9 nodes) + HAProxy (1–2), no read endpoint | https://docs.railway.com/databases/mysql, https://docs.railway.com/databases/mysql-ha |
| Redis | official `redis` (template owned by Redis) | `REDIS_URL`, `REDIS*` | **Sentinel** on every node (3/5/7/9) + HAProxy (1–2), image `…/redis-ha/redis-sentinel` | https://docs.railway.com/databases/redis, https://docs.railway.com/databases/redis-ha |
| MongoDB | official `mongo` | `MONGO_URL`, `MONGO*` | **Replica set** (3/5/7) + HAProxy (1–2) | https://docs.railway.com/databases/mongodb, https://docs.railway.com/databases/mongo-ha |

Common features [doc: https://docs.railway.com/databases]:

- A database is a normal service: image, volume, variables, and a TCP proxy for public access
  (`*_PUBLIC_URL`).
- **Convert to HA** (one click, staged): takes a volume backup (21-day expiry), adds replica,
  coordinator and proxy services, and **rewrites reference variables project-wide** to point at
  HAProxy. Can be reverted. Volume auto-grow applies.
- **Backups** (volume snapshots, section 1.7) and **PITR** (Postgres and MySQL).
- **PgBouncer** connection pooling (Postgres and HA): `DATABASE_URL` becomes pooled and
  `DATABASE_UNPOOLED_URL` is added; pool mode and scale are configurable
  [doc: https://docs.railway.com/databases/postgresql-pgbouncer].
- **Major-version upgrade** for Postgres (one click, `pg_upgrade` with a preflight extension
  check, pre-upgrade backup, revert) [doc: https://docs.railway.com/databases/postgresql-major-upgrade].
- **Extensions**: the Database view → Config → Extensions installs, updates and uninstalls
  extensions shipped in the Railway Postgres image. Others (pgvector, PostGIS, Timescale) need a
  different template or image [doc: https://docs.railway.com/databases/database-view].
- **Database view**: table browser and editor (SQL), Redis key view, Mongo document view, and
  connection info; credential (password) rotation, also for HA clusters
  (`databasePasswordReset`, `databasePasswordRotationProgress`).
- **Agent database tools** (MCP): describe, stats, audit, indexes, extensions, HA / PITR /
  PgBouncer toggles, backups, restore-to-time, password reset, major upgrade
  [doc: https://docs.railway.com/ai/agent-database-tools].
- Support scope: if you change the image, start command, template variables or volume, or edit
  config via SQL, Railway treats the database as user-managed.
- Free plan: single-node, 0.5 GB volume, sleeps when idle [doc: https://docs.railway.com/pricing/free-plan].

---

## 4. Observability

| Feature | Details | Source |
|---|---|---|
| Build / deploy logs | Per deployment, streamed, filterable. API: `buildLogs`, `deploymentLogs`, `environmentLogs` (+ subscriptions) | https://docs.railway.com/observability/logs |
| HTTP logs | Per request, from the edge: method, path, host, status, duration, upstream timing, bytes, client IP and UA, edge region, request ID (`HttpLog`) | same, [schema] |
| Network flow / DNS query logs | `railway logs` types and API `networkFlowLogs`, `dnsQueryLogs` | https://docs.railway.com/cli/logs, [schema] |
| Log explorer | Query syntax (`@service:`, `@level:`, `@httpStatus:>=400`, `@path:`, `@responseTime:>500`, AND/OR/NOT), structured JSON logs normalized into attributes, "view in context" | https://docs.railway.com/observability/logs |
| Log retention | Free 3 days, Trial / Hobby 7, Pro 30, Enterprise up to 90. **No log drain**: use Vector, Fluent Bit or OTel. 500 lines/s per replica | same |
| Metrics | CPU, memory, disk, network RX/TX, per service, with replica sum or replica view, up to 30 days. HTTP metrics (requests, error rate, duration percentiles). API `metrics(measurements, groupBy, …)`, `httpMetrics`, `httpDurationMetrics` | https://docs.railway.com/observability/metrics |
| Tracing | Per service and environment. Edge spans plus OTLP receiver on the host; `OTEL_*` variables injected; auto-instrumentation option. Search syntax (`@trace:`, `@status:error`, `@duration:>100`). Retention = log retention, 1,000 spans/10 s per replica | https://docs.railway.com/observability/tracing |
| RailQL | Query language over logs, HTTP, metrics and traces; dashboards and explorer (Priority Boarding) | https://docs.railway.com/observability/railql |
| Observability dashboard | Per environment, widgets for chosen data sources, layout | https://docs.railway.com/observability |
| Monitors (alerts) | Pro. Threshold above or below on CPU, RAM, disk, egress; email, in-app and webhook | same |
| Webhooks | Project-scoped URL + event types + optional custom headers; includes preview environments. Events: `Deployment.<status>` (failed, crashed, oom_killed, …), volume usage, CPU/RAM monitor, `Automation.reported/failed`. Payload `{type, details, resource{workspace,project,environment,service,deployment}, severity, timestamp}`. 30 s timeout, 3 retries, **unsigned** (use a header secret). Slack/Discord URLs get formatted messages | https://docs.railway.com/observability/webhooks |
| Notifications | `NotificationRule {eventTypes, severities: INFO\|NOTICE\|WARNING\|CRITICAL, channels, projectId, environmentId, serviceId, ephemeralEnvironments}` (webhooks are rules with webhook channels), in-app and email deliveries, Slack channel per workspace | [schema] |
| Events / activity | `events(projectId, environmentId, filter)`, `environmentHistory`, `auditLogs(workspaceId)` | [schema] |
| Usage / cost | Per project and service usage, estimated usage, usage limits (soft/hard, compute and agent) | https://docs.railway.com/pricing/cost-control |

---

## 5. Developer surface

### 5.1 CLI (`railway`, v5.76 installed locally)

From https://docs.railway.com/cli (one page per command under `/cli/<name>`):

- Auth: `login [--browserless]`, `logout`, `whoami`.
- Project: `init`, `link`, `unlink`, `list`, `status`, `open`, `project`, `delete`.
- Deploy: `up [--detach]`, `deploy --template`, `redeploy`, `restart`, `down`,
  `deployment list|…`, `cron list|run`, `templates search|…`.
- IaC: `config init|pull|plan|apply|migrate|partials`.
- Services: `add [--database|--repo|--image]`, `service [files browse|list|download|upload]`,
  `scale`, `functions`.
- Data: `volume browse|files|…`, `bucket …`, `postgres pitr|ha|pgbouncer|history`, `mysql pitr`,
  `connect` (database shell).
- Variables: `variable list|set|delete`, `run <cmd>`, `shell`.
- Environments: `environment [new|delete|edit|config] [--duplicate] [--json]`.
- Networking: `domain …`, `tcp-proxy`, `private-network`, `outbound-network static-ip
  enable|status|disable`, `cdn`, `waf`.
- Observability: `logs [--build|--http|…]`, `metrics`, `trace`, `usage [projects|limit]`.
- Access: `ssh` (plus SSH keys; sftp/scp through it).
- Local development: `dev` (runs the project's services locally with Docker).
- Agents: `agent`, `mcp [install|local]`, `skills`, `setup`, `ca` (cloud agents), `code`,
  `sandbox`, `flag`.
- Misc: `completion`, `docs`, `starship`, `upgrade`, `autoupdate`, `api` (raw GraphQL),
  telemetry.
- Global options: `-s/--service`, `-e/--environment`, `--json`, `-y/--yes`. Auth via
  `RAILWAY_TOKEN` (project token) or `RAILWAY_API_TOKEN`.

### 5.2 Public GraphQL API

- Endpoint `https://backboard.railway.com/graphql/v2`. It is the same API the dashboard uses, and
  introspection is enabled. GraphiQL is at `https://railway.com/graphiql`
  [doc: https://docs.railway.com/integrations/api].
- Tokens: **account** (`Authorization: Bearer`), **workspace**, **project** (one environment,
  `Project-Access-Token` header), and **OAuth** ("Login with Railway", scopes)
  [doc: https://docs.railway.com/integrations/oauth].
- Rate limits: requests per hour Free 100, Hobby 1,000, Pro 10,000; requests per second Hobby 10,
  Pro 50. Headers `X-RateLimit-*` and `Retry-After`. Errors come in the `errors` array (an
  authorization failure is HTTP 200) [doc].
- Size (2026-12-07): 745 types, about 200 queries, 272 mutations, 13 subscriptions
  (`buildLogs, deploymentLogs, environmentLogs, httpLogs, deployment, deploymentEvents,
  environmentStagedPatch, …`) [schema].
- Schema evolution: additive only, with `@deprecated` for retirements; there is no versioning.
  Breaking changes are rare, but internal JSON scalars (`EnvironmentConfig`, `DeploymentMeta`,
  `ServiceInstanceLimit`) are untyped in GraphQL.

### 5.3 MCP server

- Hosted at `https://mcp.railway.com` (Streamable HTTP, OAuth) or through the CLI
  (`railway mcp`, reuses the CLI login). There is also a local server (`railway mcp local`) with
  a different tool set [doc: https://docs.railway.com/ai/mcp-server].
- Tool groups: account, projects/services, feature flags, observability (RailQL, dashboards),
  databases (about 25 tools), deployments (`redeploy`, `accept-deploy`), `railway-agent`, cloud
  agent tasks, automations. The tool list in this session also includes `get-service-config`,
  `set-variables`, `update-service`, `create-volume`, `create-bucket`, `create-tcp-proxy`,
  webhooks, monitors, environment forks (`fork-*`), traces and HTTP metrics.

### 5.4 Agent features

- **Railway Agent**: chat in the dashboard, CLI (`railway agent`) and MCP (`railway-agent`).
  It diagnoses deployments automatically, can bring your own model (Claude, ChatGPT,
  OpenRouter), and can be used from Slack and Discord [doc: https://docs.railway.com/ai/railway-agent].
- **Automations**: scheduled, alert-triggered or PR-triggered agent runs
  [doc: https://docs.railway.com/ai/automations].
- **Cloud agents** (Claude Code, Codex, OpenCode on Railway VMs) and **Sandboxes** (ephemeral VMs
  with checkpoints), billed at VM rates [doc: https://docs.railway.com/cloud-agents,
  https://docs.railway.com/sandboxes].
- **Agent skills** (`use-railway`), plugins for ChatGPT, Claude, Codex, Cursor, Grok and
  Antigravity [doc: https://docs.railway.com/ai/agent-skills].

These are out of scope for Servera parity and are listed for completeness.

---

## 6. Pricing and plan limits (for comparison only)

From https://docs.railway.com/pricing/plans and https://docs.railway.com/pricing/free-plan:

| | Free | Trial (30 days) | Hobby | Pro | Enterprise |
|---|---|---|---|---|---|
| Subscription | $0 ($5 usage/month) | $5 once | $5 (includes $5 usage) | $20 (includes $20 usage) | custom |
| Replicas (max, incl. multiplication) | 1 | 2 | 6 | 42 | 50 |
| RAM / CPU total | 0.5 GB / 1 vCPU | 1 GB / 2 vCPU | 48 GB / 48 vCPU | 1 TB / 1,000 vCPU | 2.4 TB / 2,400 vCPU |
| Ephemeral disk | 1 GB | 1 GB | 100 GB | 100 GB | 100 GB |
| Volume (default / max) | 0.5 GB | 0.5 GB | 5 GB | 50 GB / 1 TB self-serve | up to 5 TB |
| Image size | 4 GB | 4 GB | 100 GB | unlimited | unlimited |
| Image retention (rollback) | 24 h | 24 h | 72 h | 120 h | 360 h |
| Log retention | 3 d | 7 d | 7 d | 30 d | 90 d |
| Notes | serverless forced; no custom domains, cron or region choice | 1 custom domain | 2 custom domains per service | 20 domains per service, private registries, monitors, static IPs, team members | SAML/SCIM, env RBAC, audit logs, guardrails |

Usage prices: RAM $10/GB-month, CPU $20/vCPU-month, egress $0.05/GB, volume $0.15/GB-month,
buckets $0.015/GB-month (egress and operations free), builds free. VM workloads cost $50/GB and
$50/vCPU per month.

---

## 7. Importer mapping

### 7.1 Read strategy (all read-only queries)

1. `projects` / `workspace(workspaceId){projects}`, then
   `project(id){ id name description isPublic prDeploys focusedPrEnvironments botPrEnvironments
   baseEnvironmentId environments{…} services{…} volumes{…} buckets{…} groups{…} members }`.
2. Per environment:
   `environment(id){ config(decryptVariables: true) configEtag isEphemeral meta sourceEnvironment
   serviceInstances{…} volumeInstances{…} }`.
   **This single JSON is the backbone of the import.** It contains services, sources, build,
   deploy, networking, variables (with values when `decryptVariables` is true, except sealed
   ones), shared variables, volumes, buckets and groups. [schema; the exact behaviour of
   `decryptVariables` on sealed variables and registry passwords is [inferred]: verify on a test
   project.]
3. Fill the gaps that are not in `EnvironmentConfig`:
   - `serviceInstance(environmentId, serviceId)`: `healthcheckType`, `healthcheckCommand`,
     `hideUnhealthyReplicas`, `edgeConfig`, `railwayConfigFile`, `nextCronRunAt`, `source`,
     `latestDeployment`.
   - `serviceInstanceLimits(environmentId, serviceId)` (CPU / memory caps).
   - `deploymentTriggers(projectId, environmentId, serviceId)` (repo, branch, `checkSuites` =
     wait-for-CI) and `serviceInstanceAutoDeployStatus`.
   - `domains(projectId, environmentId, serviceId)` (service and custom domains with
     `targetPort`), `customDomain(id).status` (DNS records, certificate status),
     `tcpProxies(environmentId, serviceId)`.
   - `variables(projectId, environmentId, serviceId, unrendered: true)`: the raw `${{…}}`
     templates, so references survive (the rendered form loses them). Also `Variable.isSealed`
     and `references` through `environment.variables`.
   - `volumeInstanceBackupScheduleList`, `volumeInstanceBackupList` (metadata only).
   - `bucketS3Credentials(bucketId, environmentId, projectId)` (needed to copy objects out).
   - `egressGateways(environmentId, serviceId)` (static IPs, so the user can update allowlists).
   - `notificationRules(workspaceId, projectId)` (webhooks, alert routing),
     `observabilityDashboards(environmentId)` (monitors).
   - `signals(owner)` (feature flags), `templateSourceForProject`, `project.featureFlags`,
     `Service.featureFlags` (for example skipped builds).
   - Optional history: `deployments`, `deploymentLogs`, `buildLogs`, `httpLogs`, `metrics`,
     `environmentPatches` (change history), all within the plan's retention.
4. Optionally, if the repo has them, read `.railway/railway.ts` (evaluate with the `railway`
   package) or `railway.json`/`.toml`, and apply its overrides **for the target environment
   name**, because config-as-code values override the dashboard at deploy time and are not in
   `EnvironmentConfig`. `Deployment.meta` and `ResolvedFileConfig.propertyFileMapping` on the
   latest deployment show which values actually came from a file.

Rate limit: a Hobby token gets 1,000 requests/hour. A large project (about 10 services × 3
environments × about 8 calls) fits comfortably; batch with GraphQL aliases.

### 7.2 Concept-by-concept mapping

| Railway concept | What Servera must store | Readable via API? | Export gaps / notes |
|---|---|---|---|
| Workspace | name, members + roles (ADMIN/MEMBER/DEPLOYER), preferred region | Yes (`workspace`, `members`) | User accounts, 2FA, SSO and billing are not portable; re-invite users by email |
| Project | name, description, isPublic, PR settings (prDeploys, focused, bot, baseEnvironmentId), members (ADMIN/MEMBER/VIEWER) | Yes | Project tokens cannot be read back (only created), so reissue them |
| Environment | name, ephemeral flag, source environment, PR meta, desired-state doc, patch history | Yes (`config`, `environmentPatches`) | PR environments: usually skip them and recreate on the next PR |
| Staged (uncommitted) changes | Pending patch + message | Yes (`environmentStagedChanges`, values redacted) | Warn the user and import the committed state only |
| Service identity | id map, name, icon, group, template link, kind (repo/image/function/db/template) | Yes | — |
| Source: GitHub | repo, branch, rootDirectory, commitSha, autodeploy on/off, checkSuites (wait-for-CI) | Yes | Servera needs its own GitHub App installation; the Railway App's access does not transfer |
| Source: image | image ref, autoUpdates {type, schedule windows, tagMode}, skipped versions | Yes (skipped versions: [inferred] not exposed) | — |
| Registry credentials | username + password (encrypted) | Username probably yes; **password [inferred] not readable** (redacted in staged-change views, write-only input type) | Ask the user to re-enter |
| Builder + build settings | builder, buildCommand, dockerfilePath, watchPatterns, railpackVersion, nixpacks plan/config path/version, buildEnvironment | Yes | Servera can run Railpack and Nixpacks (both OSS) for build parity. Heroku/Paketo: map to Railpack and warn |
| Start / pre-deploy | startCommand, preDeployCommand[], preDeployTimeoutSeconds | Yes | — |
| Healthcheck | path, timeout, type (HTTP/TCP/EXEC), command | Yes | — |
| Restart policy | type, maxRetries | Yes | — |
| Replicas & regions | numReplicas or multiRegionConfig {region: n} | Yes | Map Railway region IDs to Servera locations (likely one region at first) |
| Resource limits | vCPU, memory (and disk) caps | Yes (`serviceInstanceLimits`, `limitOverride`) | Railway's default is "up to plan max"; Servera needs a default cap policy |
| Cron | cronSchedule (UTC, ≥5 min) | Yes | Execution history is readable but not needed |
| Serverless | sleepApplication | Yes | Servera needs a sleep/wake proxy if it wants this |
| Teardown | overlapSeconds, drainingSeconds | Yes | Also check `RAILWAY_DEPLOYMENT_*` variables |
| Function | runtime image tag + source code (base64 in startCommand) | Yes | Fully portable if Servera ships a Bun function runtime |
| Variables (plain) | name, value, raw template (`${{…}}`), description, isOptional | Yes (`unrendered: true` for templates, `decryptVariables` for values) | Rewrite references whose meaning changes, e.g. `RAILWAY_PRIVATE_DOMAIN`, `RAILWAY_PUBLIC_DOMAIN`, `RAILWAY_TCP_PROXY_*` → Servera equivalents |
| Sealed variables | name + "sealed" flag | **Name yes, value NO** (by design) | The user must re-enter the values. Generated DB passwords are usually not sealed |
| Shared variables | per-environment name/value + which services reference them | Yes | — |
| Railway-provided variables | (computed, not stored) | n/a | Servera must inject equivalents: `PORT`, `*_PRIVATE_DOMAIN`, `*_PUBLIC_DOMAIN`, IDs, `RAILWAY_GIT_*`. Keep `RAILWAY_*` aliases for compatibility |
| Config variables | `RAILWAY_DOCKERFILE_PATH`, `RAILWAY_RUN_UID`, `RAILWAY_SHM_SIZE_BYTES`, `NO_CACHE`, `RAILPACK_*`, … | Yes (they are ordinary variables) | Interpret them in the builder and runtime, do not just pass them through |
| Generated domain `*.up.railway.app` | host + targetPort | Yes | **Not portable.** Servera issues its own hostname. Optionally keep the Railway service as a redirect until cutover |
| Custom domain | domain, targetPort, wildcard flag | Yes (+ DNS and cert status) | The user must change DNS (CNAME/A) to Servera, and certs are re-issued (ACME). Cloudflare-proxied setups need care |
| TCP proxy | applicationPort | Yes | Railway's `host:port` is not portable. Servera allocates its own port and clients must update. DB `*_PUBLIC_URL` variables change |
| Private network | service DNS name (incl. custom `privateNetworkEndpoint`) | Yes | Servera must resolve `<name>.railway.internal` (or rewrite it) so apps with hard-coded hosts keep working |
| Static outbound IPs | enabled flag + current IPs | Yes (`egressGateways`) | IPs are not portable. Tell the user which third-party allowlists to update |
| CDN / edge rules / WAF | cdn config, edge ruleset JSON, under-attack mode | Yes (`edgeConfig`, `cdn`) | Only if Servera implements an edge layer; otherwise report it as "not imported" |
| Tracing | enabled, autoInstrumentation | Yes | Trace data is not imported |
| Volume | name, mountPath, sizeMB, region, backup schedules | Yes (metadata) | **Data is not exportable via the API.** Copy paths: (a) `railway volume files download` / `railway ssh` + `tar`/`scp`/`sftp` from a running service; (b) a temporary "exporter" sidecar that mounts the volume and streams it (requires detaching the volume, since only one service can mount it); (c) for databases, logical dumps through the TCP proxy (`pg_dump`, `mysqldump`, `mongodump`, `redis-cli --rdb`) |
| Volume backups | schedule + retention | Schedules yes; backup **contents not exportable** (restore only inside the same project and environment) | Recreate the schedules in Servera; history starts fresh |
| PITR | enabled flag, archive bucket | Yes (variables + bucket) | WAL/binlog archives sit in a Railway bucket, so they could be copied with S3 credentials, but continuity is not worth it. Re-enable PITR after import |
| Bucket | name, region, (credentials) | Yes, incl. S3 access key/secret via `bucketS3Credentials` | Objects must be copied (rclone / `aws s3 sync`) from `t3.storageapi.dev`; bucket egress is free on Railway. Rewrite services' `BUCKET/ENDPOINT/…` references |
| Database template | engine, image tag, version, HA topology (replicas/coordinators/proxies), PgBouncer, extensions, PITR | Partly (image, variables and cluster services from config; extensions via MCP/DB tools; [inferred] no single "HA config" object) | Map to Servera-managed DB templates. Data via dump/restore or volume copy. Passwords are readable (non-sealed variables), so connection strings can be preserved |
| Groups (canvas) | name, color, icon, collapsed, membership | Yes | Pure UX, easy to keep |
| Templates | template link (for updates) | Yes | Template updates cannot follow after migration; drop the link or map it to a Servera template |
| Feature flags | flags, types, defaults, rules, versions | Yes (`signals`) | Only if Servera builds flags; otherwise export them as JSON |
| Webhooks / notifications | URL, event types, include-preview flag, header names, severities | Yes, but **header values [inferred] not readable** (MCP returns `headerNames` only) | The user re-enters header secrets |
| Monitors | metric, threshold, condition, channels | Yes (`observabilityDashboards`) | — |
| Deployment approvals | — | — | Servera policy: who may trigger deploys |
| Members / tokens / SSH keys | emails, roles | Members yes; token secrets **no** | Reissue tokens |
| Deployment history / images | commit SHAs, statuses | Metadata yes; **images no** (no registry access) | Rebuild from source (commit SHA) on Servera; rollback history starts fresh |
| Logs / metrics / traces | — | Yes, within retention | Usually not imported (optional archival) |
| Config-as-code files | file path + content | Path yes; content lives in the repo | Parse `railway.json/toml` (until 2027-01-01) and `.railway/railway.ts`; translate to Servera's config |
| Docker Compose origin | — | n/a | Servera could also offer a Compose import |

### 7.3 What cannot be exported (summary)

1. **Sealed variable values**: by design, not even with `decryptVariables`.
2. **Secrets the user typed into write-only fields**: registry passwords, webhook header values,
   API and project tokens [inferred for the first two].
3. **Volume contents, backup contents, PITR continuity**: no API download. They need a
   data-copy step (SSH/sftp, the CLI's volume files commands, an exporter sidecar, or engine-level
   dumps via the TCP proxy) and a short write freeze for consistency.
4. **Bucket objects**: exportable, but by copying with S3 credentials, not through GraphQL.
5. **Built images and rollback history**: rebuild from source.
6. **Railway-owned network identities**: `*.up.railway.app`, `*.proxy.rlwy.net:<port>`,
   `*.railway.internal` (needs an alias or a rewrite), static egress IPs, Railway Domains
   registrar state (domains bought via Railway must be **transferred out**, with a 60-day lock).
7. **Platform-side features without Servera equivalents** (report them, do not silently drop
   them): edge rules / WAF / CDN, HA database topologies, tracing, automations, agents, sandboxes.

### 7.4 Suggested Servera data model (derived)

- `Workspace`, `Member(role)`, `Project`, `Environment(kind: persistent|ephemeral, sourceEnvId,
  prMeta)`, `Service`, `Volume`, `Bucket`, `Group`.
- `EnvironmentConfig` (JSON, versioned, etag) as the single desired-state document per
  environment, shaped like Railway's, so imports are almost a one-to-one copy;
  `EnvironmentPatch(status: staged|applying|committed|failed, message, author)`.
- `Deployment(status enum as Railway's, configSnapshot, variablesSnapshot, commitSha, image
  digest, trigger)`, `DeploymentInstance(replica)`, `CronExecution`.
- `Domain(kind: generated|custom, host, targetPort, certStatus)`, `TcpProxy(appPort, publicPort)`.
- `Variable(scope: service|shared, name, rawValue (template), encryptedValue, sealed, optional)`
  with a reference resolver for `${{Svc.VAR}}` and `${{shared.VAR}}` and dependency-ordered
  batch deploys.
- `ImportRecord(railwayId → serveraId, source fingerprint, unresolved items[])` so the importer
  can be re-run idempotently and show a "needs your input" checklist (sealed variables, registry
  passwords, DNS changes, data copy).

---

## 8. Must-have feature list for Railway-like parity (prioritised)

**P0, required for importing typical projects and day-to-day UX**

1. Projects → environments → services, with a canvas-style overview and groups.
2. Per-environment desired-state document plus **staged changes** (diff, discard, commit
   message, deploy / commit-without-deploy) and history.
3. Sources: GitHub repo (branch, root directory, watch paths, autodeploy, wait-for-CI), Docker
   image (public and private registry), CLI upload (`up`).
4. Builders: **Railpack** (default) and **Dockerfile** (auto-detect, custom path, build args from
   variables); Nixpacks for legacy imports.
5. Build, start and pre-deploy commands (+ timeout); healthcheck path and timeout; restart policy;
   overlap and draining (zero-downtime cutover).
6. Variables: service, shared, **reference variables** (`${{…}}`), sealed variables,
   Railway-compatible provided variables (`PORT`, `RAILWAY_*` aliases), raw `.env` editor.
7. Public networking: generated domain, custom domains with auto TLS and target ports; TCP
   proxy; private DNS between services (with a `.railway.internal` alias).
8. Volumes (one per service, mount path, resize) and scheduled + manual backups with restore.
9. Database templates: Postgres, MySQL, Redis, Mongo (standalone), with the same variable names.
10. Deployments: statuses, logs (build, deploy, HTTP), redeploy, restart, rollback, cancel,
    remove.
11. Cron services; replicas (single region); CPU/memory limits.
12. Importer + a CLI with `link / up / logs / run / shell / variables / environment` verbs.

**P1, strong parity**

PR environments (incl. focused and bot), environment duplicate and sync, metrics and alerts
(monitors) with webhooks, buckets (S3-compatible), functions (Bun single file), serverless sleep,
image auto-updates with maintenance windows, deployment approvals, PITR for Postgres and MySQL,
PgBouncer, Postgres extensions UI, a public API and an MCP server, IaC file
(`.railway/railway.ts`-compatible import), templates.

**P2, nice to have / later**

HA database clusters, multi-region replicas, CDN, edge rules and WAF, static egress IPs, tracing
(OTLP), log query language, feature flags, agent features (automations, sandboxes, cloud agents),
Railway-Domains-style registrar, enterprise RBAC, SAML and audit logs.

---

## 9. Open questions to verify against a real project (read-only)

1. Does `environment.config(decryptVariables: true)` return values for **all** non-sealed
   variables, including those of database templates? Is `deploy.registryCredentials.password`
   redacted?
2. Exact semantics of `healthcheckType: TCP|EXEC` and `healthcheckCommand` (not yet in the docs).
3. Whether `edgeConfig.edgeRules` and CDN settings round-trip through `EnvironmentConfig.cdn` or
   only through `updateServiceEdgeRules`.
4. HA cluster representation: confirm that `clusterRole` / `parentServiceId` are enough to
   rebuild the topology.
5. Webhook (`NotificationChannel.config`) JSON shape and whether header values are returned.

---

## Sources

- Docs index and full text: https://docs.railway.com/llms.txt, https://docs.railway.com/llms-full.txt
- Basics: https://docs.railway.com/platform/the-basics
- Environments: https://docs.railway.com/environments
- Staged changes: https://docs.railway.com/deployments/staged-changes
- Services: https://docs.railway.com/services
- Deployments: https://docs.railway.com/deployments/reference, https://docs.railway.com/deployments/deployment-actions,
  https://docs.railway.com/deployments/deployment-teardown, https://docs.railway.com/deployments/pre-deploy-command,
  https://docs.railway.com/deployments/healthchecks, https://docs.railway.com/deployments/restart-policy,
  https://docs.railway.com/deployments/scaling, https://docs.railway.com/deployments/regions,
  https://docs.railway.com/deployments/serverless, https://docs.railway.com/deployments/github-autodeploys,
  https://docs.railway.com/deployments/image-auto-updates, https://docs.railway.com/cron-jobs
- Builds: https://docs.railway.com/builds/build-configuration, https://docs.railway.com/builds/railpack,
  https://docs.railway.com/builds/dockerfiles, https://docs.railway.com/builds/private-registries,
  https://docs.railway.com/builds/skipped-builds
- Config as code: https://docs.railway.com/config-as-code/reference, https://railway.com/railway.schema.json
- Infrastructure as code: https://docs.railway.com/infrastructure-as-code,
  https://docs.railway.com/infrastructure-as-code/reference, npm package `railway` 3.17.0 (`railway/iac` types)
- Variables: https://docs.railway.com/variables, https://docs.railway.com/variables/reference
- Functions: https://docs.railway.com/functions
- Volumes: https://docs.railway.com/volumes, https://docs.railway.com/volumes/reference,
  https://docs.railway.com/volumes/backups, https://docs.railway.com/volumes/point-in-time-recovery
- Buckets: https://docs.railway.com/storage-buckets
- Networking: https://docs.railway.com/networking/public-networking,
  https://docs.railway.com/networking/domains/working-with-domains, https://docs.railway.com/networking/tcp-proxy,
  https://docs.railway.com/networking/private-networking/how-it-works,
  https://docs.railway.com/networking/static-outbound-ips, https://docs.railway.com/networking/cdn,
  https://docs.railway.com/networking/edge-rules, https://docs.railway.com/networking/waf,
  https://docs.railway.com/networking/public-networking/specs-and-limits,
  https://docs.railway.com/networking/domains/railway-domains
- Databases: https://docs.railway.com/databases, https://docs.railway.com/databases/postgresql,
  https://docs.railway.com/databases/postgresql-ha, https://docs.railway.com/databases/mysql-ha,
  https://docs.railway.com/databases/redis-ha, https://docs.railway.com/databases/mongo-ha,
  https://docs.railway.com/databases/postgresql-pgbouncer, https://docs.railway.com/databases/postgresql-major-upgrade,
  https://docs.railway.com/databases/database-view, https://docs.railway.com/ai/agent-database-tools
- Observability: https://docs.railway.com/observability, https://docs.railway.com/observability/logs,
  https://docs.railway.com/observability/metrics, https://docs.railway.com/observability/tracing,
  https://docs.railway.com/observability/webhooks, https://docs.railway.com/observability/railql
- Developer surface: https://docs.railway.com/cli, https://docs.railway.com/integrations/api,
  https://docs.railway.com/integrations/api/manage-environments, https://docs.railway.com/integrations/api/manage-variables,
  https://docs.railway.com/integrations/api/manage-volumes, https://docs.railway.com/ai/mcp-server,
  https://docs.railway.com/ai/railway-agent, https://docs.railway.com/ai/automations,
  https://docs.railway.com/cloud-agents, https://docs.railway.com/sandboxes, https://docs.railway.com/feature-flags
- Plans: https://docs.railway.com/pricing/plans, https://docs.railway.com/pricing/free-plan,
  https://docs.railway.com/pricing/cost-control
- Access: https://docs.railway.com/projects/workspaces, https://docs.railway.com/enterprise/environment-rbac,
  https://docs.railway.com/enterprise/access-groups, https://docs.railway.com/enterprise/guardrails,
  https://docs.railway.com/enterprise/audit-logs
- GraphQL schema: introspection of https://backboard.railway.com/graphql/v2 (2026-12-07)
