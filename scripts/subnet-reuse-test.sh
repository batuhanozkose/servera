#!/usr/bin/env bash
# Environment subnets are handed out again once their environment is gone: a server has 256, and
# preview environments come and go. Needs the dev stack plus node 2 (scripts/dev-node.sh up), so
# environments get mesh subnets. It restarts the control plane with SERVERA_SUBNET_REUSE_AFTER=15s
# and the local agent with SERVERA_NETWORK_GRACE=15s, and both with their defaults at the end.
#
#   1. a deleted environment's network is removed from the server
#   2. a network that cannot be removed (a container is still attached) is kept, with its subnet
#   3. a new environment gets a free subnet, the gone one's included, never the kept one's, and runs
#   4. removing many networks the edge is on leaves its published ports working
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
COMPOSE=(docker compose -f deploy/dev/compose.yaml --env-file deploy/dev/.env)
HOLDER=servera-subnet-test-holder
cd "$(dirname "$0")/.."
JAR=$(mktemp)
CREATED=() # "id|name"
FAKE=()
cleanup() {
  docker rm -f "$HOLDER" >/dev/null 2>&1 || true
  local n
  for n in "${FAKE[@]:-}"; do
    [ -n "$n" ] || continue
    docker network disconnect -f "$n" servera-edge >/dev/null 2>&1 || true
    docker network disconnect -f "$n" servera-agent >/dev/null 2>&1 || true
    docker network rm "$n" >/dev/null 2>&1 || true
  done
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
  "${COMPOSE[@]}" up -d servera-server servera-agent >/dev/null 2>&1 || true # the defaults again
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
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }

latest() { api GET "/services/$1/deployments?environment=$2&limit=1"; }
wait_active() { # service env
  local status=""
  for _ in $(seq 1 150); do
    status=$(latest "$1" "$2" | json 'd[0]["status"] if d else "none"')
    case $status in
      active) return 0 ;;
      failed|crashed|cancelled) fail "deployment $status: $(latest "$1" "$2" | json 'd[0]["statusDetail"]')" ;;
    esac
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
netname() { echo "servera-env-$(echo "$1" | tr -d -)"; }
subnet_row() { psql_cp "SELECT subnet::text FROM node_networks WHERE node_id='$N1' AND environment_id='$1'"; }
# project NAME: a project with a whoami on node 1, deployed; sets R_PID, R_ENV and R_WHO.
project() {
  local p pid env who
  p=$(api POST /projects "{\"name\":\"$1\"}")
  pid=$(echo "$p" | json 'd["project"]["id"]'); env=$(echo "$p" | json 'd["environment"]["id"]')
  CREATED+=("$pid|$1")
  who=$(api POST "/projects/$pid/services" '{"name":"who","source":{"type":"image","image":"traefik/whoami:latest","autoDeploy":false},"variables":{"PORT":"80"}}' | json 'd["id"]')
  api POST "/services/$who/move?environment=$env" "{\"nodeId\":\"$N1\"}" >/dev/null
  api POST "/services/$who/deployments?environment=$env" >/dev/null
  wait_active "$who" "$env"
  R_PID=$pid R_ENV=$env R_WHO=$who
}
delete_project() { # id name
  api DELETE "/projects/$1" "{\"confirmName\":\"$2\",\"skipFinalBackup\":true}" >/dev/null
  local keep=() p
  for p in "${CREATED[@]}"; do [ "${p%%|*}" = "$1" ] || keep+=("$p"); done
  CREATED=("${keep[@]:-}")
}

