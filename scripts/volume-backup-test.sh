#!/usr/bin/env bash
# Backups of app volumes (ADR 0035) end to end against the local dev stack: a new app volume is
# backed up daily by default; a backup while the app runs names a file that changed during the copy;
# one with the app paused does not, and the app runs again after it; a restore puts back the files,
# takes a backup of the current contents first, and starts the app again; a database's volume is not
# backed up as files.
#
# Usage: scripts/volume-backup-test.sh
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
status() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
# svc_exec <service-id> <cmd...>: runs a command in the service's container on whichever node runs it.
svc_exec() {
  local sid=$1 ct node
  shift
  ct=$(docker ps --filter "label=dev.servera.service=$sid" --format '{{.Names}}' | head -1)
  if [ -n "$ct" ]; then docker exec "$ct" "$@"; return; fi
  for node in $(docker ps --format '{{.Names}}' -f name='^servera-node[0-9]+$'); do
    ct=$(docker exec "$node" docker ps --filter "label=dev.servera.service=$sid" --format '{{.Names}}' | head -1)
    if [ -n "$ct" ]; then docker exec "$node" docker exec "$ct" "$@"; return; fi
  done
  echo "no running container for service $sid" >&2
  return 1
}
wait_active() {
  local st=""
  for _ in $(seq 1 120); do
    st=$(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["status"] if d else ""')
    [ "$st" = active ] && return 0
    sleep 2
  done
  fail "deployment of $1 is $st"
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"volume-backup-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "An app with a volume"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"volume-backup-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
APP=$(api POST "/projects/$P/services" '{"name":"writer","source":{"type":"image","image":"alpine:3.22"}}' | json 'd["id"]')
api POST "/services/$APP/volumes?environment=$ENV" '{"mountPath":"/data"}' >/dev/null
CFG=$(api GET "/services/$APP/config?environment=$ENV")
expect "a new app volume is backed up daily, kept 7 days" "$(echo "$CFG" | json '(d["backup"].get("schedule"), d["backup"].get("retentionDays"))')" "('17 3 * * *', 7)"
# The app keeps a file it never changes, and appends to another without pause.
START='mkdir -p /data/uploads; [ -f /data/uploads/kept.txt ] || echo kept > /data/uploads/kept.txt; while :; do head -c 262144 /dev/urandom >> /data/busy.log; [ $(stat -c %s /data/busy.log) -gt 33554432 ] && : > /data/busy.log; done'
api PUT "/services/$APP/config?environment=$ENV" "$(echo "$CFG" | python3 -c "import sys,json; d=json.load(sys.stdin); d['deploy']['startCommand']=sys.argv[1]; print(json.dumps(d))" "$START")" >/dev/null
api POST "/services/$APP/deployments?environment=$ENV" >/dev/null
wait_active "$APP"
for _ in $(seq 1 30); do svc_exec "$APP" test -s /data/busy.log && break; sleep 1; done
ok "the app writes to its volume"

step "A backup while the app runs"
B1=$(api POST "/services/$APP/backups?environment=$ENV&wait=true")
expect "it succeeds" "$(echo "$B1" | json '(d["kind"], d["status"])')" "('volume', 'succeeded')"
expect "and names the file that changed during the copy" "$(echo "$B1" | json '"busy.log" in d["statusDetail"] and "Pause the app" in d["statusDetail"]')" "True"
[ "$(echo "$B1" | json 'd["sizeBytes"] > 0 and len(d["sha256"]) == 64')" = True ] && ok "with its size and checksum" || fail "size or checksum missing"

step "A backup with the app paused"
CFG=$(api GET "/services/$APP/config?environment=$ENV")
api PUT "/services/$APP/config?environment=$ENV" "$(echo "$CFG" | python3 -c "import sys,json; d=json.load(sys.stdin); d['backup']['pause']=True; print(json.dumps(d))")" >/dev/null
B2=$(api POST "/services/$APP/backups?environment=$ENV&wait=true")
expect "it succeeds with every file whole" "$(echo "$B2" | json '(d["status"], d["statusDetail"])')" "('succeeded', '')"
B2ID=$(echo "$B2" | json 'd["id"]')
SIZE1=$(svc_exec "$APP" stat -c %s /data/busy.log)
sleep 2
SIZE2=$(svc_exec "$APP" stat -c %s /data/busy.log)
[ "$SIZE1" != "$SIZE2" ] && ok "the app runs again after the pause" || fail "the app did not resume (busy.log stays at $SIZE1 bytes)"

step "A restore"
svc_exec "$APP" sh -c 'rm -rf /data/uploads; echo after > /data/new.txt'
expect "a file is gone before the restore" "$(svc_exec "$APP" sh -c 'test -e /data/uploads/kept.txt && echo there || echo gone')" "gone"
api POST "/backups/$B2ID/restore" >/dev/null
wait_active "$APP"
for _ in $(seq 1 30); do svc_exec "$APP" true 2>/dev/null && break; sleep 1; done
expect "the backup's files are back" "$(svc_exec "$APP" cat /data/uploads/kept.txt)" "kept"
expect "and what came after it is gone" "$(svc_exec "$APP" sh -c 'test -e /data/new.txt && echo there || echo gone')" "gone"
expect "a backup of the contents before it was taken first" "$(api GET "/services/$APP/backups?environment=$ENV" | json 'sum(1 for b in d if b["trigger"]=="pre-restore" and b["status"]=="succeeded")')" "1"
SIZE1=$(svc_exec "$APP" stat -c %s /data/busy.log)
sleep 2
SIZE2=$(svc_exec "$APP" stat -c %s /data/busy.log)
[ "$SIZE1" != "$SIZE2" ] && ok "the app runs again on the restored files" || fail "the app is not writing after the restore"
expect "its deployment stayed live" "$(api GET "/services/$APP/deployments?environment=$ENV&limit=1" | json 'd[0]["status"]')" "active"

step "A database's volume"
DB=$(api POST "/projects/$P/services" '{"template":"valkey","deploy":true}' | json 'd["id"]')
expect "keeps its database backups (dumps), not a copy of its files" "$(api GET "/services/$DB/config?environment=$ENV" | json 'd["backup"].get("schedule")')" "17 3 * * *"
wait_active "$DB"
expect "its backup is a dump" "$(api POST "/services/$DB/backups?environment=$ENV&wait=true" | json 'd["kind"]')" "logical"

printf '\n\033[1;32mVolume backup test passed.\033[0m\n'
