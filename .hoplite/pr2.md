Refs #153 (PR 1 of 2: backend session write debouncing; frontend `LogsPage` optimization is a separate PR).

Debounces `Store.SessionUser` writes to **1 minute** (`sessionTouchInterval = time.Minute`), matching the minute-level "Active N minutes ago" display on the Account page while eliminating per-request `UPDATE` traffic on `sessions`.

- **Immediate validity enforcement.** Every call runs a read-only `SELECT` checking `expires_at > now()`, `created_at > now() - maxAge`, and `NOT EXISTS (... disabled_at IS NOT NULL)`. Revocation, expiry, max-age, and disabled users take effect on the very next request with zero debounce lag.
- **ADR 0065 preserved.** When `last_seen_at` is at least 1 minute old, the conditional `UPDATE` refreshes `last_seen_at` and slides `expires_at` (capped at `created_at + maxAge`) only for password sessions (`CASE WHEN sso THEN expires_at ...`), leaving SSO sessions strictly non-sliding.
- **Thundering-herd safe.** Re-checks `last_seen_at <= now() - 1 minute` in the `UPDATE`'s `WHERE` clause so concurrent dashboard requests crossing the 1-minute mark produce a single row update.

## Before / After

Measured against PostgreSQL 16.16 on 1,000 authenticated `SessionUser` calls within a 1-minute window:

| Workload (1,000 `SessionUser` calls) | Metric | Before (`UPDATE` per req) | After (`1m` debounce) | Improvement |
| :--- | :--- | :--- | :--- | :--- |
| Sequential (1 worker) | `sessions` row updates (`n_tup_upd`) | **1,000** | **0** (≤ 1/min across boundary) | **99.9%–100% fewer writes** |
| Sequential (1 worker) | PostgreSQL WAL written | **123,544 B** (120.6 KB) | **0 B** | **100% WAL eliminated** |
| Sequential (1 worker) | Median latency (`p50`) | **139 µs** | **73 µs** | **1.9× faster (-47.5%)** |
| Sequential (1 worker) | Throughput | **7,175 req/s** | **9,220 req/s** | **+28.5%** |
| Concurrent (16 workers, 1 session) | PostgreSQL WAL written | **133,848 B** (130.7 KB) | **0 B** | **100% WAL eliminated** |
| Concurrent (16 workers, 1 session) | `p95` latency | **1.768 ms** | **1.172 ms** | **-33.7% (no row-lock contention)** |

## What Changed

- `internal/server/store.go`: split `SessionUser` into an always-on read-only validity `SELECT` and a conditional `UPDATE` gated on `sessionTouchInterval = time.Minute`.
- `internal/server/session_db_test.go`: Postgres `-race` tests verifying 1-minute debounce, password sliding + `maxAge` cap, ADR 0065 non-sliding SSO sessions even when `last_seen_at` refreshes, concurrent 16-goroutine bursts, and **immediate refusal on the very next request** for disabled users (both store and `/api/v1/me` HTTP 401), expired sessions, past-`maxAge` sessions, and revoked sessions.
- `CHANGELOG.md`: added entry under `Unreleased → Changed`.

## Verification

- `SERVERA_TEST_DATABASE_URL=... go test -v -race -run 'TestSessionUser|TestSignIn|TestDeviceConfirmation' ./internal/server/` — **PASS**
- `SERVERA_TEST_DATABASE_URL=... go test -race ./internal/server/` — **PASS**
- `go test -race ./internal/...` — **PASS** (all packages)
- `go vet ./internal/...` & `gofmt -l ./internal/server` — clean
