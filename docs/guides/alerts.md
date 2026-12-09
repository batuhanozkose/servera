# Alerts: notification channels, webhooks and monitors

Servera tells you when something needs attention:

- **Notification channels** (Settings → Notifications, owners) are installation-wide: Slack,
  Discord, Telegram, email or a signed webhook. They receive **platform alerts** (a node went
  offline, a disk is filling up, memory pressure, Servera's own backup failed) and, unless limited to
  platform alerts, the events of every project.
- **Project webhooks** send one project's events to a URL.
- **Monitors** raise events when a service metric crosses a threshold.

## Notification channels and platform alerts

Set up once, in the dashboard (Settings → Notifications) or through the API
(`/api/v1/settings/notifications`, `/api/v1/settings/smtp`):

| Kind | Needs |
|---|---|
| Slack | an incoming webhook URL |
| Discord | a channel webhook URL |
| Telegram | a bot token from @BotFather and the chat ID (your user ID, a group ID or `@channel`) |
| Email | an address, plus SMTP settings (STARTTLS on 587, TLS on 465, or none for a local relay) |
| Webhook | a URL; receives the signed JSON described below, with its own signing secret |

Each channel gets platform alerts and, by default, every project's events (it can be limited to
platform alerts or to some projects through the API). *Send a test* checks it end to end; the list
shows each channel's last delivery. Bot tokens, URLs and SMTP passwords are stored encrypted.

Platform alerts are checked every minute and announced once when they start and once when they end:

| Event | Fires when | Ends when |
|---|---|---|
| `node.offline` / `node.online` | a node's agent has been disconnected for 2 minutes | it reconnects |
| `node.disk_low` / `node.disk_ok` | less than 10% or 5 GB free | more than 15% and 7.5 GB free |
| `node.memory_high` / `node.memory_ok` | more than 95% of memory used for 10 minutes | below 90% twice in a row |
| `node.raid_degraded` / `node.raid_ok` | a software RAID array runs with fewer disks than it has (a disk failed or is being rebuilt) | every disk is back and in sync ([Disks](disks.md)) |
| `node.disk_failing` / `node.disk_healthy` | a disk's SMART check fails or shows warning signs (reallocated or pending sectors, NVMe media errors or critical warnings, 90% of rated wear) | the next check is clean |
| `platform.backup_failed` | the daily backup of Servera's own database failed | (next success) |

Alerts that are open are listed at the top of Settings → Notifications. Their state is stored, so a
restart of the control plane does not repeat or lose them. `scripts/notifications-test.sh` proves
email, Telegram, Slack and webhook delivery, the disk alert and a node going offline and back.

## Webhooks

Dashboard: project → Settings → **Webhooks**. Each webhook has:

- a **name** (shown in the list instead of the URL) and the **URL**;
- the **events** it receives, grouped by Deployments, Backups and Monitors, each marked by
  severity (critical, warning, info). *Problems* picks every critical and warning event,
  *Everything* all of them; any other choice is custom. New webhooks start on *Problems*;
- the **environments** it covers: all (the default, which includes environments added later) or a
  chosen set;
- custom **headers** sent with every request, e.g. `Authorization` for a receiver behind auth. At
  most 20; values are stored encrypted and never shown again (leave a value empty when editing to
  keep it). Headers Servera sets itself (`Content-Type`, `User-Agent`, `X-Servera-*`, `Host`, …)
  cannot be overridden.

The editor also sends a test event and lists the latest deliveries. CLI and MCP:

```bash
servera webhook add https://hooks.slack.com/services/…            # all events
servera webhook add https://example.com/servera --event deployment.failed --event backup.failed
servera webhook list
servera webhook test                 # sends a "test" event and shows the response
servera webhook delete 01a2b3c4 -y
```

MCP tools: `list-webhooks`, `create-webhook`, `update-webhook`, `delete-webhook`, `test-webhook`.

### Events

