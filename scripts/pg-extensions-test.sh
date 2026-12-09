#!/usr/bin/env bash
# Servera's PostgreSQL databases (ADR 0027) end to end against the local dev stack (make pg-images):
#   1. a new Postgres runs Servera's image for its version, in that version's data directory, with
#      the builtin C.UTF-8 collation; 16 can be chosen and runs 16
#   2. an extension that needs nothing at start (vector) is created at once and declared, without a
#      change to deploy
#   3. one that loads at start (pg_cron) is declared and waits: the service has a change to deploy
#      (the "database" section), and nothing else
#   4. after the deploy its library is loaded and Servera created it; the service has no change left
#   5. removing it drops it; its library leaves with the next deploy
#   6. a backup is taken and restored on the new image
#
# Usage: scripts/pg-extensions-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': False}))" "$1"; }
sql() { api POST "/services/$1/database/query?environment=$ENV" "$(q "$2")" | json 'd["rows"][0][0]'; }
node() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$1'][0]$2"; }
wait_active() { # service id, deployment to wait past (optional)
  for _ in $(seq 1 120); do
    st=$(node "$1" '["deployment"]["status"]' 2>/dev/null || true)
    id=$(node "$1" '["deployment"]["id"]' 2>/dev/null || true)
    [ "$st" = active ] && [ "$id" != "${2:-}" ] && return
    sleep 2
  done
  fail "the database did not become active"
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"pg-extensions-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "New databases"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"pg-extensions-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
expect "templates offer 18, 17 and 16" "$(api GET /templates | json '[t.get("versions") for t in d if t["key"]=="postgres"][0]')" "['18', '17', '16']"
PG=$(api POST "/projects/$P/services" '{"template":"postgres","name":"pg18","deploy":true}' | json 'd["id"]')
PG16=$(api POST "/projects/$P/services" '{"template":"postgres","name":"pg16","version":"16","deploy":true}' | json 'd["id"]')
expect "an unknown version is refused" "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/projects/$P/services" -H "Content-Type: application/json" -H "Origin: $URL" -d '{"template":"postgres","version":"12"}')" "422"
wait_active "$PG"
wait_active "$PG16"
expect "18 runs Servera's image" "$(node "$PG" '["config"]["source"]["image"]')" "servera/postgres:18-dev"
expect "and PostgreSQL 18" "$(sql "$PG" "select current_setting('server_version_num')::int / 10000")" "18"
expect "with the builtin C.UTF-8 collation" "$(sql "$PG" "select datlocprovider::text || ':' || datlocale from pg_database where datname = current_database()")" "b:C.UTF-8"
expect "pg_stat_statements loads from the start" "$(sql "$PG" "select current_setting('shared_preload_libraries')")" "pg_stat_statements"
expect "16 runs PostgreSQL 16" "$(sql "$PG16" "select current_setting('server_version_num')::int / 10000")" "16"
expect "in its own data directory" "$(sql "$PG16" "select current_setting('data_directory')")" "/var/lib/postgresql/16/docker"

step "An extension that needs nothing at start"
grep -q False <<<"$(api POST "/services/$PG/database/extensions?environment=$ENV" '{"name":"vector","install":true}' | json 'd["pendingDeploy"]')" && ok "vector is created at once" || fail "vector waited"
expect "it exists" "$(sql "$PG" "select extname from pg_extension where extname = 'vector'")" "vector"
expect "it is declared" "$(api GET "/services/$PG/config?environment=$ENV" | json 'd["database"]["extensions"]')" "['vector']"
expect "and there is nothing to deploy" "$(node "$PG" '["settingsChanged"]')" "False"

step "An extension that loads at start"
expect "pg_cron waits for a deploy" "$(api POST "/services/$PG/database/extensions?environment=$ENV" '{"name":"pg_cron","install":true}' | json 'd["pendingDeploy"]')" "True"
expect "the service has a change to deploy" "$(node "$PG" '["settingsChanged"]')" "True"
expect "named as the database section" "$(api GET "/services/$PG/changes?environment=$ENV" | json 'd["settings"]')" "['database']"
expect "the list shows it waiting" "$(api GET "/services/$PG/database/extensions?environment=$ENV" | json '[(e["declared"], e["installed"]) for e in d if e["name"]=="pg_cron"][0]')" "(True, None)"
OLD=$(node "$PG" '["deployment"]["id"]')
api POST "/services/$PG/deployments?environment=$ENV" >/dev/null
wait_active "$PG" "$OLD"
for _ in $(seq 1 30); do [ "$(sql "$PG" "select count(*) from pg_extension where extname = 'pg_cron'")" = 1 ] && break; sleep 2; done
expect "after the deploy its library is loaded" "$(sql "$PG" "select current_setting('shared_preload_libraries')")" "pg_stat_statements,pg_cron"
expect "and Servera created it" "$(sql "$PG" "select count(*) from pg_extension where extname = 'pg_cron'")" "1"
expect "for the service's database" "$(sql "$PG" "select current_setting('cron.database_name') = current_database()")" "t"
expect "nothing is left to deploy" "$(node "$PG" '["settingsChanged"]')" "False"

step "Removing"
api POST "/services/$PG/database/extensions?environment=$ENV" '{"name":"pg_cron","install":false}' >/dev/null
expect "it is dropped" "$(sql "$PG" "select count(*) from pg_extension where extname = 'pg_cron'")" "0"
expect "and no longer declared" "$(api GET "/services/$PG/config?environment=$ENV" | json 'd["database"]["extensions"]')" "['vector']"
expect "its library leaves with the next deploy" "$(node "$PG" '["settingsChanged"]')" "True"

step "Backups on the new image"
api POST "/services/$PG/database/query?environment=$ENV" '{"query":"create table notes (id int primary key, body text); insert into notes select g, '"'"'n'"'"' || g from generate_series(1, 500) g","write":true}' >/dev/null
expect "a backup is taken" "$(api POST "/services/$PG/backups?environment=$ENV&wait=true" | json 'd["status"]')" "succeeded"
DRILL=$(api POST "/services/$PG/backups/drills?environment=$ENV&wait=true")
expect "and it restores (drill), every row there" "$(echo "$DRILL" | json '(d["status"], d["rows"] >= 500)')" "('succeeded', True)"

printf '\n\033[1;32mPostgreSQL extensions test passed.\033[0m\n'
