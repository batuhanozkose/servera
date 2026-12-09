#!/usr/bin/env bash
# Surviving the loss of a node (ADR 0031). Needs the dev stack plus node 2 (scripts/dev-node.sh up).
# It restarts the control plane with SERVERA_NODE_LOST_AFTER=40s, and with the default again at
# the end.
#
# Node 2 is frozen with `docker pause`: its agent, its containers and its WireGuard all stop, and
# its TCP connections stay open, as when a server loses power.
#
#   1. a whoami with three replicas (two on node 1, one on node 2) answers throughout, under load
#   2. its private name stops leading to node 2's replica once node 2 is unreachable
#   3. a single-replica app on node 2 runs again on node 1 from its spare image copy, unbuilt
#   4. Postgres on node 2 (it has a volume) is reported, not moved
#   5. when node 2 comes back it removes its old copies; nothing moves back
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
LOST_AFTER=40
COMPOSE=(docker compose -f deploy/dev/compose.yaml --env-file deploy/dev/.env)
cd "$(dirname "$0")/.."
JAR=$(mktemp)
WORK=$(mktemp -d)
CREATED=() # "id|name"
N2=""
LOAD_PID=""
cleanup() {
  docker unpause servera-node2 >/dev/null 2>&1 || true
  [ -n "${N1:-}" ] && api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null 2>&1 || true
  [ -n "$LOAD_PID" ] && kill "$LOAD_PID" 2>/dev/null || true
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
  "${COMPOSE[@]}" up -d servera-server >/dev/null 2>&1 || true # the default setting again
  rm -rf "$JAR" "$WORK"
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
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }

