#!/usr/bin/env bash
# Point-in-time recovery to times before a takeover (ADR 0032), from off-site copies. Needs the dev
# stack plus node 2 (scripts/dev-node.sh up). The database runs on node 2, its standby on node 1, and
# off-site storage is an SFTP server.
#
# The last base backup and the WAL archive of the database are on node 2, which is lost; only
# their off-site copies remain. The WAL node 2 had not shipped yet when it was lost is the gap the
# standby's own archive fills: off-site storage is made unreachable for that last stretch, so node 2
# cannot ship it.
#
#   1. the standby archives the WAL it receives, and keeps what its database has not shipped
#   2. node 2 is lost with WAL it never shipped; the standby takes over
#   3. the new primary ships that WAL from the standby's archive
#   4. recovery to a time in WAL node 2 never shipped: from node 2's off-site base backup
#   5. recovery to a time in the last, unfinished segment before the takeover, read from the new
#      timeline's copy of it
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
cd "$(dirname "$0")/.."
JAR=$(mktemp)
CREATED=() # "id|name"
N1=""
cleanup() {
  docker unpause servera-node2 >/dev/null 2>&1 || true
  docker unpause servera-test-sftp >/dev/null 2>&1 || true
  [ -n "$N1" ] && api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null 2>&1 || true
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
  api DELETE /settings/backup-target >/dev/null 2>&1 || true
  docker rm -f servera-test-sftp >/dev/null 2>&1 || true
  rm -f "$JAR"
}
trap cleanup EXIT

api() {
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
status() { curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
dexec() { local n=$1; shift; if [ "$n" = node2 ]; then docker exec servera-node2 docker "$@"; else docker "$@"; fi; }
ctr() { dexec "$2" ps -q --filter "label=dev.servera.service=$1" | head -1; }
q() { api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1]}))' "$2")" |
  json 'list(d["rows"][0].values())[0] if isinstance(d["rows"][0], dict) else d["rows"][0][0]'; }
qw() { api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1], "write": True}))' "$2")" >/dev/null; }
latest() { api GET "/services/$1/deployments?environment=$ENV&limit=1"; }
wait_active() { # service [not-this-deployment]
  local status="" id=""
  for _ in $(seq 1 180); do
    id=$(latest "$1" | json 'd[0]["id"] if d else ""')
    status=$(latest "$1" | json 'd[0]["status"] if d else "none"')
    if [ "$id" != "${2:-}" ]; then
      case $status in
        active) echo "$id"; return 0 ;;
        failed|crashed|cancelled) fail "deployment $status: $(latest "$1" | json 'd[0]["statusDetail"]')" ;;
      esac
    fi
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
standby() { api GET "/services/$PG/standby?environment=$ENV"; }
offsite_wal() { docker exec servera-test-sftp sh -c "find / -path '*/wal/$ENV/$PG/*' -type f 2>/dev/null" | sed 's#.*/##; s#\.age$##' | sort; }
last_shipped() { docker exec servera-db psql -U servera -d servera -Atc "select last_shipped from wal_shipping where service_id='$PG' and environment_id='$ENV'"; }
standby_archive() { dexec local exec "$(ctr "$SB" local)" sh -c 'ls /var/lib/postgresql/wal-archive' | grep -E '^[0-9A-F]{24}$' || true; }
restore() { # target-time → the restored service's marks
  local r rows
  r=$(api POST "/services/$PG/pitr?environment=$ENV" "{\"targetTime\":\"$1\"}" | json 'd["id"]')
  wait_active "$r" >/dev/null
  for _ in $(seq 1 30); do q "$r" "select 1" >/dev/null 2>&1 && break; sleep 1; done
  rows=$(q "$r" "select coalesce(string_agg(name, ',' order by name), '') from marks")
  api DELETE "/services/$r?environment=$ENV" '{"skipFinalBackup":true}' >/dev/null 2>&1 || true
  echo "$rows"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")

step "Setup: off-site storage, Postgres on node 2 with an off-site base backup, its standby on node 1"
docker rm -f servera-test-sftp >/dev/null 2>&1 || true
docker run -d --name servera-test-sftp --network servera-system -e PUID=1000 -e PGID=1000 -e PASSWORD_ACCESS=true \
  -e USER_NAME=servera -e USER_PASSWORD=servera lscr.io/linuxserver/openssh-server:latest >/dev/null
SAVED=""
for _ in $(seq 1 30); do
  SFTP_IP=$(docker inspect servera-test-sftp -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}' 2>/dev/null || true)
  if [ -n "$SFTP_IP" ] && api PUT /settings/backup-target "{\"type\":\"sftp\",\"prefix\":\"backups/servera\",\"sftp\":{\"host\":\"$SFTP_IP\",\"port\":2222,\"user\":\"servera\",\"password\":\"servera\",\"insecureIgnoreHostKey\":true}}" >/dev/null 2>&1; then
    SAVED=1
    break
  fi
  sleep 2
done
[ -n "$SAVED" ] || fail "could not save the SFTP target"
api PATCH "/nodes/$N1" '{"schedulable":false}' >/dev/null
NAME="takeover pitr $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
D1=$(wait_active "$PG")
api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null
[ "$(latest "$PG" | json 'd[0]["nodeId"]')" = "$N2" ] || fail "Postgres is not on node 2"
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
qw "$PG" "create table marks(name text)"
B=$(api POST "/services/$PG/base-backups?environment=$ENV&wait=true")
[ "$(echo "$B" | json 'd["status"]')" = succeeded ] || fail "base backup: $B"
for _ in $(seq 1 60); do
  [ "$(api GET "/services/$PG/backups?environment=$ENV" | json "[b['offsiteStatus'] for b in (d if isinstance(d,list) else d.get('backups',[])) if b['kind']=='base'][0]")" = uploaded ] && break
  sleep 2
done
[ "$(api GET "/services/$PG/backups?environment=$ENV" | json "[b['offsiteStatus'] for b in (d if isinstance(d,list) else d.get('backups',[])) if b['kind']=='base'][0]")" = uploaded ] || fail "the base backup was not uploaded"
SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N1\"}" | json 'd["standby"]["id"]')
wait_active "$SB" >/dev/null
for _ in $(seq 1 60); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "not synchronous: $(standby)"
# Node 2 ships what it has archived so far.
qw "$PG" "select pg_switch_wal()"
for _ in $(seq 1 90); do [ -n "$(last_shipped)" ] && break; sleep 2; done
[ -n "$(last_shipped)" ] || fail "node 2 shipped no WAL"
ok "base backup off-site, node 2 shipping WAL (through $(last_shipped)), synchronous standby on node 1"

