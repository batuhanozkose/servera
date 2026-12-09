#!/usr/bin/env bash
# Pinned images and image updates (ADR 0029) end to end against the local dev stack and Docker Hub.
# valkey/valkey:8-alpine has moved past Valkey 8.0.1, whose digest stands in for "the image a node
# pulled months ago":
#   1. a database pinned to 8.0.1's digest, then set to the plain tag, keeps running 8.0.1 when
#      deployed again: a database never changes release unless it is updated
#   2. the check finds the update (8.0.1 → the tag's current release) and lists it as attention
#   3. Update deploys the newest image; the update and the attention item go away
#   4. an app set to the plain tag takes the newest image when deployed, and a redeploy of its
#      earlier deployment runs exactly that deployment's image
#
# Usage: scripts/image-updates-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""
TAG=valkey/valkey:8-alpine
OLD=sha256:75010b6854cb5ba6a0b1540d1bd3238541a31e3f8018cd31f9e5b92bb3192fa6 # Valkey 8.0.1 (alpine)

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
set_image() {
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['source']['image']=sys.argv[1]; print(json.dumps(d))" "$2")
  api PUT "/services/$1/config?environment=$ENV" "$cfg" >/dev/null
}
wait_dep() { # deployment id → "status|image"
  local st
  for _ in $(seq 1 300); do
    st=$(api GET "/deployments/$1" | json 'd["deployment"]["status"] + "|" + d["deployment"]["image"]')
    case "$st" in active\|* | failed\|* | crashed\|*) echo "$st"; return ;; esac
    sleep 2
  done
  echo "timeout|$st"
}
deploy() { wait_dep "$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')"; }
updates() { api GET "/projects/$P/image-updates?environment=$ENV" | json "[(u['image'], u['currentVersion'], u['latestVersion']) for u in d if u['serviceId'] == '$1']"; }
attention() { api GET "/projects/$P/canvas?environment=$ENV" | json "[a['title'] for s in d['services'] if s['service']['id'] == '$1' for a in s['attention']]"; }

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"image-updates-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"image-updates-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')

step "A database keeps the release it runs"
DB=$(api POST "/projects/$P/services" '{"template":"valkey","name":"cache"}' | json 'd["id"]')
set_image "$DB" "$TAG@$OLD"
expect "pinned to Valkey 8.0.1's digest, it runs it" "$(deploy "$DB")" "active|$TAG@$OLD"
set_image "$DB" "$TAG"
expect "set to the plain tag and deployed, it keeps 8.0.1" "$(deploy "$DB")" "active|$TAG@$OLD"

step "The check finds the update"
N=$(api POST /image-updates/check | json 'd["updates"]')
[ "$N" -ge 1 ] && ok "the check found $N update(s)" || fail "no update found"
U=$(updates "$DB")
contains "the database's update says where it starts" "$U" "('$TAG', '8.0.1', '8."
LATEST=$(echo "$U" | python3 -c "import sys,ast; print(ast.literal_eval(sys.stdin.read())[0][2])")
contains "and it is listed as attention" "$(attention "$DB")" "A newer image is available"

step "Update deploys the newest image"
D=$(api POST "/services/$DB/image-update?environment=$ENV" | json 'd["id"]')
R=$(wait_dep "$D")
contains "the update goes live" "$R" "active|$TAG@sha256:"
[ "${R#*@}" != "$OLD" ] && ok "on a new digest" || fail "still on 8.0.1"
expect "the update is gone" "$(updates "$DB")" "[]"
expect "and so is the attention item" "$(attention "$DB")" "[]"
V=$(api GET "/services/$DB/database/version?environment=$ENV" | json 'd["version"]')
expect "Valkey says it is $LATEST" "$V" "$LATEST"
contains "with its support" "$(api GET "/services/$DB/database/version?environment=$ENV" | json 'd["support"]["state"]')" "supported"

step "An app takes the newest image when deployed, a redeploy repeats its image"
APP=$(api POST "/projects/$P/services" "{\"name\":\"worker\",\"source\":{\"type\":\"image\",\"image\":\"$TAG@$OLD\"}}" | json 'd["id"]')
cfg=$(api GET "/services/$APP/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['deploy']['startCommand']='valkey-server --port 6380'; print(json.dumps(d))")
api PUT "/services/$APP/config?environment=$ENV" "$cfg" >/dev/null
D1=$(api POST "/services/$APP/deployments?environment=$ENV" | json 'd["id"]')
expect "pinned, it runs 8.0.1" "$(wait_dep "$D1")" "active|$TAG@$OLD"
set_image "$APP" "$TAG"
R=$(deploy "$APP")
contains "set to the plain tag, a deploy takes the newest" "$R" "active|$TAG@sha256:"
[ "${R#*@}" != "$OLD" ] && ok "a new digest" || fail "the app kept 8.0.1"
D3=$(api POST "/deployments/$D1/redeploy" | json 'd["id"]')
expect "a redeploy of the first deployment runs its exact image" "$(wait_dep "$D3")" "active|$TAG@$OLD"

printf '\n\033[1;32mPinned images and image updates work.\033[0m\n'
