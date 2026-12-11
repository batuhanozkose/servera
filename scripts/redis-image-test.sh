#!/usr/bin/env bash
# Redis databases on Valkey's bundle (ADR 0027) end to end against the local dev stack:
#   1. a new Redis runs Valkey 9's bundle as the valkey user, with JSON, Search and Bloom filters
#   2. an image without the modules is refused while the database holds their data
#   3. an older Valkey is refused: it cannot read what the newer one wrote
#   4. once the module data is gone, the plain image is accepted (and still not run as root)
#   5. Update moves it back to the bundle, and a database started the old way (the server
#      itself, as root) is moved to the entrypoint on its next deploy
#   6. Redis itself (its official image): Redis 8.2 as the redis user, JSON, time series and vector
#      sets built in, the browser, a backup and its drill, a new password; moving it to Valkey's
#      bundle is refused (Valkey cannot read Redis 8's data, nor hold its time series)
#
# Usage: scripts/redis-image-test.sh
set -euo pipefail
# shellcheck source=scripts/lib/dev-docker.sh
source "$(dirname "$0")/lib/dev-docker.sh"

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
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w'}))" "$1" "${2:-r}"; }
cmd() { api POST "/services/$RD/database/query?environment=$ENV" "$(q "$1" "${2:-r}")" | json 'd["reply"]'; }
node() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$RD'][0]$1"; }
version() { api GET "/services/$RD/database/version?environment=$ENV" | json "$1"; }
wait_active() {
  for _ in $(seq 1 150); do
    if [ "$(node '["deployment"]["status"]' 2>/dev/null || true)" = active ] && cmd PING >/dev/null 2>&1; then return; fi
    sleep 2
  done
  fail "the database did not become active"
}
set_config() { # python expression on d, the config
  local cfg
  cfg=$(api GET "/services/$RD/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); $1; print(json.dumps(d))")
  api PUT "/services/$RD/config?environment=$ENV" "$cfg" >/dev/null
}
deploy() { # → "status|detail" of the deployment
  local id st
  id=$(api POST "/services/$RD/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 200); do
    st=$(api GET "/deployments/$id" | json 'd["deployment"]["status"] + "|" + d["deployment"]["statusDetail"]')
    case "$st" in active\|* | failed\|* | crashed\|*) echo "$st"; return ;; esac
    sleep 2
  done
  echo "timeout|$st"
}
server_user() { # the user the server runs as (valkey-server, or redis-server as $1)
  dkr "$RD" exec "$(container_of "$RD")" ps -o user,comm | awk -v b="${1:-valkey-server}" '$2 == b { print $1; exit }'
}

