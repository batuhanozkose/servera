# Alerts: webhooks and monitors

Servera tells you when something needs attention by sending events to **webhooks**: a deployment
failed or crashed, a backup (or its off-site copy) failed, or a **monitor** crossed its threshold.
Webhooks belong to a project; monitors belong to a service in an environment.

## Webhooks

Dashboard: project → Settings → **Webhooks**. CLI and MCP:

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
| `deployment.succeeded` | a deployment went live |
| `deployment.failed` | a build or deployment failed (detail in the payload) |
| `deployment.crashed` | a running deployment's containers stopped |
| `deployment.recovered` | a crashed deployment is healthy again |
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
