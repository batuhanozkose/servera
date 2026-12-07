# 0013. Config as code: servera.json for environments, railway.json for builds

- **Status:** Accepted, amended by [0014](0014-servera-ts.md) (typed `servera.ts`)
- **Date:** 2026-12-07

## Context

Settings made in the dashboard are invisible to code review and hard to reproduce in a second
environment or installation. Railway offers two mechanisms: per-service `railway.json` /
`railway.toml` files read at deploy time (deprecated; Railway stops reading them on 2027-01-01),
and project-level infrastructure as code in `.railway/railway.ts` (TypeScript, evaluated by the CLI
into a patch of the environment's configuration with `railway config plan/apply`). Repositories we
migrate still contain `railway.json` files, and losing their settings silently would change how
those apps run.

## Decision

1. **Builds honour `railway.json` / `railway.toml`** in the service's root directory. The agent reads
   the file after checkout; its `build` section (builder, buildCommand, dockerfilePath) overrides the
   service's build settings and its `deploy` section (startCommand, preDeployCommand, healthcheck,
   restart policy, numReplicas, cronSchedule, drainingSeconds) overrides the deploy settings of that
   deployment, as on Railway. Unsupported keys are listed in the build log. The merged configuration
   is stored on the deployment, so rollbacks and redeploys reproduce it.
2. **Environments are described by `servera.json`**, a JSON document with the environment's shared
   variables and, per service, a merge patch of its configuration, variables, domains, volumes and
   TCP proxies. The CLI implements `servera config pull | plan | apply` on top of the public API.
   JSON rather than a programming language: it needs no runtime, diffs well, and an agent or a
   script can write it.
3. **Applying is additive by default.** `apply` creates and updates what the file mentions. It removes
   variables, domains and TCP proxies only with `--prune`, and it never deletes services or volumes:
   deleting data stays an explicit, confirmed action in the dashboard or CLI. Services not in the
   file are reported and left alone.
4. **Secrets stay out of the file by default.** `pull` writes variable values only with
   `--with-variables`; references such as `${{Postgres.DATABASE_URL}}` are the intended way to wire
   services in a committed file.

## Alternatives considered

- **Supporting `.railway/railway.ts`.** It requires a TypeScript runtime and Railway's SDK types,
  and is tied to Railway's environment document. JSON plus `railway.json` covers what our projects use.
- **Server-side apply with staged changes (Railway's model).** More moving parts and state; a CLI
  plan/apply against the API is easier to reason about and reuses permissions and audit logging.
- **Destructive apply (full desired state).** Simpler semantics, but a stale or partial file could
  delete a database. Rejected under the no-data-loss principle.

## Consequences

- A setting can come from three places, in increasing priority: service settings, `servera.json`
  applied to those settings, and `railway.json` in the code for one deployment. The build log says
  when `railway.json` changed something.
- `servera.json` describes one environment. Several environments use several files
  (`servera.production.json`, …) passed with `-f`.
- If Servera later adds a typed configuration language, it must compile to the same document.