cleanup() {
  [ -n "$P" ] && [ "${KEEP:-0}" != 1 ] && api DELETE "/projects/$P" '{"confirmName":"redis-image-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "A new Redis runs Valkey's bundle"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"redis-image-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
RD=$(api POST "/projects/$P/services" '{"template":"valkey","deploy":true}' | json 'd["id"]')
wait_active
expect "Valkey 9's bundle" "$(version 'd["image"]')" "valkey/valkey-bundle:9-alpine"
expect "with its modules" "$(version 'sorted(d["modules"])')" "['bf', 'json', 'ldap', 'search']"
expect "and nothing to update" "$(version 'd["updateImage"]')" ""
expect "the server does not run as root" "$(server_user)" "valkey"
expect "a JSON document is stored" "$(cmd "JSON.SET profile:1 \$ '{\"name\":\"Ada\",\"langs\":[\"go\",\"ts\"]}'" w)" "OK"
cmd 'BF.ADD seen:emails ada@example.com' w >/dev/null
cmd 'SET plain hello' w >/dev/null
expect "JSON works" "$(cmd 'JSON.GET profile:1 $.name')" '["Ada"]'
expect "Bloom filters work" "$(cmd 'BF.EXISTS seen:emails ada@example.com')" "1"

step "An image without the modules is refused while their data is there"
set_config "d['source']['image']='valkey/valkey:9-alpine'"
D=$(deploy)
contains "the deployment fails" "$D" "failed|"
contains "naming the modules" "$D" "bf, json module"
expect "the database keeps running with its data" "$(cmd 'JSON.GET profile:1 $.name')" '["Ada"]'

step "An older Valkey is refused"
set_config "d['source']['image']='valkey/valkey:8-alpine'"
D=$(deploy)
contains "the deployment fails" "$D" "failed|"
contains "it cannot load what the newer one wrote" "$D" "cannot load the data"
expect "the database keeps running" "$(cmd 'GET plain')" "hello"

step "Without module data, the plain image is accepted"
cmd 'DEL profile:1 seen:emails' w >/dev/null
set_config "d['source']['image']='valkey/valkey:9-alpine'"
contains "the deployment goes live" "$(deploy)" "active|"
wait_active
expect "with the data" "$(cmd 'GET plain')" "hello"
expect "no modules" "$(version 'd["modules"]')" "[]"
expect "through the official entrypoint, not as root" "$(server_user)" "valkey"
expect "the bundle is offered" "$(version 'd["updateImage"]')" "valkey/valkey-bundle:9-alpine"

step "Update moves it back to the bundle"
api POST "/services/$RD/database/update-image?environment=$ENV" >/dev/null
contains "the deployment goes live" "$(deploy)" "active|"
wait_active
expect "the modules are back" "$(version 'sorted(d["modules"])')" "['bf', 'json', 'ldap', 'search']"
expect "with the data" "$(cmd 'GET plain')" "hello"

step "A database started the old way moves to the entrypoint"
set_config "d['deploy']['startCommand']='exec valkey-server --requirepass \"\$REDIS_PASSWORD\" --appendonly yes --save 60 1000 --dir /data'"
contains "the deployment goes live" "$(deploy)" "active|"
wait_active
expect "the bundle's modules load" "$(version 'sorted(d["modules"])')" "['bf', 'json', 'ldap', 'search']"
expect "and the server does not run as root" "$(server_user)" "valkey"
expect "with the data" "$(cmd 'GET plain')" "hello"

step "Redis itself, from its official image"
RD=$(api POST "/projects/$P/services" '{"template":"redis","name":"Redis Official","deploy":true}' | json 'd["id"]')
wait_active
expect "Redis 8.2's image" "$(version 'd["image"]')" "redis:8.2-alpine"
expect "the server is Redis" "$(version 'd["server"]')" "redis"
expect "with its modules built in" "$(version 'sorted(m for m in d["modules"] if m in ("ReJSON","bf","search","timeseries","vectorset"))')" "['ReJSON', 'bf', 'search', 'timeseries', 'vectorset']"
expect "nothing to update" "$(version 'd["updateImage"]')" ""
expect "the server does not run as root" "$(server_user redis-server)" "redis"
expect "JSON works" "$(cmd "JSON.SET user:1 \$ '{\"name\":\"Grace\"}'" w)" "OK"
cmd 'TS.CREATE temp:room1' w >/dev/null
cmd 'TS.ADD temp:room1 1700000000000 21.5' w >/dev/null
expect "time series work" "$(cmd 'TS.GET temp:room1' | tr -d '[:space:]')" '[1700000000000,21.5]'
cmd 'VADD points VALUES 2 0.1 0.2 p1' w >/dev/null
expect "vector sets work" "$(cmd 'VCARD points')" "1"
cmd 'SET plain world' w >/dev/null
B=$(api POST "/services/$RD/backups?environment=$ENV&wait=true")
expect "a backup succeeds" "$(echo "$B" | json 'd["status"]')" "succeeded"
D=$(api POST "/services/$RD/backups/drills?environment=$ENV&wait=true")
expect "its restore drill succeeds" "$(echo "$D" | json 'd["status"]')" "succeeded"
api POST "/services/$RD/database/reset-password?environment=$ENV" >/dev/null
for _ in $(seq 1 120); do
  R=$(api GET "/services/$RD/deployments?environment=$ENV&limit=1" | json 'd[0]["trigger"] + "|" + d[0]["status"]')
  case "$R" in password-rotation\|active | *\|failed) break ;; esac
  sleep 2
done
expect "a new password applies" "$R" "password-rotation|active"
wait_active
expect "and the database answers with it" "$(cmd 'GET plain')" "world"

step "Redis is not moved to Valkey"
set_config "d['source']['image']='valkey/valkey-bundle:9-alpine'"
D=$(deploy)
contains "the deployment fails" "$D" "failed|"
expect "the database keeps running with its time series" "$(cmd 'TS.GET temp:room1' | tr -d '[:space:]')" '[1700000000000,21.5]'
expect "on Redis" "$(version 'd["server"]')" "redis"

printf '\n\033[1;32mRedis on Valkey'"'"'s bundle, and Redis itself, work.\033[0m\n'