step "Control plane and local agent with 15s waits"
SINCE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
SERVERA_SUBNET_REUSE_AFTER=15s SERVERA_NETWORK_GRACE=15s "${COMPOSE[@]}" up -d servera-server servera-agent >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null 2>&1 && break; sleep 1; done
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
for _ in $(seq 1 90); do
  [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1
done
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
[ "$(psql_cp "SELECT mesh_index IS NOT NULL FROM nodes WHERE id='$N1'")" = t ] || fail "node 1 has no mesh index: is node 2 set up?"
ok "both nodes online"

step "Two environments on node 1"
STAMP=$(date +%H%M%S)
project "subnet gone $STAMP"; PA=$R_PID ENVA=$R_ENV
project "subnet kept $STAMP"; PS=$R_PID ENVS=$R_ENV
SA=$(subnet_row "$ENVA"); SS=$(subnet_row "$ENVS")
[ -n "$SA" ] && [ -n "$SS" ] || fail "environments have no subnet on node 1"
[ "$(docker network inspect "$(netname "$ENVA")" --format '{{(index .IPAM.Config 0).Subnet}}')" = "$SA" ] || fail "network of A does not have its subnet"
ok "A has $SA, S has $SS"
# Something the agent does not manage stays attached to S's network, so it cannot go.
docker run -d --name "$HOLDER" --network "$(netname "$ENVS")" busybox sleep 3600 >/dev/null
ok "a container outside Servera holds S's network"

step "Both deleted"
delete_project "$PA" "subnet gone $STAMP"
delete_project "$PS" "subnet kept $STAMP"
for _ in $(seq 1 60); do docker network inspect "$(netname "$ENVA")" >/dev/null 2>&1 || break; sleep 2; done
docker network inspect "$(netname "$ENVA")" >/dev/null 2>&1 && fail "A's network is still on node 1"
ok "A's network removed"
docker network inspect "$(netname "$ENVS")" >/dev/null 2>&1 || fail "S's network was removed with a container attached"
ok "S's network kept: something is attached"

step "A new environment"
sleep 20 # past SERVERA_SUBNET_REUSE_AFTER, and a status report since
project "subnet new $STAMP"; PB=$R_PID ENVB=$R_ENV WHOB=$R_WHO
SB=$(subnet_row "$ENVB")
[ -n "$(subnet_row "$ENVA")" ] && fail "A's subnet is still taken"
ok "A's subnet $SA was freed"
[ "$(subnet_row "$ENVS")" = "$SS" ] || fail "S's subnet was freed while its network is still on node 1"
[ "$SB" != "$SS" ] || fail "B got S's subnet $SS, which a network on node 1 still has"
ok "S keeps $SS; B got $SB"
[ "$(docker network inspect "$(netname "$ENVB")" --format '{{(index .IPAM.Config 0).Subnet}}')" = "$SB" ] || fail "B's network does not have its subnet"
HOST=$(api POST "/services/$WHOB/domains?environment=$ENVB" '{}' | json 'd["hostname"]')
for _ in $(seq 1 45); do curl -s -m 3 "http://$HOST/" | grep -q '^Hostname:' && break; sleep 1; done
curl -s -m 3 "http://$HOST/" | grep -q '^Hostname:' || fail "B does not answer at $HOST"
ok "B runs and answers"
if docker logs --since "$SINCE" servera-agent 2>&1 | grep -qi "overlap"; then fail "the agent hit an overlapping subnet"; fi
ok "no overlapping subnet on node 1"

step "Many gone environments at once, next to the edge"
# The edge and the agent are on every environment network; removing many such networks at
# once must leave the edge's published ports (the panel, every app) working.
for i in $(seq 1 40); do
  n="servera-env-$(python3 -c 'import uuid; print(uuid.uuid4().hex)')"
  docker network create --label dev.servera.managed=true --subnet "10.250.$i.0/24" "$n" >/dev/null
  docker network connect --gw-priority -1 "$n" servera-edge
  docker network connect --gw-priority -1 "$n" servera-agent
  FAKE+=("$n")
done
ok "40 networks of gone environments, the edge and the agent on each"
for _ in $(seq 1 120); do # ten a pass, a pass every 30 seconds
  left=0; for n in "${FAKE[@]}"; do docker network inspect "$n" >/dev/null 2>&1 && left=$((left+1)); done
  [ "$left" = 0 ] && break; sleep 2
done
[ "$left" = 0 ] || fail "$left of them are still on node 1"
ok "all removed"
curl -sf -m 5 "$URL/healthz" >/dev/null || fail "the panel no longer answers through the edge"
curl -s -m 5 "http://$HOST/" | grep -q '^Hostname:' || fail "B no longer answers through the edge"
ok "the panel and B still answer through the edge"

step "Once nothing holds it"
docker rm -f "$HOLDER" >/dev/null
for _ in $(seq 1 60); do docker network inspect "$(netname "$ENVS")" >/dev/null 2>&1 || break; sleep 2; done
docker network inspect "$(netname "$ENVS")" >/dev/null 2>&1 && fail "S's network is still on node 1"
ok "S's network removed too"
delete_project "$PB" "subnet new $STAMP"

printf '\n\033[1;32mSubnets are reused safely.\033[0m\n'
