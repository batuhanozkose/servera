#!/usr/bin/env bash
# Redis databases on Valkey's bundle (ADR 0027) end to end against the local dev stack:
#   1. a new Redis runs Valkey 9's bundle as the valkey user, with JSON, Search and Bloom filters
#   2. an image without the modules is refused while the database holds their data
#   3. an older Valkey is refused: it cannot read what the newer one wrote
#   4. once the module data is gone, the plain image is accepted (and still not run as root)
#   5. Update moves it back to the bundle, and a database started the old way (the server
#      itself, as root) is moved to the entrypoint on its next deploy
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
server_user() { # the user valkey-server runs as
  dkr "$RD" exec "$(container_of "$RD")" ps -o user,comm | awk '$2 == "valkey-server" { print $1; exit }'
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"redis-image-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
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

printf '\n\033[1;32mRedis on Valkey'"'"'s bundle works.\033[0m\n'