| Event | When |
|---|---|
| `deployment.started` | a deployment began building |
| `deployment.succeeded` | a deployment went live |
| `deployment.failed` | a build or deployment failed (detail in the payload) |
| `deployment.crashed` | a running deployment's containers stopped |
| `deployment.oom_killed` | a replica was killed for using more memory than its limit (also sent as `deployment.crashed`) |
| `deployment.recovered` | a crashed deployment is healthy again |
| `deployment.restored` | a deployment of a service with a volume failed after its previous one stopped, so the previous one is running again |
| `deployment.removed` | someone stopped a running deployment |
| `backup.failed` | a database backup failed, or its off-site copy failed |
| `backup.drill_failed` | a [restore drill](backups.md#restore-drills) could not restore the latest backup |
| `monitor.triggered` / `monitor.resolved` | a monitor changed state |
| `test` | `servera webhook test` / *Send a test event* |

### Formats

- **Slack** (`hooks.slack.com`) and **Discord** (`discord.com/api/webhooks/…`) URLs receive a message
  in their own format: one line describing the event plus a link to the dashboard.
- **Every other URL** receives Servera's JSON:

  ```json
  {
    "id": "01a2…", "type": "deployment.failed", "timestamp": "2026-12-07T15:04:05Z",
    "message": "api (shop/production) failed to deploy: the container crashed 3 times while starting",
    "url": "https://servera.example.com/projects/…?env=…&service=…",
    "project": {"id": "…", "name": "shop"}, "environment": {"id": "…", "name": "production"},
    "service": {"id": "…", "name": "api"},
    "deployment": {"id": "…", "detail": "…", "commit": "3f2a9c1…", "trigger": "push"}
  }
  ```

  `backup.failed` carries a `backup` object and monitor events a `monitor` object (metric,
  comparison, threshold, value, state) instead of `deployment`.

### Verifying requests

Each request has `X-Servera-Event`, `X-Servera-Delivery` (unique per event), `X-Servera-Timestamp`
and `X-Servera-Signature: sha256=<hex>`, the HMAC-SHA256 of `<timestamp>.<raw body>` with the
webhook's signing secret. The secret is shown once when the webhook is created.

```python
expected = "sha256=" + hmac.new(secret, f"{timestamp}.".encode() + body, hashlib.sha256).hexdigest()
ok = hmac.compare_digest(expected, request.headers["X-Servera-Signature"]) and abs(time.time() - int(timestamp)) < 300
```

### Delivery

Deliveries are asynchronous and never slow down deployments. A failed delivery (network error or
non-2xx answer) is retried after 10 seconds and after one minute. The last 100 deliveries per
webhook are kept (`GET /api/v1/webhooks/{id}/deliveries`), and the webhook list shows the latest
result. Redirects are not followed. Webhook URLs (which for Slack and Discord are secrets
themselves) and signing secrets are stored encrypted; only `scheme://host/…` is ever displayed.
Creating, changing and deleting webhooks needs the project admin role; every change is audited.

### Private and local receivers

Webhooks and notification channels are sent from the control plane, inside the server's network.
So that a webhook cannot be used to reach the server's own services (the database, the agent, a
cloud provider's metadata endpoint), Servera refuses destinations on loopback, private, link-local
and carrier-grade NAT addresses. The check runs on the address actually connected to, so a hostname
that later resolves to a private address is refused too. Error messages never include the URL's
path, where Slack, Discord and Telegram keep their secrets.

If your receiver runs on your own network (a self-hosted chat server, an internal endpoint), allow
it for the whole installation in `/opt/servera/.env` and re-run the installer:

```bash
SERVERA_ALLOW_PRIVATE_DESTINATIONS=true
```

The same setting applies to auto-deploy polling of Git servers on a private network.

## Monitors

Dashboard: service → Settings → **Monitors**. CLI and MCP:

```bash
servera monitor add memory_percent --threshold 90 --for 10      # 10 minutes above 90%
servera monitor add http_error_rate --threshold 5 --for 5       # >5% 5xx over 5 minutes
servera monitor add http_p95_ms --threshold 800 --for 10
servera monitor add http_requests --threshold 1 --below --for 15 # traffic stopped
servera monitor add restarts --threshold 2 --for 30
servera monitor list
servera monitor delete 01a2b3c4 -y
```

MCP tools: `list-monitors`, `create-monitor`, `update-monitor`, `delete-monitor`.

| Metric | Meaning |
|---|---|
| `cpu_percent` | CPU in % of one core, summed over replicas |
| `memory_mb` | memory in MB, summed over replicas |
| `memory_percent` | memory in % of the limit (of the node's memory without a limit) |
| `restarts` | container restarts within the window |
| `http_error_rate` | % of responses that were 5xx within the window ([HTTP logs](http-logs.md)) |
| `http_p95_ms` | 95th percentile response time within the window |
| `http_requests` | requests per minute, averaged over the window |

Monitors are checked every minute by the control plane. Gauges (`cpu_percent`, `memory_*`) must be
over (or under) the threshold at every check for the whole duration; windowed metrics (`http_*`,
`restarts`) are aggregated over the duration and trigger on the first breach. A monitor resolves
after two healthy checks in a row, which avoids flapping. When the service is not running, monitors
have no data and resolve. Monitor state survives control-plane restarts; the breach counters
restart from zero.

Monitors notify through the project's webhooks: add at least one webhook subscribed to
`monitor.triggered`.
