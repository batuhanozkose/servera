# Config as code

Two files let you keep deployment settings next to your code ([ADR 0013](../adr/0013-config-as-code.md)).

## railway.json / railway.toml (per service, read at build time)

A `railway.json` or `railway.toml` in the service's root directory is read on every build, exactly
as Railway does. Values in the file win over the service settings for that deployment:

```json
{
  "$schema": "https://railway.com/railway.schema.json",
  "build": { "builder": "RAILPACK", "buildCommand": "npm run build" },
  "deploy": {
    "startCommand": "node dist/server.js",
    "preDeployCommand": ["npm run migrate"],
    "healthcheckPath": "/health",
    "healthcheckTimeout": 120,
    "restartPolicyType": "ON_FAILURE",
    "restartPolicyMaxRetries": 5,
    "numReplicas": 2
  }
}
```

| Key | Effect |
|---|---|
| `build.builder` | `RAILPACK` (also `NIXPACKS`), or `DOCKERFILE` |
| `build.buildCommand`, `build.dockerfilePath` | as in the service's build settings |
| `deploy.startCommand`, `preDeployCommand` (string or list, joined with `&&`) | as in the deploy settings |
| `deploy.healthcheckPath`, `healthcheckTimeout` | health check |
| `deploy.restartPolicyType` (`ON_FAILURE`, `ALWAYS`, `NEVER`), `restartPolicyMaxRetries` | restart policy |
| `deploy.numReplicas`, `cronSchedule`, `drainingSeconds` | replicas, cron service, drain window |

Other keys (for example `multiRegionConfig`, `sleepApplication`) are ignored and listed in the build
log. The build log shows `Using settings from railway.json` and which settings it changed.

## servera.json (per environment, applied with the CLI)

```bash
servera config pull                      # write the linked environment to servera.json
servera config pull --with-variables     # include variable values (may contain secrets)
servera config plan                      # what would change
servera config apply                     # apply, then redeploy changed services
servera config apply -f servera.staging.json -e staging --no-deploy
```

The file looks like this:

```json
{
  "project": "shop",
  "environment": "production",
  "sharedVariables": { "LOG_LEVEL": "info" },
  "services": {
    "api": {
      "config": {
        "source": { "type": "repo", "repo": "acme/shop-api", "branch": "main", "autoDeploy": true },
        "deploy": { "replicas": 2, "healthcheckPath": "/health" }
      },
      "variables": { "DATABASE_URL": "${{Postgres.DATABASE_URL}}" },
      "domains": [{ "generated": true }, { "hostname": "api.example.com", "port": 8080 }]
    },
    "Postgres": {
      "template": "postgres",
      "config": { "backup": { "schedule": "0 3 * * *", "retentionDays": 30 } },
      "volumes": ["/var/lib/postgresql"],
      "tcpProxies": [5432]
    }
  }
}
```

- **`config`** is a merge patch of the service settings (`servera variable`/dashboard fields: `source`,
  `build`, `deploy`, `networking`, `backup`); keys you leave out keep their current value.
- **`template`** creates a database from a template when the service does not exist yet.
- **`variables`**, **`domains`**, **`volumes`**, **`tcpProxies`** are created or updated as listed.

### Safety rules

- `apply` shows the plan and asks for confirmation (`-y` in CI).
- Nothing is removed unless you pass `--prune`, and even then only variables, domains and TCP
  proxies. **Services and volumes are never deleted by `apply`**; services missing from the file are
  reported as kept.
- `pull` leaves variable values out unless `--with-variables` is given. Prefer references
  (`${{Service.VAR}}`, `${{shared.VAR}}`) in committed files and keep secrets in Servera.
- After applying, services whose settings, variables or volumes changed are redeployed with their
  current code (`--no-deploy` to skip). A newly created service without a source is left for
  `servera up`.

### In CI

```yaml
- run: servera config apply -y
  env:
    SERVERA_URL: https://servera.example.com
    SERVERA_TOKEN: ${{ secrets.SERVERA_TOKEN }}
```
