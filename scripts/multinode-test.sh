#!/usr/bin/env bash
# Multi-node end-to-end test. Needs the dev stack plus node 2 (scripts/dev-node.sh up).
#
#   1. an HTTP service on node 2 is reachable through node 1's edge (mesh routing)
#   2. a client on node 2 reaches Postgres on node 1 by its private name (proxy over the mesh)
#   3. a container of another project cannot reach that Postgres (isolation across nodes)
#   4. Postgres moves to node 2 with its volume; its data survives (checksummed transfer)
#   5. draining node 2 moves its stateless services back to node 1
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
# Projects this test creates are deleted at the end; SERVERA_KEEP_TEST_PROJECTS=1 keeps them to
# look at after a failure.
CREATED=() # "id|name"
delete_created() {
  [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" = 1 ] && return
  local p
  for p in "${CREATED[@]:-}"; do
    [ -n "$p" ] || continue
    curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
      -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\"}" || true
  done
}
trap 'delete_created; rm -f "$JAR"' EXIT

api() {
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }

# dexec <node> <args...>: docker on node 1 (host) or node 2 (inside servera-node2)
dexec() { local n=$1; shift; if [ "$n" = node2 ]; then docker exec servera-node2 docker "$@"; else docker "$@"; fi; }
container_of() { # service-id node
  dexec "$2" ps --filter "label=dev.servera.service=$1" --format '{{.Names}}' | head -1
}
latest() { api GET "/services/$1/deployments?environment=$2&limit=1"; }
wait_active() {
  local status=""
  for _ in $(seq 1 120); do
    status=$(latest "$1" "$2" | json 'd[0]["status"] if d else "none"')
    case $status in active) return 0 ;; failed|crashed|cancelled) fail "deployment $status: $(latest "$1" "$2" | json 'd[0]["statusDetail"]')";; esac
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
node_of() { # service-id env → node name
  local nid
  nid=$(latest "$1" "$2" | json 'd[0]["nodeId"]')
  api GET /nodes | json "[n['name'] for n in d if n['id']=='$nid'][0]"
}
move() { local out; out=$(api POST "/services/$1/move?environment=$2" "{\"nodeId\":\"$3\"}" 2>&1) || fail "move failed: $out"; }

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
# Step 5 expects node 2's services to land on node 1: a third server taking work would get some.
others=$(api GET /nodes | json "', '.join(n['name'] for n in d if n['name'] not in ('local','node2') and n['online'] and n.get('schedulable', True))")
[ -z "$others" ] || fail "this test needs two servers taking work; mark $others unschedulable first"

step "Setup: project A with Postgres on node 1"
NAME="multinode $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
DB=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"Postgres"}' | json 'd["id"]')
wait_active "$DB" "$ENV"
[ "$(node_of "$DB" "$ENV")" = "local" ] || { move "$DB" "$ENV" "$N1"; sleep 3; wait_active "$DB" "$ENV"; }
ok "Postgres runs on $(node_of "$DB" "$ENV")"
CT=$(container_of "$DB" node1)
for _ in $(seq 1 30); do docker exec "$CT" sh -c 'pg_isready -h 127.0.0.1 -q' && break; sleep 1; done
docker exec "$CT" sh -c "PGPASSWORD=\$POSTGRES_PASSWORD psql -h 127.0.0.1 -U postgres -d app -qc \"create table moved(v text); insert into moved values ('survives the move')\""

step "1. HTTP service on node 2 through node 1's edge"
WEB=$(api POST "/projects/$PID/services" '{"name":"whoami","source":{"type":"image","image":"traefik/whoami:latest"}}' | json 'd["id"]')
HOST=$(api POST "/services/$WEB/domains?environment=$ENV" '{}' | json 'd["hostname"]')
move "$WEB" "$ENV" "$N2"
wait_active "$WEB" "$ENV"
[ "$(node_of "$WEB" "$ENV")" = "node2" ] || fail "whoami is not on node 2"
for _ in $(seq 1 30); do grep -q Hostname <<<"$(curl -s "http://$HOST/" || true)" && break; sleep 1; done
grep -q Hostname <<<"$(curl -s "http://$HOST/")" && ok "http://$HOST (node 1 edge) answered from node 2" || fail "edge did not reach node 2"

