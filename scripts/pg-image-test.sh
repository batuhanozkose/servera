#!/usr/bin/env bash
# Tests a Servera PostgreSQL image (ADR 0027): it starts the way Servera starts it (builtin C.UTF-8
# collation on 17+, glibc C.UTF-8 on 16, every library that must load at start), every extension it
# ships can be created, and the tools backups need are there.
#
# Usage: scripts/pg-image-test.sh IMAGE MAJOR      e.g. scripts/pg-image-test.sh servera/postgres:18-dev 18
set -euo pipefail
IMAGE=${1:?image}
MAJOR=${2:?major}
NAME=servera-pg-image-test-$MAJOR
ok() { echo "✔ $*"; }
fail() { echo "✖ $*" >&2; exit 1; }
cleanup() { docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

# The libraries Servera may load at start (internal/server/pgextensions.go, preload).
PRELOAD=pg_stat_statements,pg_cron,timescaledb,pgaudit,pg_qualstats,pg_stat_kcache,pg_wait_sampling,set_user,pg_failover_slots,auto_explain
if [ "$MAJOR" -ge 17 ]; then
  LOCALE="--locale-provider=builtin --builtin-locale=C.UTF-8 --encoding=UTF8"
else
  LOCALE="--locale=C.UTF-8 --encoding=UTF8"
fi
docker run -d --name "$NAME" -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=app -e POSTGRES_INITDB_ARGS="$LOCALE" \
  -e PGDATA="/var/lib/postgresql/$MAJOR/docker" "$IMAGE" \
  postgres -c shared_preload_libraries="$PRELOAD" -c cron.database_name=app -c timescaledb.telemetry_level=off >/dev/null
for _ in $(seq 1 60); do docker exec "$NAME" pg_isready -U postgres -d app >/dev/null 2>&1 && break; sleep 1; done
sleep 2
psql() { docker exec "$NAME" psql -U postgres -d app -v ON_ERROR_STOP=1 -qAt "$@"; }

got=$(psql -c "show server_version_num" | cut -c1-2)
[ "$got" = "$MAJOR" ] && ok "PostgreSQL $MAJOR" || fail "server version $got, want $MAJOR"
if [ "$MAJOR" -ge 17 ]; then
  [ "$(psql -c "select datlocprovider::text || ':' || datlocale from pg_database where datname = 'app'")" = "b:C.UTF-8" ] &&
    ok "builtin C.UTF-8 collation" || fail "collation: $(psql -c "select datlocprovider, datlocale from pg_database where datname = 'app'")"
else
  [ "$(psql -c "select datcollate from pg_database where datname = 'app'")" = "C.UTF-8" ] && ok "C.UTF-8 collation" || fail "collation"
fi

# Every extension, except PostGIS's versioned aliases (postgis-3 …), which are not meant to be created.
failed=""
n=0
for e in $(psql -c "select name from pg_available_extensions where name !~ '-[0-9]+$' order by name"); do
  if psql -c "create extension if not exists \"$e\" cascade" >/dev/null 2>"/tmp/$NAME.err"; then
    n=$((n + 1))
  else
    failed="$failed $e ($(head -1 "/tmp/$NAME.err"))"
  fi
done
[ -z "$failed" ] && ok "$n extensions created" || fail "extensions failed:$failed"
for e in vector postgis pg_cron timescaledb age pg_partman h3 pgrouting; do
  grep -q 1 <<<"$(psql -c "select 1 from pg_extension where extname = '$e'")" || fail "$e is missing"
done
ok "pgvector, PostGIS, pg_cron, TimescaleDB, AGE, pg_partman, H3, pgRouting"

# What backups, restore drills and point-in-time recovery run inside the container.
for tool in pg_dump pg_dumpall pg_restore pg_basebackup pg_ctl psql gzip; do
  docker exec "$NAME" sh -c "command -v $tool >/dev/null || test -x /usr/lib/postgresql/$MAJOR/bin/$tool" || fail "$tool missing"
done
ok "backup tools present"
echo "image test passed: $IMAGE"
