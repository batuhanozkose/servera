#!/usr/bin/env bash
# Automatic takeover (ADR 0033), end to end on three servers. Needs the dev stack plus node 2 and
# node 3 (scripts/dev-node.sh up; NODE_NAME=node3 scripts/dev-node.sh up). The database runs on
# node 2, its standby on node 3; node 1 (the control plane's server) is the third voter. A client
# on node 1 writes numbered rows through the database's name and records every commit it was told
# succeeded.
#
#   1. turned on, the register starts "alone" and reaches "sync" once the standby caught up; the
#      voters' network is not reachable from an environment's containers
#   2. the standby's server is lost: the database commits alone, no takeover
#   3. the database's server loses power: the standby takes over by itself, every acknowledged
#      commit is there, the client writes again through the same name
#   4. that server comes back: it does not start the old database; its data is kept
#   5. a new standby; the database's server is cut off from the network but keeps running: it
#      stops its database itself, the standby takes over, nothing acknowledged is lost
#   6. the agent of the database's server restarts: no takeover, the register stays in sync
#   7. turned off: ADR 0032's confirmed takeover applies again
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
  docker unpause servera-node2 servera-node3 >/dev/null 2>&1 || true
  docker network connect servera-system servera-node2 >/dev/null 2>&1 || true
  docker network connect servera-system servera-node3 >/dev/null 2>&1 || true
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
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
dexec() { local n=$1; shift; if [ "$n" = local ]; then docker "$@"; else docker exec "servera-$n" docker "$@"; fi; }
ctr() { dexec "$2" ps -aq --filter "label=dev.servera.service=$1" | head -1; }
running() { dexec "$2" ps -q --filter "label=dev.servera.service=$1" | head -1; }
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
tk() { standby | json "d['takeover']$1"; }
wait_mode() { # mode [seconds]
  local m=""
  for _ in $(seq 1 $(( ${2:-90} / 2 ))); do
    m=$(tk '.get("mode","")')
    [ "$m" = "$1" ] && return 0
    sleep 2
  done
  fail "the register is ${m:-unknown}, want $1 ($(standby | json 'd["takeover"]'))"
}
node_of() { latest "$1" | json 'd[0]["nodeId"]'; }
acked() { docker logs "$CLIENT" 2>/dev/null | sed -n 's/^ok //p'; }
check_acked() { # every commit the client was told succeeded is in the database
  local ids n have
  ids=$(acked | sort -n | uniq | paste -sd, -)
  n=$(echo "$ids" | tr ',' '\n' | grep -c .)
  for _ in $(seq 1 60); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
  have=$(q "$PG" "select count(*) from acks where id in ($ids)")
  [ "$have" = "$n" ] || fail "$((n - have)) of $n acknowledged commits are missing"
  echo "$n"
}
writes_again() { # the client writes again within $1 seconds
  local before
  before=$(acked | wc -l)
  for _ in $(seq 1 "$1"); do [ "$(acked | wc -l)" -gt "$before" ] && return 0; sleep 1; done
  fail "the client did not write again within $1 s: $(docker logs "$CLIENT" 2>&1 | tail -3)"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2','node3') and n['online'])")" = 3 ] && break; sleep 1; done
[ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2','node3') and n['online'])")" = 3 ] || fail "three servers must be online"
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2'][0]")
N3=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node3'][0]")

step "Setup: Postgres on node 2, its standby on node 3, a client on node 1"
api PATCH "/nodes/$N1" '{"schedulable":false}' >/dev/null
api PATCH "/nodes/$N3" '{"schedulable":false}' >/dev/null
NAME="takeover $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
D1=$(wait_active "$PG")
api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null
api PATCH "/nodes/$N3" '{"schedulable":true}' >/dev/null
[ "$(node_of "$PG")" = "$N2" ] || fail "Postgres is not on node 2"
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
qw "$PG" "create table acks (id bigint primary key, at timestamptz default now())"
SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N3\"}" | json 'd["standby"]["id"]')
wait_active "$SB" >/dev/null
for _ in $(seq 1 60); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "not synchronous: $(standby)"
# The client runs on node 1, which needs the environment's network: a small service there makes it.
api PATCH "/nodes/$N2" '{"schedulable":false}' >/dev/null
api PATCH "/nodes/$N3" '{"schedulable":false}' >/dev/null
HOLD=$(api POST "/projects/$PID/services" '{"name":"holder","source":{"type":"image","image":"traefik/whoami:latest","autoDeploy":false},"variables":{"PORT":"80"}}' | json 'd["id"]')
api POST "/services/$HOLD/deployments?environment=$ENV" >/dev/null
wait_active "$HOLD" >/dev/null
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
api PATCH "/nodes/$N3" '{"schedulable":true}' >/dev/null
[ "$(node_of "$HOLD")" = "$N1" ] || fail "the holder is not on node 1"
PGPW=$(dexec node2 inspect "$(ctr "$PG" node2)" -f '{{range .Config.Env}}{{println .}}{{end}}' | sed -n 's/^POSTGRES_PASSWORD=//p')
NET="servera-env-${ENV//-/}"
IMG=$(docker images --format '{{.Repository}}:{{.Tag}}' | grep -m1 '^servera/postgres:18')
CLIENT="takeover-client-$$"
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
ok "primary on node 2, synchronous standby on node 3, the client writing"

step "1. Turned on: \"alone\" first, \"sync\" once the standby caught up"
[ "$(tk '["available"]')" = True ] || fail "not available: $(tk '.get("reason")')"
OUT=$(api POST "/services/$PG/standby/takeover?environment=$ENV" '{"automatic":true}')
[ "$(echo "$OUT" | json 'd["takeover"]["automatic"]')" = True ] || fail "not on: $OUT"
[ "$(echo "$OUT" | json 'len(d["takeover"]["voters"])')" = 3 ] || fail "voters: $(echo "$OUT" | json 'd["takeover"]["voters"]')"
wait_mode sync 120
[ "$(tk '["epoch"]')" = 1 ] || fail "epoch $(tk '["epoch"]')"
for _ in $(seq 1 30); do [ "$(standby | json 'sum(1 for v in d["takeover"]["voters"] if v["voting"])')" = 3 ] && break; sleep 2; done
[ "$(standby | json 'sum(1 for v in d["takeover"]["voters"] if v["voting"])')" = 3 ] || fail "not all voters serve: $(tk '["voters"]')"
writes_again 10
# An environment's container cannot reach a voter, on its own server or across the mesh: the
# relay turns it away before the agent sees a byte.
I3=$(api GET /nodes | json "[n['meshIndex'] for n in d if n['name']=='node3'][0]")
I2=$(api GET /nodes | json "[n['meshIndex'] for n in d if n['name']=='node2'][0]")
for target in "10.127.0.$I2" "10.127.0.$I3"; do
  OUT=$(dexec node2 run --rm --network "$NET" "$IMG" bash -c "exec 3<>/dev/tcp/$target/7600 && printf 'POST /v1/heartbeat HTTP/1.0\r\nContent-Length: 2\r\n\r\n{}' >&3 && timeout 3 cat <&3" 2>&1 || true)
  if grep -q "HTTP/" <<<"$OUT"; then
    fail "an environment's container got an answer from the voter at $target: $OUT"
  fi
done
# The servers reach each other's voters (the mesh lets servers in, whatever the host firewall).
grep -q -- "-A INPUT -s 10.127.0.0/16 -i servera0 -j ACCEPT" <<<"$(docker exec servera-node2 iptables -S INPUT 2>/dev/null || docker exec servera-node2 iptables-nft -S INPUT)" ||
  fail "node 2 does not let the other servers in on the mesh"
ok "register in sync at epoch 1, three voters serving; environments cannot reach a voter"

step "2. The standby's server is lost: the database commits alone, no takeover"
docker pause servera-node3 >/dev/null
T0=$(date +%s)
wait_mode alone 60
writes_again 30
TA=$(( $(date +%s) - T0 ))
sleep 25 # longer than the lease: no takeover may happen
[ "$(node_of "$PG")" = "$N2" ] || fail "the database moved while its standby was the one lost"
[ "$(tk '["epoch"]')" = 1 ] || fail "epoch changed to $(tk '["epoch"]')"
docker unpause servera-node3 >/dev/null
wait_mode sync 120
ok "commits alone within ${TA}s, no takeover; back in sync once the standby returned"

step "3. The database's server loses power: the standby takes over by itself"
docker pause servera-node2 >/dev/null
T0=$(date +%s)
for _ in $(seq 1 90); do [ "$(tk '["epoch"]')" = 2 ] && break; sleep 2; done
[ "$(tk '["epoch"]')" = 2 ] || fail "no takeover: $(tk '')"
wait_active "$PG" "$D1" >/dev/null
TT=$(( $(date +%s) - T0 ))
[ "$(node_of "$PG")" = "$N3" ] || fail "the database does not run on node 3"
writes_again 120
TW=$(( $(date +%s) - T0 ))
N=$(check_acked)
ok "taken over ${TT}s after the power cut, writing again after ${TW}s; all $N acknowledged commits there"

step "4. Node 2 comes back: it does not start the old database"
docker unpause servera-node2 >/dev/null
for _ in $(seq 1 90); do [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N2'][0]")" = True ] && break; sleep 1; done
sleep 15
[ -z "$(running "$PG" node2)" ] || fail "node 2 runs the old database"
PREV=$(docker exec servera-db psql -U servera -d servera -Atc "select id from volumes where service_id is null and environment_id='$ENV' and name like 'postgres-previous-%' limit 1")
[ -n "$PREV" ] && dexec node2 volume inspect "servera-vol-$PREV" >/dev/null || fail "the old data is not kept on node 2"
ok "no old database on node 2; its data kept"

step "5. A new standby; the database's server is cut off but keeps running"
SB2=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N2\"}" | json 'd["standby"]["id"]')
wait_active "$SB2" >/dev/null
wait_mode sync 180
D3=$(latest "$PG" | json 'd[0]["id"]')
docker network disconnect servera-system servera-node3 >/dev/null
T0=$(date +%s)
for _ in $(seq 1 60); do [ -z "$(running "$PG" node3)" ] && break; sleep 1; done
[ -z "$(running "$PG" node3)" ] || fail "cut off, node 3 kept its database running"
TF=$(( $(date +%s) - T0 ))
for _ in $(seq 1 90); do [ "$(tk '["epoch"]')" = 3 ] && break; sleep 2; done
[ "$(tk '["epoch"]')" = 3 ] || fail "no takeover: $(tk '')"
wait_active "$PG" "$D3" >/dev/null
[ "$(node_of "$PG")" = "$N2" ] || fail "the database does not run on node 2"
writes_again 120
N=$(check_acked)
docker network connect servera-system servera-node3 >/dev/null
for _ in $(seq 1 90); do [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N3'][0]")" = True ] && break; sleep 1; done
sleep 15
[ -z "$(running "$PG" node3)" ] || fail "node 3 started its old database again"
ok "node 3 stopped its database ${TF}s after it was cut off; taken over to node 2, all $N acknowledged commits there; node 3 kept it stopped"

step "6. The agent of the database's server restarts: no takeover"
SB3=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$N3\"}" | json 'd["standby"]["id"]')
wait_active "$SB3" >/dev/null
wait_mode sync 180
docker exec servera-node2 docker restart servera-agent >/dev/null
sleep 30
[ "$(tk '["epoch"]')" = 3 ] || fail "a takeover after an agent restart: $(tk '')"
wait_mode sync 120
writes_again 10
ok "epoch 3, in sync, writing"

step "7. Turned off"
OUT=$(api POST "/services/$PG/standby/takeover?environment=$ENV" '{"automatic":false}')
[ "$(echo "$OUT" | json 'd["takeover"]["automatic"]')" = False ] || fail "still on"
for _ in $(seq 1 30); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "ADR 0032's guard did not take over again: $(standby)"
writes_again 10
N=$(check_acked)
ok "off; the sync guard keeps commits waiting for the standby; all $N acknowledged commits there"

printf '\n\033[1;32mAutomatic takeover works.\033[0m\n'