latest() { api GET "/services/$1/deployments?environment=$2&limit=1"; }
wait_active() { # service env [not-this-deployment] [seconds]
  local status="" id=""
  for _ in $(seq 1 $(( ${4:-300} / 2 ))); do
    id=$(latest "$1" "$2" | json 'd[0]["id"] if d else ""')
    status=$(latest "$1" "$2" | json 'd[0]["status"] if d else "none"')
    if [ "$id" != "${3:-}" ]; then
      case $status in
        active) echo "$id"; return 0 ;;
        failed|crashed|cancelled) fail "deployment $status: $(latest "$1" "$2" | json 'd[0]["statusDetail"]')" ;;
      esac
    fi
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
replica_nodes() { api GET "/deployments/$1" | json '",".join(d["deployment"].get("replicaNodes") or [])'; }
logs_of() { api GET "/deployments/$1/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])'; }
names() { dexec "$2" ps --filter "label=dev.servera.service=$1" --format '{{.Names}}'; }
set_replicas() { # service env n
  api GET "/services/$1/config?environment=$2" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c.setdefault('deploy',{})['replicas']=$3; print(json.dumps(c))" >"$WORK/cfg.json"
  api PUT "/services/$1/config?environment=$2" "$(cat "$WORK/cfg.json")" >/dev/null
}

step "Control plane with SERVERA_NODE_LOST_AFTER=${LOST_AFTER}s"
SERVERA_NODE_LOST_AFTER=${LOST_AFTER}s "${COMPOSE[@]}" up -d servera-server >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null 2>&1 && break; sleep 1; done
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
for _ in $(seq 1 60); do
  [ "$(api GET /nodes | json "sum(1 for n in d if n['online'])")" = 2 ] && break; sleep 1
done
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
# The control plane must have been up for the whole window before it calls a node lost.
STARTED=$(date +%s)
ok "both nodes online"

step "Setup"
NAME="node loss $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
WHO=$(api POST "/projects/$PID/services" '{"name":"who","source":{"type":"image","image":"traefik/whoami:latest","autoDeploy":false},"variables":{"PORT":"80"}}' | json 'd["id"]')
api POST "/services/$WHO/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
set_replicas "$WHO" "$ENV" 3
api POST "/services/$WHO/deployments?environment=$ENV" >/dev/null
W1=$(wait_active "$WHO" "$ENV")
[[ "$(replica_nodes "$W1")" == *"$N2"* ]] || fail "whoami has no replica on node 2: $(replica_nodes "$W1")"
WHOST=$(api POST "/services/$WHO/domains?environment=$ENV" '{}' | json 'd["hostname"]')

SOLO=$(api POST "/projects/$PID/services" '{"name":"solo","variables":{"PORT":"8080"}}' | json 'd["id"]')
api POST "/services/$SOLO/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
mkdir -p "$WORK/app"
cat >"$WORK/app/Dockerfile" <<EOF
FROM python:3.13-alpine
RUN echo "$(date +%s)" > /nonce && mkdir /www && cat /proc/sys/kernel/random/uuid > /www/buildid
CMD ["sh", "-c", "exec python -m http.server \${PORT:-8080} --directory /www"]
EOF
tar -czf "$WORK/app.tgz" -C "$WORK/app" .
SUM=$(shasum -a 256 "$WORK/app.tgz" | cut -d' ' -f1)
curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$SOLO/uploads?environment=$ENV" -H "Origin: $URL" \
  -H "Content-Type: application/gzip" -H "X-Content-SHA256: $SUM" --data-binary "@$WORK/app.tgz" >/dev/null
S1=$(wait_active "$SOLO" "$ENV")
[ "$(api GET "/deployments/$S1" | json 'd["deployment"]["nodeId"]')" = "$N2" ] || fail "solo is not on node 2"
for _ in $(seq 1 60); do logs_of "$S1" | grep -q "Kept a copy of the image on local" && break; sleep 2; done
logs_of "$S1" | grep -q "Kept a copy of the image on local" || fail "solo's image has no spare copy on node 1"
SHOST=$(api POST "/services/$SOLO/domains?environment=$ENV" '{}' | json 'd["hostname"]')
for _ in $(seq 1 45); do curl -s -m 3 "http://$SHOST/buildid" | grep -Eq '^[0-9a-f-]{36}$' && break; sleep 1; done
SB1=$(curl -s -m 3 "http://$SHOST/buildid")

api PATCH "/nodes/$N1" '{"schedulable":false}' >/dev/null # Postgres and its volume go to node 2
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
wait_active "$PG" "$ENV" >/dev/null
api PATCH "/nodes/$N1" '{"schedulable":true}' >/dev/null
[ "$(latest "$PG" "$ENV" | json 'd[0]["nodeId"]')" = "$N2" ] || fail "Postgres is not on node 2"

CLI=$(api POST "/projects/$PID/services" '{"name":"cli","source":{"type":"image","image":"curlimages/curl:latest","autoDeploy":false},"variables":{"PORT":"8080"}}' | json 'd["id"]')
api GET "/services/$CLI/config?environment=$ENV" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c.setdefault('deploy',{})['startCommand']='sleep 100000'; c['deploy']['healthcheckPath']=''; print(json.dumps(c))" >"$WORK/cfg.json"
api PUT "/services/$CLI/config?environment=$ENV" "$(cat "$WORK/cfg.json")" >/dev/null
api POST "/services/$CLI/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
api POST "/services/$CLI/deployments?environment=$ENV" >/dev/null
wait_active "$CLI" "$ENV" >/dev/null
CCT=$(names "$CLI" local | head -1)
for _ in $(seq 1 30); do curl -s -m 3 "http://$WHOST/" | grep -q '^Hostname:' && break; sleep 1; done
ok "whoami ×3 (one on node 2), solo on node 2 (build $SB1), Postgres on node 2, a client on node 1"

# Wait out the start-up window: the control plane must have run for SERVERA_NODE_LOST_AFTER.
while [ $(( $(date +%s) - STARTED )) -lt $((LOST_AFTER + 5)) ]; do sleep 2; done

step "Node 2 loses power"
( set +e; good=0; bad=0; slow=0
  while :; do
    t0=$(python3 -c 'import time;print(time.time())')
    started=$(date +%s) # failures are counted by when the request was sent
    out=$(curl -s -m 8 -w '\n%{http_code} %{time_total}' "http://$WHOST/" 2>&1) && rc=0 || rc=$?
    if echo "$out" | grep -q '^Hostname:'; then good=$((good+1)); else
      bad=$((bad+1)); echo "$started curl=$rc $(echo "$out" | tail -1) $(echo "$out" | head -1 | cut -c1-60)" >>"$WORK/fails"; fi
    t1=$(python3 -c 'import time;print(time.time())')
    python3 -c "import sys;sys.exit(0 if $t1-$t0>1 else 1)" && slow=$((slow+1))
    echo "$good $bad $slow" >"$WORK/load"; sleep 0.2
  done ) &
LOAD_PID=$!
sleep 3
docker pause servera-node2 >/dev/null
T0=$(date +%s)
ok "node 2 frozen at $(date +%H:%M:%S)"

step "2. The private name stops leading to node 2 once it is unreachable"
for _ in $(seq 1 120); do
  [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N2'][0]")" = False ] && break; sleep 1
done
TOFF=$(( $(date +%s) - T0 ))
[ "$TOFF" -le 70 ] || fail "the control plane took ${TOFF}s to see node 2 gone"
sleep 30 # past nodeUnrouteAfter, and the push
PRIVBAD=0
for _ in $(seq 1 30); do docker exec "$CCT" curl -s -m 2 http://who.servera.internal/ | grep -q '^Hostname:' || PRIVBAD=$((PRIVBAD+1)); done
[ "$PRIVBAD" = 0 ] || fail "$PRIVBAD of 30 requests to who.servera.internal failed after node 2 was unrouted"
ok "node 2 seen gone after ${TOFF}s; then 30 of 30 requests by the private name answered"

step "3. solo runs again on node 1 from its spare image, unbuilt"
S2=$(wait_active "$SOLO" "$ENV" "$S1" 300)
TBACK=""
for _ in $(seq 1 60); do
  if [ "$(curl -s -m 3 "http://$SHOST/buildid")" = "$SB1" ]; then TBACK=$(( $(date +%s) - T0 )); break; fi
  sleep 1
done
[ -n "$TBACK" ] || fail "solo did not answer again with the same build"
L2=$(logs_of "$S2")
echo "$L2" | grep -q "was lost" || fail "the recovery deployment does not say why: $(echo "$L2" | head -3)"
echo "$L2" | grep -q "nothing to build" || fail "the recovery rebuilt solo: $(echo "$L2" | head -5)"
[ "$(api GET "/deployments/$S2" | json 'd["deployment"]["nodeId"]')" = "$N1" ] || fail "solo did not move to node 1"
ok "solo answered again ${TBACK}s after the power loss, same build, nothing rebuilt"

step "1. whoami answered throughout"
W2=$(wait_active "$WHO" "$ENV" "$W1" 120)
[[ "$(replica_nodes "$W2")" != *"$N2"* ]] || fail "whoami still places a replica on node 2"
sleep 5
kill "$LOAD_PID"; wait "$LOAD_PID" 2>/dev/null || true; LOAD_PID=""
read -r GOOD BAD SLOW <"$WORK/load"
# Requests already on their way to node 2's replica before it is unrouted (15 s of silence, then a
# push) can fail: nothing answers them. After that window, none may.
WINDOW=25
EARLY=0; LATE=0
if [ -s "$WORK/fails" ]; then
  while read -r t rest; do
    echo "  +$((t - T0))s $rest"
    if [ $((t - T0)) -le $WINDOW ]; then EARLY=$((EARLY+1)); else LATE=$((LATE+1)); fi
  done <"$WORK/fails"
fi
[ "$LATE" = 0 ] || fail "$LATE requests to whoami failed after node 2 was unrouted"
ok "$GOOD of $((GOOD+BAD)) requests answered; $EARLY failed in the first ${WINDOW}s while node 2 was still routed, none after; $SLOW took over a second"

step "4. Postgres on node 2 is reported, not moved"
MSG=$(psql_cp "select message from platform_alerts where key='node:$N2:lost' and state='alerting'")
echo "$MSG" | grep -q "postgres" || fail "the alert does not name Postgres: $MSG"
echo "$MSG" | grep -q "solo" || fail "the alert does not name solo: $MSG"
[ "$(latest "$PG" "$ENV" | json 'd[0]["nodeId"]')" = "$N2" ] || fail "Postgres was moved"
ok "alert: $(echo "$MSG" | head -1)"

step "5. Node 2 comes back, removes its old copies, and nothing moves back"
docker unpause servera-node2 >/dev/null
for _ in $(seq 1 90); do
  [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N2'][0]")" = True ] && break; sleep 1
done
for _ in $(seq 1 60); do [ -z "$(names "$SOLO" node2)$(names "$WHO" node2)" ] && break; sleep 2; done
[ -z "$(names "$SOLO" node2)" ] || fail "node 2 still runs its old solo"
[ -z "$(names "$WHO" node2)" ] || fail "node 2 still runs its old whoami replica"
[ "$(latest "$SOLO" "$ENV" | json 'd[0]["id"]')" = "$S2" ] || fail "solo was deployed again"
[ "$(curl -s -m 3 "http://$SHOST/buildid")" = "$SB1" ] || fail "solo stopped answering"
for _ in $(seq 1 60); do
  [ "$(psql_cp "select state from platform_alerts where key='node:$N2:lost'")" = ok ] && break; sleep 2
done
[ "$(psql_cp "select state from platform_alerts where key='node:$N2:lost'")" = ok ] || fail "the lost alert was not cleared"
PGOK=""
for _ in $(seq 1 60); do api POST "/services/$PG/database/query?environment=$ENV" '{"query":"select 1"}' >/dev/null 2>&1 && { PGOK=1; break; }; sleep 2; done
[ -n "$PGOK" ] || fail "Postgres did not come back on node 2"
ok "node 2 is back without its old copies; solo stays on node 1; Postgres runs again on node 2"

printf '\n\033[1;32mStateless services survive the loss of a node.\033[0m\n'
