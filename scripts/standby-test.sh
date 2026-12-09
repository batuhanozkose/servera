#!/usr/bin/env bash
# A standby for Postgres (ADR 0032, step 2a, H1). Needs the dev stack plus node 2
# (scripts/dev-node.sh up).
#
#   1. adding a standby does not restart the database; both run with Docker's restart policy "no"
#   2. the standby copies the database and follows it: new rows appear within seconds
#   3. the standby refuses writes
#   4. after the database restarts, the standby follows again
#   4b. commits wait for the standby while it streams; with its server frozen they stop waiting
#      within seconds, and wait again once it is back
#   5. a standby's volume without standby.signal refuses to start as a second primary
#   6. a new environment cloned from this one gets no standby
#   7. removing the standby drops its slot; the database gets its restart policy back, in place
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
cd "$(dirname "$0")/.."
JAR=$(mktemp)
CREATED=() # "id|name"
N1=""
cleanup() {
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
dexec() { local n=$1; shift; if [ "$n" = node2 ]; then docker exec servera-node2 docker "$@"; else docker "$@"; fi; }
ctr() { dexec "$2" ps -q --filter "label=dev.servera.service=$1" | head -1; }
policy() { dexec "$2" inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$(ctr "$1" "$2")"; }
q() { # service sql → the first value
  api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1]}))' "$2")" |
    json 'list(d["rows"][0].values())[0] if isinstance(d["rows"][0], dict) else d["rows"][0][0]'
}
qw() { # service sql (write)
  api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1], "write": True}))' "$2")" >/dev/null
}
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
wait_state() { # state
  local s=""
  for _ in $(seq 1 90); do
    s=$(standby | json 'd["state"]')
    [ "$s" = "$1" ] && return 0
    sleep 2
  done
  fail "standby state is $s, want $1"
}
wait_rows() { # service n
  local got=""
  for _ in $(seq 1 30); do
    got=$(q "$1" "select count(*) from t" 2>/dev/null || true)
    [ "$got" = "$2" ] && return 0
    sleep 1
  done
  fail "$1 has $got rows, want $2"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":false}' >/dev/null # the database goes to node 1

step "Setup: Postgres on node 1 with 1000 rows"
NAME="standby $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
D1=$(wait_active "$PG")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
[ "$(latest "$PG" | json 'd[0]["nodeId"]')" = "$N1" ] || fail "Postgres is not on node 1"
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
qw "$PG" "create table t (id int primary key, v text); insert into t select g, md5(g::text) from generate_series(1, 1000) g"
[ "$(q "$PG" "select count(*) from t")" = 1000 ] || fail "setup rows"
BEFORE=$(policy "$PG" local)
[ "$BEFORE" != "no" ] || fail "a database without a standby must restart on its own"
C1=$(ctr "$PG" local)
ok "Postgres on node 1, 1000 rows, restart policy $BEFORE"

step "1. Adding a standby does not restart the database"
OUT=$(api POST "/services/$PG/standby?environment=$ENV" '{}')
SB=$(echo "$OUT" | json 'd["standby"]["id"]')
WHERE=$(echo "$OUT" | json 'd.get("node") or ""')
[ -z "$WHERE" ] || [ "$WHERE" = "node2" ] || fail "standby placed on $WHERE"
wait_active "$SB" >/dev/null
[ "$(latest "$SB" | json 'd[0]["nodeId"]')" = "$N2" ] || fail "the standby is not on node 2"
[ "$(ctr "$PG" local)" = "$C1" ] || fail "the database's container was replaced"
for _ in $(seq 1 30); do [ "$(policy "$PG" local)" = "no" ] && break; sleep 1; done
[ "$(policy "$PG" local)" = "no" ] || fail "the database's restart policy is $(policy "$PG" local), want no"
[ "$(policy "$SB" node2)" = "no" ] || fail "the standby's restart policy is $(policy "$SB" node2), want no"
ok "same container; both run with restart policy no"

step "2. The standby copies the database and follows it"
wait_state streaming
wait_rows "$SB" 1000
qw "$PG" "insert into t select g, 'new' from generate_series(1001, 1500) g"
T0=$(date +%s)
wait_rows "$SB" 1500
ok "1000 rows copied; 500 new rows on the standby within $(( $(date +%s) - T0 ))s; $(standby | json '"lag %s bytes, %s" % (d["lagBytes"], d.get("sync",""))')"

step "3. The standby refuses writes"
if qw "$SB" "insert into t values (99999, 'no')" 2>/dev/null; then fail "the standby took a write"; fi
ok "read-only"

step "4. After the database restarts, the standby follows again"
api POST "/deployments/$D1/restart" >/dev/null
sleep 5
for _ in $(seq 1 60); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
wait_state streaming
qw "$PG" "insert into t select g, 'after restart' from generate_series(1501, 1600) g"
wait_rows "$SB" 1600
ok "streaming again; rows written after the restart arrived"

step "4b. Commits wait for the standby while it streams, and stop waiting when it is gone"
for _ in $(seq 1 30); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "the standby is not synchronous: $(standby)"
docker pause servera-node2 >/dev/null
trap 'docker unpause servera-node2 >/dev/null 2>&1 || true; cleanup' EXIT
T0=$(date +%s)
qw "$PG" "insert into t values (1601, 'while the standby is gone')"
WAITED=$(( $(date +%s) - T0 ))
[ "$WAITED" -le 20 ] || fail "a commit waited ${WAITED}s for a standby that was gone"
[ "$(standby | json 'd.get("sync") or "none"')" != sync ] || fail "still synchronous without the standby"
docker unpause servera-node2 >/dev/null
for _ in $(seq 1 60); do [ "$(standby | json 'd.get("sync","")')" = sync ] && break; sleep 2; done
[ "$(standby | json 'd.get("sync","")')" = sync ] || fail "not synchronous again after the standby came back: $(standby)"
wait_rows "$SB" 1601
ok "synchronous while streaming; with node 2 frozen a commit waited ${WAITED}s, then async; synchronous again once back"

step "5. A standby's volume without standby.signal refuses to start"
SC=$(ctr "$SB" node2)
dexec node2 exec "$SC" sh -c 'rm "$PGDATA/standby.signal"'
SD=$(latest "$SB" | json 'd[0]["id"]')
api POST "/deployments/$SD/restart" >/dev/null || true
for _ in $(seq 1 30); do
  dexec node2 logs "$SC" 2>&1 | grep -q "refusing to start a second primary" && break; sleep 1
done
dexec node2 logs "$SC" 2>&1 | grep -q "refusing to start a second primary" || fail "the standby started without standby.signal"
dexec node2 exec "$SC" true 2>/dev/null && fail "the standby container still runs"
ok "it stopped with: refusing to start a second primary"

step "6. A cloned environment gets no standby"
E2=$(api POST "/projects/$PID/environments" "{\"name\":\"clone\",\"from\":\"$ENV\"}" | json 'd["id"]')
NAMES=$(api GET "/projects/$PID/canvas?environment=$E2" | json '",".join(sorted(s["service"]["name"] for s in d["services"]))')
[ "$NAMES" = "postgres" ] || fail "the clone has: $NAMES"
ok "the clone has only postgres"

step "7. Removing the standby drops its slot; the database gets its restart policy back, in place"
api DELETE "/services/$PG/standby?environment=$ENV" >/dev/null
[ "$(standby | json 'd["state"]')" = "none" ] || fail "the standby is still there"
[ "$(q "$PG" "select count(*) from pg_replication_slots where slot_name='servera_standby'")" = 0 ] || fail "the slot is still there"
for _ in $(seq 1 30); do [ "$(policy "$PG" local)" = "$BEFORE" ] && break; sleep 1; done
[ "$(policy "$PG" local)" = "$BEFORE" ] || fail "the database's policy is $(policy "$PG" local), want $BEFORE"
[ "$(ctr "$PG" local)" = "$C1" ] || fail "the database's container was replaced"
[ "$(q "$PG" "select count(*) from t")" = 1601 ] || fail "the database lost rows"
[ -z "$(q "$PG" "select current_setting('synchronous_standby_names')")" ] || fail "commits would still wait for a standby"
qw "$PG" "insert into t values (1602, 'after the standby is gone')"
ok "slot dropped; $BEFORE again on the same container; commits wait for nothing; 1602 rows"

printf '\n\033[1;32mThe standby works.\033[0m\n'