step "1. The standby archives what it receives, and keeps what node 2 has not shipped"
docker pause servera-test-sftp >/dev/null # from here on, node 2 ships nothing
SHIPPED=$(last_shipped)
qw "$PG" "insert into marks values ('A')"
sleep 2
T1=$(date -u +%Y-%m-%dT%H:%M:%SZ)
sleep 2
qw "$PG" "insert into marks values ('B')"
SEG=$(q "$PG" "select pg_walfile_name(pg_current_wal_lsn())")
qw "$PG" "select pg_switch_wal()"
for _ in $(seq 1 60); do grep -qx "$SEG" <<<"$(standby_archive)" && break; sleep 1; done
grep -qx "$SEG" <<<"$(standby_archive)" || fail "the standby did not archive $SEG: $(standby_archive | tail -3)"
sleep 65 # a WAL shipping round: node 2 cannot ship, and the standby keeps its copy
grep -qx "$SEG" <<<"$(standby_archive)" || fail "the standby pruned $SEG, which node 2 never shipped"
[ "$(last_shipped)" = "$SHIPPED" ] || fail "node 2 shipped meanwhile: $(last_shipped)"
qw "$PG" "insert into marks values ('C')"
sleep 2
T2=$(date -u +%Y-%m-%dT%H:%M:%SZ)
sleep 2
qw "$PG" "insert into marks values ('D')"
ok "A before $T1, B after, in $SEG, which node 2 never shipped (it shipped through $SHIPPED) and the standby keeps; C before $T2, D after, in the next, unfinished segment"

step "2. Node 2 is lost; the standby takes over"
docker pause servera-node2 >/dev/null
docker unpause servera-test-sftp >/dev/null
T0=$(date +%s)
for _ in $(seq 1 120); do
  CODE=$(status POST "/services/$PG/standby/promote?environment=$ENV" '{"confirmName":"postgres"}')
  [ "$CODE" = 200 ] && break
  sleep 2
done
[ "$CODE" = 200 ] || fail "promotion answered $CODE"
wait_active "$PG" "$D1" >/dev/null
[ "$(latest "$PG" | json 'd[0]["nodeId"]')" = "$N1" ] || fail "the database does not run on node 1"
for _ in $(seq 1 60); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
[ "$(q "$PG" "select string_agg(name, ',' order by name) from marks")" = "A,B,C,D" ] || fail "the promoted database has $(q "$PG" "select string_agg(name, ',' order by name) from marks")"
ok "promoted $(( $(date +%s) - T0 ))s after the power cut, with A, B, C and D"

step "3. The new primary ships the WAL node 2 never shipped"
for _ in $(seq 1 120); do grep -qx "$SEG" <<<"$(offsite_wal)" && break; sleep 2; done
grep -qx "$SEG" <<<"$(offsite_wal)" || fail "$SEG is not off-site: $(offsite_wal | tail -5)"
grep -q '^00000002\.history$' <<<"$(offsite_wal)" || fail "the new timeline's history is not off-site"
ok "$SEG and the new timeline's history are off-site"

step "4. Recovery to a time in WAL node 2 never shipped"
ROWS=$(restore "$T1")
[ "$ROWS" = "A" ] || fail "restored to $T1: rows '$ROWS', want A"
ok "restored to $T1 from node 2's off-site base backup: A, not B"

step "5. Recovery to a time in the last, unfinished segment before the takeover"
ROWS=$(restore "$T2")
[ "$ROWS" = "A,B,C" ] || fail "restored to $T2: rows '$ROWS', want A,B,C"
ok "restored to $T2: A, B and C, not D"

printf '\n\033[1;32mRecovery to times before a takeover works.\033[0m\n'
