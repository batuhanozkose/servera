# Observability

Every environment has a dashboard of its own: **Observability** in the project's rail. It shows the
services of the selected environment side by side, on one time range (15 minutes to 7 days), and
refreshes every 15 seconds while **Live** is on.

An empty environment offers **Start with a Simple Dashboard** (usage, error logs, CPU, memory,
network egress, disk, HTTP requests and latency) or **Add a Block**. Each block can be edited,
made full width, moved and removed from its ⋯ menu; the dashboard is saved for everyone in the
workspace who opens the environment.

## Blocks

| Block | What it shows | Source |
|---|---|---|
| Resource Usage | vCPU and memory in use now, volume space, and egress, HTTP requests and 5xx rate over the range | the series below |
| CPU Usage | vCPU per service (1 = one full core) | per-minute samples, 7 days |
| Memory Usage | memory per service, without the reclaimable page cache | per-minute samples, 7 days |
| Network Egress / Ingress | bytes each service sent / received per step | container network counters, per minute, 7 days |
| Disk Usage | space used on each volume | measured every 5 minutes on each node, 7 days |
| HTTP Requests | requests through the edge proxy per service | edge access logs, 24 hours |
| HTTP 5xx Rate | share of responses that were server errors | edge access logs, 24 hours |
| HTTP Latency | 95th percentile response time | edge access logs, 24 hours |
| HTTP Logs | recent requests, optionally only 2xx, 4xx or 5xx | edge access logs |
| Logs | the services' recent output, optionally a search text or errors only | the running containers (last 500 lines each) |

Every block can be limited to some services; by default it covers all of them. A service keeps its
colour in every block (its place in the project), so the same line is the same service everywhere.

"Errors only" keeps lines that say error, fatal, panic, exception or critical, and lines written to
stderr that do not name a calmer level (`LOG:`, `INFO`, `WARN`…): PostgreSQL, for one, writes its
routine log to stderr.

## API

```
GET /api/v1/projects/{id}/observability?environment=&metric=cpu|memory|egress|ingress|disk|requests|errors|latency&since=1h&services=id,id
GET /api/v1/projects/{id}/observability/usage?environment=&since=1h
GET /api/v1/projects/{id}/observability/logs?environment=&services=&q=&errors=true&limit=200
GET /api/v1/projects/{id}/observability/http-logs?environment=&services=&status=5xx&since=1h&limit=200
GET /api/v1/projects/{id}/dashboard?environment=
PUT /api/v1/projects/{id}/dashboard?environment=   {"blocks": [...]}
```

A series answer holds the steps' start times and, per service (or volume), one value per step;
`null` means nothing was measured then (the service was not running). Steps are one minute up to
3 hours, 5 minutes up to 12 hours, 15 minutes up to 48 hours, and one hour beyond.
