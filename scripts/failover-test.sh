#!/usr/bin/env bash
# Failover to the standby (ADR 0032, step 2a, H3). Needs the dev stack plus node 2
# (scripts/dev-node.sh up). The database runs on node 2 and its standby on node 1, beside the control
# plane; a long-running client on node 1 writes numbered rows and records each commit it was told
# succeeded.
#
#   1. while node 2 is connected, promotion is refused
#   2. node 2 loses power (docker pause); once it is lost, the standby is promoted with a confirmation
#   3. every commit the client was told succeeded is in the promoted database: nothing lost
#   4. the client writes again through the same name, without a restart; point-in-time recovery
#      reaches times after the failover
#   5. node 2 comes back: its old primary never starts, its data stays as a detached volume
#   6. a new standby follows the promoted database
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
cd "$(dirname "$0")/.."
JAR=$(mktemp)
CREATED=() # "id|name"
N1=""
CLIENT=""
cleanup() {
  docker unpause servera-node2 >/dev/null 2>&1 || true
  [ -n "$CLIENT" ] && docker container rm -f "$CLIENT" >/dev/null 2>&1 || true
  [ -n "$N1" ] && api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null 2>&1 || true
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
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
ctr() { dexec "$2" ps -aq --filter "label=dev.servera.service=$1" | head -1; }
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
acked() { docker logs "$CLIENT" 2>/dev/null | sed -n 's/^ok //p'; }

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")

step "Setup: Postgres on node 2, its standby on node 1, synchronous"
api PATCH "/nodes/$N1" '{"schedulable":false}' >/dev/null
NAME="failover $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
D1=$(wait_active "$PG")
api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null
[ "$(latest "$PG" | json 'd[0]["nodeId"]')" = "$N2" ] || fail "Postgres is not on node 2"
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
qw "$PG" "create table acks (id bigint primary key, at timestamptz default now())"
SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N1\"}" | json 'd["standby"]["id"]')
wait_active "$SB" >/dev/null
for _ in $(seq 1 60); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "not synchronous: $(standby)"
PGPW=$(dexec node2 inspect "$(ctr "$PG" node2)" -f '{{range .Config.Env}}{{println .}}{{end}}' | sed -n 's/^POSTGRES_PASSWORD=//p')
NET="servera-env-${ENV//-/}"
IMG=$(docker images --format '{{.Repository}}:{{.Tag}}' | grep -m1 '^servera/postgres:18')
CLIENT="failover-client-$$"
docker run -d --name "$CLIENT" --network "$NET" -e PGPASSWORD="$PGPW" "$IMG" sh -c '
  i=0
  while :; do
    i=$((i+1))
    if psql "postgresql://postgres@postgres.servera.internal:5432/app?connect_timeout=3&keepalives_idle=5&keepalives_interval=2&keepalives_count=3" -qAtc "insert into acks (id) values ($i)" >/dev/null 2>&1; then
      echo "ok $i"
    else
      echo "fail $i"
    fi
    sleep 0.1
  done' >/dev/null
for _ in $(seq 1 30); do [ "$(acked | wc -l)" -ge 20 ] && break; sleep 1; done
[ "$(acked | wc -l)" -ge 20 ] || fail "the client does not write: $(docker logs "$CLIENT" 2>&1 | tail -3)"
ok "primary on node 2, synchronous standby on node 1, the client writing ($(acked | wc -l) commits so far)"

step "1. While node 2 is connected, promotion is refused"
CODE=$(status POST "/services/$PG/standby/promote?environment=$ENV" '{"confirmName":"postgres"}')
[ "$CODE" = 409 ] || fail "promotion answered $CODE while node 2 is connected"
ok "refused (409)"

step "2. Node 2 loses power; once it is lost, the standby is promoted"
docker pause servera-node2 >/dev/null
T0=$(date +%s)
LAST_BEFORE=$(acked | tail -1)
for _ in $(seq 1 120); do
  CODE=$(status POST "/services/$PG/standby/promote?environment=$ENV" '{"confirmName":"postgres"}')
  [ "$CODE" = 200 ] && break
  sleep 2
done
[ "$CODE" = 200 ] || fail "promotion answered $CODE"
TP=$(( $(date +%s) - T0 ))
wait_active "$PG" "$D1" >/dev/null
[ "$(latest "$PG" | json 'd[0]["nodeId"]')" = "$N1" ] || fail "the database does not run on node 1"
ok "promoted ${TP}s after the power cut (the control plane noticed the loss first); the database runs on node 1"

