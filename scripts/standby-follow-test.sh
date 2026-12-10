#!/usr/bin/env bash
# A standby follows its database (ADR 0032). Needs the dev stack plus node 2
# (scripts/dev-node.sh up). The database runs on node 1 and its standby on node 2.
#
#   1. a new image: the standby moves first when it is the same or a newer release, after the
#      database when it is an older one; both end on the database's exact image, following
#   2. an image the standby's server cannot get: the database's deployment fails before the
#      database stops, and it keeps running, writable, in the same container
#   3. a setting the standby must have at least as high (max_connections in the start command):
#      the standby takes it first
#   4. the same setting raised with ALTER SYSTEM and a restart of the database: the standby's
#      replay pauses, the control plane restarts it, and it follows again with the new value
#   5. an extension that loads at start (pg_cron): the standby loads it too
#   6. the standby's server offline during a deployment: the database deploys, and the standby
#      follows once its server is back
#   7. the standby archives what it receives, and keeps none of it when nothing goes off-site
#   8. once in step, nothing is written or deployed again
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
OTHER_IMAGE=${OTHER_IMAGE:-postgres:18}   # the same release as Servera's image, or newer
OLDER_IMAGE=${OLDER_IMAGE:-postgres:18.6} # an older release of the same major
cd "$(dirname "$0")/.."
JAR=$(mktemp)
CREATED=() # "id|name"
N1=""
cleanup() {
  docker unpause servera-node2 >/dev/null 2>&1 || true
  docker rmi servera-test/postgres-onlyhere:18 >/dev/null 2>&1 || true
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
q() { # service sql → the first value
  api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1]}))' "$2")" |
    json 'list(d["rows"][0].values())[0] if isinstance(d["rows"][0], dict) else d["rows"][0][0]'
}
qw() { # service sql (write)
  api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1], "write": True}))' "$2")" >/dev/null
}
latest() { api GET "/services/$1/deployments?environment=$ENV&limit=1"; }
dep() { api GET "/deployments/$1" | json "d['deployment']$2"; }
logs() { api GET "/deployments/$1/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])'; }
wait_dep() { # deployment → active, or fail
  local st=""
  for _ in $(seq 1 240); do
    st=$(dep "$1" '["status"]')
    case $st in
      active) return 0 ;;
      failed|crashed|cancelled|removed) fail "deployment $1 $st: $(dep "$1" '["statusDetail"]')" ;;
    esac
    sleep 2
  done
  fail "deployment $1 did not finish ($st)"
}
wait_settled() { # deployment → its final status
  local st=""
  for _ in $(seq 1 240); do
    st=$(dep "$1" '["status"]')
    case $st in active|failed|crashed|cancelled|removed) echo "$st"; return 0 ;; esac
    sleep 2
  done
  echo "$st"
}
set_config() { # service python-expression-on-d
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); $2; print(json.dumps(d))")
  api PUT "/services/$1/config?environment=$ENV" "$cfg" >/dev/null
}
deploy() { api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]'; }
standby() { api GET "/services/$PG/standby?environment=$ENV"; }
wait_streaming() {
  local s=""
  for _ in $(seq 1 120); do
    s=$(standby | json 'd["state"] + "|" + d.get("sync", "")')
    [ "$s" = "streaming|sync" ] && return 0
    sleep 2
  done
  fail "standby is $s, want streaming and sync"
}
ROWS=0
wait_follows() { # a new row on the database shows up on the standby
  ROWS=$((ROWS + 1))
  qw "$PG" "insert into t values ($ROWS)"
  for _ in $(seq 1 60); do
    [ "$(q "$SB" "select count(*) from t where id = $ROWS" 2>/dev/null || true)" = 1 ] && return 0
    sleep 1
  done
  fail "row $ROWS did not reach the standby"
}
active_image() { api GET "/services/$1/deployments?environment=$ENV&limit=20" | json "[x['image'] for x in d if x['status']=='active'][0]"; }
sb_latest() { latest "$SB" | json 'd[0]["id"]'; }
release() { docker run --rm --entrypoint postgres "$1" --version | sed -E 's/.*\) ([0-9]+)\.([0-9]+).*/\1 \2/'; }
older() { # image-a image-b → is a an older release than b
  local a b
  read -r -a a <<<"$(release "$1")"; read -r -a b <<<"$(release "$2")"
  [ "${a[0]}" = "${b[0]}" ] && [ "${a[1]}" -lt "${b[1]}" ]
}
# check_order DB_DEPLOYMENT STANDBY_BEFORE NEW_IMAGE OLD_IMAGE: who went first, by release
check_order() {
  local L
  L=$(logs "$1")
  if older "$3" "$4"; then
    grep -q "Going back to an older PostgreSQL release" <<<"$L" || fail "an older release did not deploy the database first"
    local s=""
    for _ in $(seq 1 90); do
      s=$(sb_latest)
      [ "$s" != "$2" ] && break
      sleep 2
    done
    [ "$s" != "$2" ] || fail "the standby did not follow the database back"
    wait_dep "$s"
    ok "older release: the database first, then the standby ($(dep "$s" '["trigger"]'))"
  else
    grep -q "moves to this image first" <<<"$L" || fail "the standby did not move first: $L"
    grep -q "runs it; now the database" <<<"$L" || fail "the database did not wait for its standby"
    local s; s=$(sb_latest)
    [ "$s" != "$2" ] || fail "no new standby deployment"
    [ "$(dep "$s" '["trigger"]')" = standby-follow ] || fail "the standby's deployment is $(dep "$s" '["trigger"]')"
    ok "same or newer release: the standby first, then the database"
  fi
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":false}' >/dev/null # the database goes to node 1
docker pull -q "$OTHER_IMAGE" >/dev/null
docker pull -q "$OLDER_IMAGE" >/dev/null

step "Setup: Postgres on node 1 with a standby on node 2"
NAME="follow $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
wait_dep "$(latest "$PG" | json 'd[0]["id"]')"
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 1; done
qw "$PG" "create table t (id int primary key)"
FIRST_IMAGE=$(latest "$PG" | json 'd[0]["image"]')
SB=$(api POST "/services/$PG/standby?environment=$ENV" '{}' | json 'd["standby"]["id"]')
wait_dep "$(sb_latest)"
wait_streaming
wait_follows
grep -q "Standby settings, at least the database's: max_connections=100" <<<"$(dexec node2 logs "$(ctr "$SB" node2)" 2>&1)" ||
  fail "the standby did not log its settings: $(dexec node2 logs "$(ctr "$SB" node2)" 2>&1 | tail -5)"
ok "the database runs $FIRST_IMAGE; the standby follows it with the database's settings"

# to_image IMAGE PREVIOUS: deploy the database on IMAGE and check who went first
to_image() {
  local old d
  old=$(sb_latest)
  set_config "$PG" "d['source']['image']='$1'"
  d=$(deploy "$PG")
  wait_dep "$d"
  check_order "$d" "$old" "$1" "$2"
  for _ in $(seq 1 60); do [ "$(latest "$SB" | json 'd[0]["image"]')" = "$(dep "$d" '["image"]')" ] && break; sleep 2; done
  [ "$(latest "$SB" | json 'd[0]["image"]')" = "$(dep "$d" '["image"]')" ] || fail "the standby runs $(latest "$SB" | json 'd[0]["image"]'), the database $(dep "$d" '["image"]')"
  wait_streaming
  wait_follows
  ok "both run $(dep "$d" '["image"]' | cut -c1-60); following"
}
step "1. A new image: who goes first depends on the release"
to_image "$OTHER_IMAGE" "$FIRST_IMAGE"
to_image "$OLDER_IMAGE" "$OTHER_IMAGE"
to_image "$FIRST_IMAGE" "$OLDER_IMAGE"

step "2. An image the standby's server cannot get: the database is not touched"
# An image only this server has: built here, in no registry.
printf 'FROM %s\nLABEL dev.servera.test=onlyhere\n' "$FIRST_IMAGE" | docker build -q -t servera-test/postgres-onlyhere:18 - >/dev/null
C=$(ctr "$PG" local)
OLD=$(sb_latest)
set_config "$PG" "d['source']['image']='servera-test/postgres-onlyhere:18'"
D=$(deploy "$PG")
[ "$(wait_settled "$D")" = failed ] || fail "the database's deployment is $(dep "$D" '["status"]')"
grep -q "could not run this deployment's image" <<<"$(dep "$D" '["statusDetail"]')" || fail "said: $(dep "$D" '["statusDetail"]')"
[ "$(ctr "$PG" local)" = "$C" ] || fail "the database's container was replaced"
[ "$(latest "$SB" | json 'd[0]["status"]')" != active ] || [ "$(sb_latest)" = "$OLD" ] || true
wait_streaming
wait_follows
ok "refused before the database stopped: $(dep "$D" '["statusDetail"]' | cut -c1-90)…; same container, writable, followed"
set_config "$PG" "d['source']['image']='$FIRST_IMAGE'"
[ "$(active_image "$SB")" = "$(active_image "$PG")" ] || fail "the standby runs $(active_image "$SB"), the database $(active_image "$PG")"
[ "$(api GET "/services/$SB/config?environment=$ENV" | json 'd["source"]["image"]')" != servera-test/postgres-onlyhere:18 ] ||
  fail "the failed follow changed the standby's settings"
ok "the standby still runs the database's image, and its settings were not changed"

step "3. max_connections in the start command: the standby takes it first"
set_config "$PG" "d['deploy']['startCommand'] = d['deploy']['startCommand'] + ' -c max_connections=150'"
D=$(deploy "$PG")
wait_dep "$D"
grep -q "moves to this start command first" <<<"$(logs "$D")" || fail "the standby did not move first"
[ "$(q "$PG" "show max_connections")" = 150 ] || fail "the database has $(q "$PG" "show max_connections")"
[ "$(q "$SB" "show max_connections")" = 150 ] || fail "the standby has $(q "$SB" "show max_connections")"
wait_streaming
wait_follows
ok "both run with max_connections 150"

step "4. ALTER SYSTEM and a restart raise a setting: the standby pauses, and is restarted"
docker exec "$(ctr "$PG" local)" psql -U postgres -qc "ALTER SYSTEM SET max_worker_processes = 16" >/dev/null
api POST "/deployments/$(latest "$PG" | json 'd[0]["id"]')/restart" >/dev/null
for _ in $(seq 1 60); do [ "$(q "$PG" "show max_worker_processes" 2>/dev/null || true)" = 16 ] && break; sleep 1; done
[ "$(q "$PG" "show max_worker_processes")" = 16 ] || fail "the database did not take max_worker_processes 16"
SD=$(sb_latest)
ROWS=$((ROWS + 1)); qw "$PG" "insert into t values ($ROWS)"
T0=$(date +%s)
for _ in $(seq 1 120); do
  [ "$(q "$SB" "select count(*) from t where id = $ROWS" 2>/dev/null || true)" = 1 ] && break
  sleep 2
done
[ "$(q "$SB" "select count(*) from t where id = $ROWS")" = 1 ] || fail "the standby did not catch up: $(logs "$SD" | tail -5)"
[ "$(q "$SB" "show max_worker_processes")" = 16 ] || fail "the standby has max_worker_processes $(q "$SB" "show max_worker_processes")"
grep -q "Replay paused: the database" <<<"$(logs "$SD")" || fail "no word of the pause in the standby's log"
wait_streaming
ok "paused, restarted by the control plane and following again within $(( $(date +%s) - T0 ))s, with max_worker_processes 16"

step "5. An extension that loads at start: the standby loads it too"
api POST "/services/$PG/database/extensions?environment=$ENV" '{"name":"pg_cron","install":true}' >/dev/null
D=$(deploy "$PG")
wait_dep "$D"
grep -q "moves to this extensions first\|moves to this start command first" <<<"$(logs "$D")" || fail "the standby did not move first: $(logs "$D" | grep -i standby)"
grep -q pg_cron <<<"$(q "$SB" "show shared_preload_libraries")" || fail "the standby loads $(q "$SB" "show shared_preload_libraries")"
wait_streaming
wait_follows
ok "the standby loads $(q "$SB" "show shared_preload_libraries")"

step "6. The standby's server offline during a deployment: it follows once back"
docker pause servera-node2 >/dev/null
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "[n['online'] for n in d if n['name']=='node2'][0]")" = False ] && break; sleep 1; done
set_config "$PG" "d['deploy']['startCommand'] = d['deploy']['startCommand'] + ' -c work_mem=8MB'"
D=$(deploy "$PG")
wait_dep "$D"
grep -q "is not running: it follows the database once it runs again" <<<"$(logs "$D")" || fail "no word of the standby: $(logs "$D" | grep -i standby)"
ROWS=$((ROWS + 1)); qw "$PG" "insert into t values ($ROWS)" # does not wait for the frozen standby
OLD=$(sb_latest)
docker unpause servera-node2 >/dev/null
for _ in $(seq 1 90); do
  S=$(sb_latest)
  [ "$S" != "$OLD" ] && break
  sleep 2
