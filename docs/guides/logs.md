# Logs

**Logs** in a project's rail shows every service of the selected environment in one stream. Lines
are kept centrally (ADR 0020): they outlive redeploys and are searchable over the whole retention
period, 7 days by default (`SERVERA_LOG_RETENTION=720h` keeps 30).

The same store feeds a service's **Logs** tab in the inspector (its history across deploys, then
new lines live, with **Open in Logs** for the full search), the dashboard's Logs block, and
`servera logs` / the MCP `get-logs` tool.

## Reading

- The **histogram** shows how many lines each step of the range holds, by level: errors red,
  warnings amber, info blue, debug grey. Hover for counts; click a bar to narrow the range to it.
- **Rows** show the time, the service and the message; the fields of structured (JSON) lines
  follow the message as `name: value`. Errors are tinted red.
- **Click a row** for its detail beside the list: the message, a table of its fields, Servera
  metadata (service, deployment, replica, stream, environment, project) and the raw JSON. Step
  through lines with ↑ ↓, widen the panel, **View in Context** (the lines its service wrote just
  before and after it, whatever the search), **Copy Log as JSON** and **Copy Permalink**.
- **Load older lines** pages back through the range; the edges of the range are marked.
- **Live** (the green pause button) follows new lines every two seconds while a quick range is
  selected; scroll up and the list stops following until you return to the bottom.

## Range

Quick ranges (5 minutes to 30 days) move with the clock; **From** and **Until** fix a window in
your time zone.

## Search

Press `/` to focus the search; Enter runs it. Typing `@` suggests tags, the fields seen in recent
structured lines, and the values of `@service` and `@level`.

| Query | Finds |
|---|---|
| `timeout` | lines whose message contains "timeout" (case-insensitive) |
| `"connection reset"` | a phrase |
| `@service:api` | one service, by name |
| `@level:error` | a level: `debug`, `info`, `warn`, `error` |
| `@deployment:3f2a` | a deployment, by id or its beginning |
| `@replica:api-1` | a replica (container), by name or its beginning |
| `@route:/api/*` | a field of structured lines; `*` is a wildcard |
| `@userId:` | lines that have the field at all |
| `-@level:info` / `-healthcheck` | not |
| `a b` or `a AND b` | both |
| `a OR b` | either; AND binds tighter |

## Levels

A structured line's level comes from its `level`, `severity`, `lvl` or `levelname` field (pino's
numbers too). A plain line is an **error** when it says error, fatal, panic, exception or critical,
or was written to stderr without naming a calmer level (PostgreSQL writes its routine `LOG:` lines
to stderr); a **warning** when it says warn or warning; **debug** when it says debug or trace;
otherwise **info**.

## Export

The download button saves the lines on screen as plain text, JSON (one object per line) or CSV, or
copies them in the same formats.

## API

```
GET /api/v1/projects/{id}/logs?environment=&q=&from=15m&until=&limit=200&before=<cursor>&after=<cursor>
GET /api/v1/projects/{id}/logs/histogram?environment=&q=&from=&until=
GET /api/v1/projects/{id}/logs/attributes?environment=
GET /api/v1/projects/{id}/logs/{logId}/context?environment=&n=50
GET /api/v1/services/{id}/logs?environment=&tail=200[&follow=false]
```

`?services=id,id` narrows any of the project queries to some services. The service endpoint
answers with the last `tail` lines and then, unless `follow=false`, streams new ones as
server-sent `logs` events.

`from` and `until` take RFC 3339 times or durations back from now (`15m`, `24h`). Lines come
oldest first; `before` pages to older lines, `after` returns newer ones (live tail). Cursors come
back as `oldest` and `newest`.