step "2. Client on node 2 reaches Postgres on node 1 by name"
CLI=$(api POST "/projects/$PID/services" '{"name":"client","source":{"type":"image","image":"postgres:18-alpine"}}' | json 'd["id"]')
api PUT "/services/$CLI/config?environment=$ENV" '{"source":{"type":"image","image":"postgres:18-alpine"},"build":{},"deploy":{"startCommand":"sleep infinity"},"networking":{},"backup":{}}' >/dev/null
api PATCH "/services/$CLI/variables?environment=$ENV" '{"set":{"DATABASE_URL":"${{Postgres.DATABASE_URL}}"}}' >/dev/null
move "$CLI" "$ENV" "$N2"
wait_active "$CLI" "$ENV"
CCT=$(container_of "$CLI" node2)
for _ in $(seq 1 30); do dexec node2 exec "$CCT" sh -c 'psql "$DATABASE_URL" -tAc "select 1"' >/dev/null 2>&1 && break; sleep 1; done
V=$(dexec node2 exec "$CCT" sh -c 'psql "$DATABASE_URL" -tAc "select v from moved"')
[ "$V" = "survives the move" ] && ok "node 2 → postgres.servera.internal (node 1): '$V'" || fail "cross-node query failed: '$V'"

step "3. Another project cannot reach that Postgres"
NAME2="intruder $(date +%H%M%S)"
P2=$(api POST /projects "{\"name\":\"$NAME2\"}")
PID2=$(echo "$P2" | json 'd["project"]["id"]'); ENV2=$(echo "$P2" | json 'd["environment"]["id"]')
CREATED+=("$PID2|$NAME2")
INT=$(api POST "/projects/$PID2/services" '{"name":"intruder","source":{"type":"image","image":"postgres:18-alpine"}}' | json 'd["id"]')
api PUT "/services/$INT/config?environment=$ENV2" '{"source":{"type":"image","image":"postgres:18-alpine"},"build":{},"deploy":{"startCommand":"sleep infinity"},"networking":{},"backup":{}}' >/dev/null
move "$INT" "$ENV2" "$N2"
wait_active "$INT" "$ENV2"
ICT=$(container_of "$INT" node2)
DBIP=$(docker inspect "$CT" -f '{{range $k,$v := .NetworkSettings.Networks}}{{$v.IPAddress}}{{end}}')
if dexec node2 exec "$ICT" sh -c "pg_isready -h $DBIP -p 5432 -t 5" >/dev/null 2>&1; then
  fail "project isolation broken: intruder reached $DBIP:5432"
fi
ok "intruder on node 2 cannot reach Postgres ($DBIP) on node 1"

step "Outbound internet from workloads on both nodes"
grep -q . <<<"$(docker exec "$CT" wget -q -O - -T 10 https://github.com 2>/dev/null | head -c 100 || true)" \
  && ok "node 1 workload reaches the internet" || fail "node 1 workload has no internet access"
grep -q . <<<"$(dexec node2 exec "$CCT" wget -q -O - -T 10 https://github.com 2>/dev/null | head -c 100 || true)" \
  && ok "node 2 workload reaches the internet" || fail "node 2 workload has no internet access"

step "4. Move Postgres with its volume to node 2"
move "$DB" "$ENV" "$N2"
sleep 3
wait_active "$DB" "$ENV"
[ "$(node_of "$DB" "$ENV")" = "node2" ] || fail "Postgres is not on node 2"
NCT=$(container_of "$DB" node2)
for _ in $(seq 1 30); do dexec node2 exec "$NCT" sh -c 'pg_isready -h 127.0.0.1 -q' && break; sleep 1; done
V=$(dexec node2 exec "$NCT" sh -c "PGPASSWORD=\$POSTGRES_PASSWORD psql -h 127.0.0.1 -U postgres -d app -tAc 'select v from moved'")
[ "$V" = "survives the move" ] && ok "data moved to node 2: '$V'" || fail "data after move: '$V'"
for _ in $(seq 1 30); do V=$(dexec node2 exec "$CCT" sh -c 'psql "$DATABASE_URL" -tAc "select v from moved"' 2>/dev/null || true); [ -n "$V" ] && break; sleep 2; done
[ "$V" = "survives the move" ] && ok "the client follows Postgres to its new node" || fail "client lost the database after the move"

step "5. Drain node 2"
R=$(api POST "/nodes/$N2/drain")
echo "  moved: $(echo "$R" | json 'd["moved"]')  needs a volume move: $(echo "$R" | json 'd["needsVolumeMove"]')"
wait_active "$WEB" "$ENV"
[ "$(node_of "$WEB" "$ENV")" = "local" ] && ok "whoami moved back to node 1" || fail "whoami still on node 2"
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null

printf '\n\033[1;32mMulti-node test passed.\033[0m\n'
