# Railway CLI and MCP parity

- **Date:** 2026-12-07
- **Sources:** Railway CLI reference (`https://docs.railway.com/reference/cli-api` and the
  per-command pages for `up`, `variable`, `logs` and global options), and the tool list of
  Railway's MCP server (`mcp.railway.com`) as exposed to agents on 2026-12-07.
- **Rule:** where Railway has it and Servera has the underlying capability, the Servera command or
  tool has the same name and flags ([ADR 0012](../adr/0012-cli-and-mcp.md)). Gaps are listed with
  the reason and where they are planned.

Legend: ✅ same behaviour · ≈ equivalent with a noted difference · ➕ Servera only ·
⏳ planned (milestone) · ✖ not applicable to a self-hosted single-tenant platform.

## CLI

### Global options

| Railway | Servera |
|---|---|
| `-s/--service`, `-e/--environment` | ✅ on every command that targets a service/environment; `-p/--project` too |
| `--json` | ✅ on every listing and result command |
| `-y/--yes` | ✅ on every command that asks for confirmation |
| `-V/--version`, `-h/--help` | ≈ `-v/--version` and `servera version`; `-h/--help` |

### Commands

| Railway | Servera | Notes |
|---|---|---|
| `login [--browserless]` | ✅ `login [URL] [--browserless] [--token]` | device flow approved in the dashboard |
| `logout`, `whoami` | ✅ | |
| `init` | ✅ `init [-n NAME]` | |
| `link`, `unlink` | ✅ | |
| `list` | ✅ | |
| `project` (list/link/delete) | ✅ | |
| `delete` | ✅ | final database backups first |
| `status` | ✅ `status [--json]` | |
| `open`, `docs` | ✅ | |
| `environment` (switch), `environment new`, `environment delete`, `environment link` | ✅ | `new -d/--duplicate` copies an environment |
| `service` (link, status, logs, redeploy, restart, scale) | ✅ | plus `service source connect` |
| `service files browse/download` | ≈ | `browse` lists a directory (no TUI); `download` copies files and directories |
| `add` (`-d`, `-r`, `-i`, `-s`, `-v`) | ✅ | databases: postgres, mysql, redis (Valkey), mongo |
| `up` (`-d/--detach/--no-wait`, `-c/--ci`, `-m`, `--json`, `-y`, `--new`, `--name`, `-w`, `--no-gitignore`, `--path-as-root`, `--verbose`) | ✅ | PATH is always the archive root; builds use the root Dockerfile if present, else Railpack |
| `deploy -t TEMPLATE` | ✅ | |
| `deployment list/up/redeploy` | ✅ | |
| `redeploy`, `restart`, `down` | ✅ | `redeploy --from-source`, `--commit SHA` |
| `scale` | ≈ `scale N` | one region per installation; `REGION=N` arguments are summed |
| `logs` (`-d`, `-b`, `--latest`, `-n`, `-f/--filter`, `-S/--since`, `-U/--until`, `--json`) | ✅ | filter is a case-insensitive substring, not Railway's query language |
| `logs --http` (`--method`, `--status`, `--path`, `--request-id`) | ✅ | [HTTP logs](../guides/http-logs.md); in memory, 24 h |
| `logs --network/--dns` | ⏳ M7 | needs flow and DNS logging in the mesh |
| `variable list/set/delete` (`-k`, `--stdin`, `--skip-deploys`, `--json`), aliases `variables/vars/var` | ✅ | |
| `domain`, `domain list`, `domain status` | ✅ | `domain [DOMAIN] -p PORT`, `domain delete` |
| `volume list/add/delete` | ✅ | |
| `volume browse`, `volume files download` | ≈ | the service must be running; paths stay inside the volume |
| `run`, `shell` | ✅ | |
| `ssh [-- CMD]` | ✅ | through the control plane, audited; works without a TTY |
| `connect [SERVICE]` | ✅ | client runs inside the database container, nothing to install |
| `cron list`, `cron run` | ✅ | |
| `templates search` | ✅ | plus `templates` to list all |
| `metrics` | ≈ current CPU/memory | 7-day per-minute history in the dashboard, the API (`/services/{id}/metrics`) and MCP `get-service-metrics` |
| `postgres pitr status` | ✅ | plus ➕ `postgres pitr --to TIME` (restore into a new service) |
| `postgres ha status`, `postgres pgbouncer status`, `postgres history` | ⏳ | HA and pooling are not offered yet |
| `config init/pull/plan/apply` | ≈ | Servera's own typed `servera.ts` (or `servera.json`) instead of `.railway/railway.ts`, evaluated without Node; multi-environment, `secret()` from CI; `railway.json`/`railway.toml` honoured at build time ([guide](../guides/config-as-code.md), [ADR 0014](../adr/0014-servera-ts.md)) |
| `tcp-proxy create --port N` | ✅ | plus `tcp-proxy list`, `tcp-proxy delete` |
| `private-network status`, `outbound-network …` | ⏳ / ✖ | private networking is always on; static egress IP is the server's IP |
| `cdn …`, `waf …` | ✖ | put a CDN/WAF in front of the edge if needed |
| `bucket …` | ✅ | `servera bucket create/list/credentials [--reset]/delete` ([buckets](../guides/buckets.md)) |
| `functions …` | ✖ | deploy a service instead |
| `sandbox …` | ✖ | |
| `trace …` | ⏳ M7 | OpenTelemetry collection |
| `usage …` | ✖ | no billing; `metrics --all` shows resource use |
| `dev` | ⏳ | run services locally with Docker |
| `agent`, `setup agent`, `skills install` | ✖ | Railway's hosted agent; use any MCP client with `servera mcp` |
| `mcp`, `mcp install` | ✅ | local stdio server; `install --agent claude|cursor|vscode` |
| `api` (GraphQL) | ≈ `api METHOD PATH [JSON]` | Servera's API is REST |
| `completion` | ✅ | |
| `upgrade`, `autoupdate`, `starship` | ⏳ | release packaging comes with M14 |
| ➕ | `backup list/create/restore/drill/drills` | |
| ➕ | `webhook list/add/test/delete`, `monitor list/add/delete` | Railway has these in the dashboard and MCP only |
| ➕ | `node list`, `metrics --all` | |