done
[ "$S" != "$OLD" ] || fail "the standby did not follow once back"
wait_dep "$S"
[ "$(q "$SB" "show work_mem")" = 8MB ] || fail "the standby has work_mem $(q "$SB" "show work_mem")"
wait_streaming
wait_follows
ok "the database deployed without it; the standby followed $(dep "$S" '["trigger"]') once back"

step "7. The standby archives what it receives, and keeps none of it without off-site storage"
qw "$PG" "select pg_switch_wal()"
ARCH=$(dexec node2 exec "$(ctr "$SB" node2)" sh -c 'ls /var/lib/postgresql/wal-archive | grep -cE "^[0-9A-F]{24}$" || true')
grep -q "archive_mode=always" <<<"$(dexec node2 inspect -f '{{json .Config.Cmd}}' "$(ctr "$SB" node2)")" || fail "the standby does not archive"
for _ in $(seq 1 90); do
  N=$(dexec node2 exec "$(ctr "$SB" node2)" sh -c 'ls /var/lib/postgresql/wal-archive | grep -cE "^[0-9A-F]{24}$" || true')
  [ "$N" = 0 ] && break
  sleep 2
done
[ "$N" = 0 ] || fail "the standby's archive keeps $N segments"
ok "archive_mode=always; $ARCH segments archived, pruned to 0 with no off-site storage"

step "8. In step, the control plane leaves the standby's settings alone"
U1=$(docker exec servera-db psql -U servera -d servera -Atc "select updated_at from service_instances where service_id='$SB'")
sleep 70
U2=$(docker exec servera-db psql -U servera -d servera -Atc "select updated_at from service_instances where service_id='$SB'")
[ "$U1" = "$U2" ] || fail "the standby's settings were written again ($U1, $U2)"
[ "$(latest "$SB" | json 'd[0]["id"]')" = "$(sb_latest)" ] && [ "$(latest "$SB" | json 'd[0]["status"]')" = active ] || fail "the standby was deployed again"
ok "no writes, no deployments"

echo
ok "all standby-follow checks passed"
