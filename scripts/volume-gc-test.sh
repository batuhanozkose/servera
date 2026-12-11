#!/usr/bin/env bash
# Removing the data of deleted volumes, and the copy a moved volume leaves behind, against the local
# dev stack with node 2 (scripts/dev-node.sh up):
#
#   1. a deleted service's volume stays on disk through the grace period
#   2. past it, collecting removes it; the volume of a service that runs stays, with its data
#   3. a deleted volume a container still mounts is refused by Docker and stays
#   4. a moved volume's copy on its old server goes a day after the move; the new one stays
#   5. a deleted project's volumes go too, and a second run finds nothing left to do
#
# The grace period (a day) is passed by moving the timestamps back in the control plane's database.
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
cd "$(dirname "$0")/.."
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""
NAME="volume-gc-test"

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }
# on <local|node2> <docker args...>
on() { local n=$1; shift; if [ "$n" = node2 ]; then docker exec servera-node2 docker "$@"; else docker "$@"; fi; }
has_volume() { on "$1" volume inspect "$2" >/dev/null 2>&1 && echo yes || echo no; }
svc_exec() { # service-id cmd...: in the service's container, on whichever node runs it
  local sid=$1 ct n
  shift
  for n in local node2; do
    ct=$(on "$n" ps --filter "label=dev.servera.service=$sid" --format '{{.Names}}' | head -1)
    if [ -n "$ct" ]; then on "$n" exec "$ct" "$@"; return; fi
  done
  return 1
}
wait_active() { # service [not-this-deployment]
  local st="" id=""
  for _ in $(seq 1 120); do
    id=$(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["id"] if d else ""')
    st=$(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["status"] if d else ""')
    [ "$st" = active ] && [ "$id" != "${2:-}" ] && return 0
    case $st in failed|crashed) fail "deployment of $1 is $st" ;; esac
    sleep 2
  done
  fail "deployment of $1 is $st"
}
gc() { # runs the collection, prints what each server did
  api POST /system/volume-gc | tee "$WORK/gc.json" | python3 -c "
import sys,json
for o in json.load(sys.stdin): print('  %s: removed %d (%d KB)%s%s' % (o['node'], o['removed'], o['bytes']>>10, ' failed: %s' % o['failed'] if o.get('failed') else '', ' '+o['error'] if o.get('error') else ''))"
}
volume_of() { psql_cp "select 'servera-vol-' || id from volumes where service_id='$1' and deleted_at is null"; }
age() { psql_cp "update volumes set $1 = now() - interval '2 days' where id::text = '${2#servera-vol-}'" >/dev/null; }

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
N2=$(api GET /nodes | json "([n['id'] for n in d if n['name']=='node2' and n['online']] or [''])[0]")
[ -n "$N2" ] || fail "node 2 is not online (scripts/dev-node.sh up)"
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
START='mkdir -p /data; [ -f /data/kept.txt ] || echo "$HOSTNAME" > /data/kept.txt; exec sleep infinity'
app() { # name: an app on node 1 that writes a file to its volume
  local id cfg
  id=$(api POST "/projects/$P/services" "{\"name\":\"$1\",\"source\":{\"type\":\"image\",\"image\":\"alpine:3.22\"}}" | json 'd["id"]')
  api POST "/services/$id/volumes?environment=$ENV" '{"mountPath":"/data"}' >/dev/null
  cfg=$(api GET "/services/$id/config?environment=$ENV")
  api PUT "/services/$id/config?environment=$ENV" "$(echo "$cfg" | python3 -c "import sys,json; d=json.load(sys.stdin); d['deploy']['startCommand']=sys.argv[1]; print(json.dumps(d))" "$START")" >/dev/null
  api POST "/services/$id/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
  api POST "/services/$id/deployments?environment=$ENV" >/dev/null
  echo "$id"
}
KEEP=$(app keeper); GONE=$(app gone)
wait_active "$KEEP"; wait_active "$GONE"
KEEPVOL=$(volume_of "$KEEP"); GONEVOL=$(volume_of "$GONE")
KEPT=$(svc_exec "$KEEP" cat /data/kept.txt)
[ "$(has_volume local "$GONEVOL")" = yes ] && [ -n "$KEPT" ] || fail "the apps' volumes are not on node 1"
ok "two apps on node 1, each writing to its volume"

step "1. Through the grace period, a deleted service's volume stays"
api DELETE "/services/$GONE" '{"confirmName":"gone"}' >/dev/null
for _ in $(seq 1 30); do [ -z "$(docker ps -aq --filter "label=dev.servera.service=$GONE")" ] && break; sleep 1; done
gc
expect "its data is still on node 1" "$(has_volume local "$GONEVOL")" yes
expect "and not recorded as removed" "$(psql_cp "select purged_at is null from volumes where id::text='${GONEVOL#servera-vol-}'")" t

step "2. Past it, the volume goes; the running app's stays"
age deleted_at "$GONEVOL"
gc
expect "the deleted service's volume is gone from node 1" "$(has_volume local "$GONEVOL")" no
expect "and recorded as removed" "$(psql_cp "select purged_at is not null from volumes where id::text='${GONEVOL#servera-vol-}'")" t
expect "the running app's volume stays" "$(has_volume local "$KEEPVOL")" yes
expect "with its data" "$(svc_exec "$KEEP" cat /data/kept.txt)" "$KEPT"

step "3. A volume a container still mounts is refused, and stays"
# Only a confused record could name one; Docker is the last guard.
age deleted_at "$KEEPVOL"
gc
expect "the collection says why it stays" "$(json "any('in use' in v for o in d for v in (o.get('failed') or {}).values())" <"$WORK/gc.json")" True
expect "the volume is there" "$(has_volume local "$KEEPVOL")" yes
expect "the app still reads its data" "$(svc_exec "$KEEP" cat /data/kept.txt)" "$KEPT"
psql_cp "update volumes set deleted_at = null where id::text='${KEEPVOL#servera-vol-}'" >/dev/null

step "4. A moved volume's old copy goes a day after the move"
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
LIVE=$(api GET "/services/$KEEP/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]')
api POST "/services/$KEEP/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
wait_active "$KEEP" "$LIVE"
expect "the volume is on node 2, with its data" "$(svc_exec "$KEEP" cat /data/kept.txt)" "$KEPT"
expect "its old copy is still on node 1" "$(has_volume local "$KEEPVOL")" yes
gc
expect "within a day of the move, the old copy stays" "$(has_volume local "$KEEPVOL")" yes
age moved_at "$KEEPVOL"
gc
expect "a day after, it is gone from node 1" "$(has_volume local "$KEEPVOL")" no
expect "the copy on node 2 stays" "$(has_volume node2 "$KEEPVOL")" yes
expect "and the app reads its data there" "$(svc_exec "$KEEP" cat /data/kept.txt)" "$KEPT"
expect "the record no longer names the old server" "$(psql_cp "select moved_from_node is null and purged_at is null from volumes where id::text='${KEEPVOL#servera-vol-}'")" t

step "5. A deleted project's volumes go too"
api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null
P=""
for _ in $(seq 1 60); do [ -z "$(on node2 ps -aq --filter "label=dev.servera.service=$KEEP")" ] && break; sleep 1; done
age deleted_at "$KEEPVOL"
gc
expect "the volume is gone from node 2" "$(has_volume node2 "$KEEPVOL")" no
gc
expect "a second run finds nothing left of this test's volumes" "$(psql_cp "select count(*) from volumes where id::text in ('${KEEPVOL#servera-vol-}','${GONEVOL#servera-vol-}') and (purged_at is null or moved_from_node is not null)")" 0

printf '\n\033[1;32mVolume GC test passed.\033[0m\n'
