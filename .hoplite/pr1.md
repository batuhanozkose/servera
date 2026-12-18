Closes #152

Replaces the 1-second Postgres polling loop in `runtimeLogs` SSE streams with a small coalescing in-memory wake-up feed (`logNotifier` / `logFeed`), following the design from [#152](https://github.com/servera-build/servera/issues/152):

- **Signal only, not lines.** Postgres remains the single source of truth for ordering, row IDs, cursors (`lastTS`, `lastID`), and `storedLine` formatting.
- **Minimal interface.** `logNotifier` (`subscribe` / `notify`) is keyed by `(service_id, environment_id)` with a 1-buffered coalescing channel and non-blocking `notify`, so a second control plane can later swap in Postgres `LISTEN/NOTIFY` without touching `runtimeLogs` or `runLogWriter`.
- **No gap on subscribe.** `streamRuntimeLogs` subscribes **before** reading the initial tail, and `runLogWriter` notifies each distinct `(service, environment)` in the batch **after** `CopyFrom` succeeds.
- **Fallback safety net.** Keeps a 15-second fallback tick next to the keep-alive (reset on each wake-up signal) so a missed signal never stalls a stream, and drains multi-page flushes (> 1,000 lines) immediately on a single wake-up.

## Before / After

Measured against PostgreSQL 16.16 with `runLogWriter` (default 500 ms flush) and an open `/api/v1/services/{id}/logs` SSE stream:

| Metric | Before (`1s` poll) | After (`logFeed` + `15s` fallback) | Improvement |
| :--- | :--- | :--- | :--- |
| Idle stream follow-up DB queries (`5.5s` window after tail) | **5** (`60/min`) | **0** (`4/min` fallback only; `0` between ticks) | **93.3%–100% fewer idle queries** |
| Active stream DB queries | `1/s` regardless of writes | **1 per flush** (fallback timer resets on signal) | Scales with actual writes |
| End-to-end `ingestLogs` → SSE latency (avg, 5 staggered writes) | **862 ms** | **348 ms** | **-59.6% (2.5× faster)** |
| End-to-end `ingestLogs` → SSE latency (max, 5 staggered writes) | **969 ms** (up to ~1.5 s) | **469 ms** (bounded by 500 ms flush) | **-51.6%** |
| Signal publish overhead (`BenchmarkLogFeedNotify`) | — | **81.3 ns/op**, `0 B/op`, `0 allocs/op` | Negligible, non-blocking |

## What Changed

- `internal/server/logs.go` & `internal/server/server.go`: added `logKey`, `logNotifier`, `logFeed`, post-`CopyFrom` distinct-key signaling in `runLogWriter`, and signal-driven `streamRuntimeLogs` with subscribe-before-tail ordering, multi-page draining, and 15 s fallback tick.
- `internal/server/logs_feed_test.go`: `-race` unit tests covering prompt signal-driven delivery without waiting for fallback, zero queries while idle, non-blocking coalescing notifications with slow subscribers, subscribe-before-tail race, fallback recovery, multi-page drain, and `BenchmarkLogFeedNotify`.
- `internal/server/logs_stream_db_test.go`: end-to-end Postgres `-race` test covering `runLogWriter` (`CopyFrom`) → `logFeed` → SSE delivery, zero idle Postgres scans, slow-subscriber isolation, and service key isolation.
- `CHANGELOG.md`: added entry under `Unreleased → Changed`.

## Verification

- `go test -v -race -run 'TestLogFeed|TestRuntimeLogs' ./internal/server/` — **PASS** (all 6 unit tests)
- `SERVERA_TEST_DATABASE_URL=... go test -v -race -run 'TestRuntimeLogsEndToEndWriterToSSE' ./internal/server/` — **PASS**
- `go test -bench=BenchmarkLogFeedNotify -benchmem -run='^$' ./internal/server/` — `81.27 ns/op`, `0 B/op`, `0 allocs/op`
- `go test -race ./internal/...` — **PASS** (all packages)
- `go vet ./internal/...` & `gofmt -l ./internal/server` — clean