## MCP tools

| Railway tool | Servera | Notes |
|---|---|---|
| `whoami`, `list-workspaces`, `get-status` | ✅ | `get-status` reports control plane and nodes |
| `list-projects`, `create-project` | ✅ | plus ➕ `delete-project` |
| `describe-environment`, `environment-status` | ✅ | plus ➕ `list-environments`, `create-environment`, `delete-environment` |
| `list-services`, `describe-service`, `get-service-config`, `update-service`, `rename-service`, `create-service`, `delete-service`, `connect-service-source` | ✅ | `update-service` takes a JSON merge patch of the config |
| `create-deployment`, `list-deployments`, `redeploy`, `restart-service`, `get-deployment-diagnosis` | ✅ | plus ➕ `deploy-directory`, `stop-service` |
| `get-logs` | ≈ | build, runtime and HTTP logs; no network/DNS logs yet |
| `list-variables`, `set-variables` | ✅ | plus ➕ shared variables |
| `generate-domain`, `list-domains`, `delete-domain`, `domain-status` | ✅ | |
| `update-domain`, `retry-domain-certificate` | ⏳ | certificates are retried automatically on the next request |
| `create-volume`, `delete-volume` | ✅ | plus ➕ `list-volumes` |
| `update-volume` | ⏳ | volumes have no size limit to change; renaming planned |
| `describe-database`, `list-service-backups`, `create-service-backup`, `restore-service-backup`, `update-service-backup-schedule`, `restore-database-to-time` | ✅ | |
| `delete-service-backup` | ⏳ | backups expire by retention today |
| `get-database-stats`, `audit-database`, `list-database-indexes`, `create-database-index`, `drop-database-index`, `list-database-extensions`, `install-database-extension`, `update-database-extension`, `uninstall-database-extension` | ✅ | Postgres |
| `reset-database-password`, `get-database-password-rotation-progress` | ✅ | [guide](../guides/database-passwords.md) |
| `upgrade-database-major-version`, `get-database-upgrade-status`, `revert-database-major-upgrade` | ⏳ | today: PITR/restore into a new service on the new image |
| `enable-database-feature`, `disable-database-feature` | ⏳ | |
| `run-cron` | ✅ | |
| `get-service-metrics` | ✅ | current values plus stored history with `since` (7 days) |
| `search-templates`, `describe-template`, `deploy-template` | ✅ | |
| `search-docs`, `fetch-docs` | ✅ | documentation embedded in the binary |
| `create-tcp-proxy`, `list-tcp-proxies`, `delete-tcp-proxy` | ✅ | |
| `http-requests`, `http-error-rate`, `http-response-time` | ✅ | last 24 hours |
| `get-trace`, `list-traces`, `get-tracing`, `get-tracing-coverage`, `set-service-tracing` | ⏳ M7 | |
| `create-webhook`, `list-webhooks`, `update-webhook`, `delete-webhook`, `test-webhook` | ✅ | [alerts guide](../guides/alerts.md); Slack and Discord formats |
| `create-monitor`, `list-monitors`, `update-monitor`, `delete-monitor` | ✅ | CPU, memory, restarts, HTTP error rate/latency/traffic |
| `create-bucket`, `delete-bucket`, `get-bucket-credentials`, `reset-bucket-credentials` | ✅ | plus `list-buckets`; `update-bucket` has nothing to update yet (no region choice) |
| `get-staged-changes`, `accept-deploy`, `discard-staged-changes` | ✖ | Servera applies changes directly; config as code (M9) covers review |
| `list-feature-flags`, `get-feature-flag`, `set-feature-flag`, `delete-feature-flag`, `list-beta-features`, `set-beta-feature` | ✖ | Railway product features |
| `create-function`, `get-function-source-code`, `update-function-source-code` | ✖ | |
| automations (`create-automation`, `run-automation`, triggers, runs, `propose-automation`) | ✖ | use cron services |
| cloud agents (`run-cloud-agent-task`, …), `railway-agent` | ✖ | |
| forks (`fork-create`, `fork-exec`, `fork-push`, …), `release-fork` | ✖ | use `create-environment` with `duplicate` |
| `list-dashboard-items`, `purge-cdn-cache` | ✖ | |
| ➕ | `exec-command`, `move-service`, `list-nodes`, `run-restore-drill`, `list-restore-drills` | |

## Keeping this current

Re-read the Railway CLI reference and MCP tool list when updating either, add new rows, and move ⏳
rows to ✅ as features land. `scripts/cli-test.sh` must cover every ✅ row that changes state.
