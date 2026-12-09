#!/usr/bin/env bash
# A database whose new deployment does not start is restored (docs/architecture/overview.md):
#   1. a Postgres database with data
#   2. a deployment that cannot start (an unknown setting): the old one stops first, the new one
#      crashes, and the deployment that was live is restored, unchanged, with its data and address
#   3. the broken settings stay as a pending change; fixed, the next deploy goes live
#
# Usage: scripts/restore-test.sh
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
code() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w'}))" "$1" "${2:-r}"; }
sql() { api POST "/services/$PG/database/query?environment=$ENV" "$(q "$1")" | json 'd["rows"][0][0]'; }
write() { local c; c=$(code POST "/services/$PG/database/query?environment=$ENV" "$(q "$1" w)"); [ "$c" = 200 ] || fail "$1: $(cat "$WORK/body")"; }
node() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$PG'][0]$1"; }
wait_active() {
  for _ in $(seq 1 150); do
    if [ "$(node '["deployment"]["status"]' 2>/dev/null || true)" = active ] &&
      [ "$(code POST "/services/$PG/database/query?environment=$ENV" "$(q 'select 1')")" = 200 ]; then return; fi
    sleep 2
  done
  fail "the database did not become active"
}
addr() {
  docker ps -q --filter "label=dev.servera.service=$PG" | head -n 1 | xargs docker inspect |
    python3 -c "import sys,json; print(''.join(v['IPAddress'] for k, v in json.load(sys.stdin)[0]['NetworkSettings']['Networks'].items() if k.startswith('servera-env-')))"
}
deploy() { # → the deployment's id; waits until it is no longer on its way
  local id st
  id=$(api POST "/services/$PG/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 200); do
    st=$(api GET "/deployments/$id" | json 'd["deployment"]["status"]')
    case "$st" in active | failed | crashed | cancelled) echo "$id"; return ;; esac
    sleep 2
  done
  echo "$id"
}
start_command() {
  local cfg
  cfg=$(api GET "/services/$PG/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['deploy']['startCommand']=sys.argv[1]; print(json.dumps(d))" "$1")
  api PUT "/services/$PG/config?environment=$ENV" "$cfg" >/dev/null
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"restore-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "A database with data"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"restore-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","name":"main","deploy":true}' | json 'd["id"]')
wait_active
write "create table orders (id serial primary key, total int); insert into orders (total) select g from generate_series(1, 400) g"
LIVE=$(node '["deployment"]["id"]')
ADDR=$(addr)
GOOD=$(api GET "/services/$PG/config?environment=$ENV" | json 'd["deploy"]["startCommand"]')
ok "deployment ${LIVE:0:8} at $ADDR"

step "A deployment that cannot start"
start_command "$GOOD -c no_such_setting=1"
BAD=$(deploy)
expect "it fails" "$(api GET "/deployments/$BAD" | json 'd["deployment"]["status"]')" "failed"
contains "its log says the previous one is restored" "$(api GET "/deployments/$BAD/logs?format=json" | json '" ".join(l["line"] for l in d["lines"])')" "Restoring the previous deployment"
for _ in $(seq 1 90); do
  R=$(api GET "/services/$PG/deployments?environment=$ENV&limit=1" | json 'd[0]["trigger"] + "|" + d[0]["status"]')
  [ "$R" = "restore|active" ] && break
  sleep 2
done
expect "the previous deployment is restored and live" "$R" "restore|active"
wait_active
expect "with the data" "$(sql "select count(*) from orders")" "400"
expect "at the same address" "$(addr)" "$ADDR"
expect "on the previous start command" "$(sql "select current_setting('no_such_setting', true) is null")" "t"
expect "the broken settings stay a pending change" "$(node '["settingsChanged"]')" "True"

step "Fixed, the next deploy goes live"
start_command "$GOOD"
NEXT=$(deploy)
expect "it goes live" "$(api GET "/deployments/$NEXT" | json 'd["deployment"]["status"]')" "active"
expect "nothing is pending" "$(node '["settingsChanged"]')" "False"
expect "with the data" "$(sql "select count(*) from orders")" "400"

printf '\n\033[1;32mA failed database deployment restores the previous one.\033[0m\n'