step "3. Every acknowledged commit is in the promoted database"
for _ in $(seq 1 60); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
ACKED=$(acked)
python3 - "$ACKED" <<'PY' >"/tmp/failover-ids.$$"
import sys
ids = sorted(set(int(x) for x in sys.argv[1].split()))
print(",".join(map(str, ids)))
PY
IDS=$(cat "/tmp/failover-ids.$$"); rm -f "/tmp/failover-ids.$$"
N=$(echo "$IDS" | tr ',' '\n' | grep -c .)
HAVE=$(q "$PG" "select count(*) from acks where id in ($IDS)")
[ "$HAVE" = "$N" ] || fail "$((N - HAVE)) of $N acknowledged commits are missing"
ok "all $N acknowledged commits are there (the last before the power cut: ${LAST_BEFORE:-none})"

step "4. The client writes again through the same name"
BEFORE=$(acked | wc -l)
for _ in $(seq 1 120); do [ "$(acked | wc -l)" -gt "$BEFORE" ] && break; sleep 1; done
[ "$(acked | wc -l)" -gt "$BEFORE" ] || fail "the client did not write again: $(docker logs "$CLIENT" 2>&1 | tail -3)"
TW=$(( $(date +%s) - T0 ))
ok "writing again ${TW}s after the power cut, without restarting the client"

step "4b. Point-in-time recovery reaches times after the failover"
# The base backup and the WAL archive were on the lost server: the promoted database takes a base
# backup on its new one at once, so recovery does not wait for the next daily one.
for _ in $(seq 1 90); do
  [ "$(api GET "/services/$PG/backups?environment=$ENV" | json "sum(1 for b in (d if isinstance(d,list) else d.get('backups',[])) if b['kind']=='base' and b['trigger']=='failover' and b['status']=='succeeded')")" -ge 1 ] && break
  sleep 2
done
[ "$(api GET "/services/$PG/backups?environment=$ENV" | json "sum(1 for b in (d if isinstance(d,list) else d.get('backups',[])) if b['kind']=='base' and b['trigger']=='failover' and b['status']=='succeeded')")" -ge 1 ] ||
  fail "no base backup after the failover"
ok "a base backup was taken on node 1 after the failover"
qw "$PG" "create table marks(name text)"
qw "$PG" "insert into marks values ('A')"
sleep 2
TARGET=$(date -u +%Y-%m-%dT%H:%M:%SZ)
sleep 2
qw "$PG" "insert into marks values ('B')"
qw "$PG" "select pg_switch_wal()"
R=$(api POST "/services/$PG/pitr?environment=$ENV" "{\"targetTime\":\"$TARGET\"}" | json 'd["id"]')
wait_active "$R" >/dev/null
for _ in $(seq 1 30); do q "$R" "select 1" >/dev/null 2>&1 && break; sleep 1; done
ROWS=$(q "$R" "select string_agg(name, ',' order by name) from marks")
[ "$ROWS" = "A" ] || fail "restored to $TARGET: rows '$ROWS', want A"
ok "restored to $TARGET, after the failover: A and not B"

step "5. Node 2 comes back: its old primary never starts, its data stays"
docker unpause servera-node2 >/dev/null
for _ in $(seq 1 90); do [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N2'][0]")" = True ] && break; sleep 1; done
for _ in $(seq 1 60); do [ -z "$(ctr "$PG" node2)" ] && break; sleep 2; done
OLD=$(ctr "$PG" node2)
[ -z "$OLD" ] || fail "node 2 still has the old primary's container ($(dexec node2 inspect -f '{{.State.Status}}' "$OLD"))"
PREV=$(docker exec servera-db psql -U servera -d servera -Atc "select name || ' ' || id from volumes where service_id is null and environment_id='$ENV' and name like 'postgres-previous-%'")
[ -n "$PREV" ] || fail "no previous volume recorded"
dexec node2 volume inspect "servera-vol-${PREV#* }" >/dev/null || fail "the previous volume is gone from node 2"
ok "no old primary on node 2; its data kept as ${PREV%% *}"

step "6. A new standby follows the promoted database"
SB2=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N2\"}" | json 'd["standby"]["id"]')
wait_active "$SB2" >/dev/null
for _ in $(seq 1 60); do [ "$(standby | json 'd["state"]')" = streaming ] && break; sleep 2; done
[ "$(standby | json 'd["state"]')" = streaming ] || fail "the new standby does not stream: $(standby)"
TOTAL=$(q "$PG" "select count(*) from acks")
for _ in $(seq 1 30); do [ "$(q "$SB2" "select count(*) from acks" 2>/dev/null)" -ge "$TOTAL" ] && break; sleep 1; done
[ "$(q "$SB2" "select count(*) from acks")" -ge "$TOTAL" ] || fail "the new standby is missing rows"
ok "the new standby on node 2 streams and has all $TOTAL rows"

printf '\n\033[1;32mFailover works.\033[0m\n'
