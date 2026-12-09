#!/usr/bin/env bash
# Replicas spread across nodes (ADR 0031). Needs the dev stack plus node 2 (scripts/dev-node.sh up).
#
#   1. three replicas of a registry image run on both nodes
#   2. the domain reaches replicas on both nodes
#   3. another service reaches replicas on both nodes by the private name
#   4. a built image with two replicas is copied to node 2 and runs a replica there
#   5. restarting the deployment restarts the replicas on every node
#   6. draining node 2 brings every replica to node 1 while requests keep being answered
#   7. with node 2 not taking work, a deployment keeps every replica on one node, as before
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
WORK=$(mktemp -d)
CREATED=() # "id|name"
N2=""
LOAD_PID=""
cleanup() {
  [ -n "$LOAD_PID" ] && kill "$LOAD_PID" 2>/dev/null || true
  [ -n "$N2" ] && api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null 2>&1 || true
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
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

latest() { api GET "/services/$1/deployments?environment=$2&limit=1"; }
wait_active() { # service env [not-this-deployment]
  local status="" id=""
  for _ in $(seq 1 150); do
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
# hostnames <service> <node>: the container hostnames of a service's running replicas on a node
hostnames() {
  local c
  for c in $(dexec "$2" ps --filter "label=dev.servera.service=$1" --format '{{.Names}}'); do
    dexec "$2" inspect -f '{{.Config.Hostname}}' "$c"
  done | sort
}
set_replicas() { # service env n
  api GET "/services/$1/config?environment=$2" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c.setdefault('deploy',{})['replicas']=$3; print(json.dumps(c))" >"$WORK/cfg.json"
  api PUT "/services/$1/config?environment=$2" "$(cat "$WORK/cfg.json")" >/dev/null
}
answers() { # host count → the distinct hostnames that answered
  for _ in $(seq 1 "$2"); do curl -s -m 3 "http://$1/" | sed -n 's/^Hostname: //p'; done | sort -u
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null

NAME="replicas $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")

step "1. Three replicas of whoami run on both nodes"
WHO=$(api POST "/projects/$PID/services" '{"name":"who","source":{"type":"image","image":"traefik/whoami:latest","autoDeploy":false},"variables":{"PORT":"80"}}' | json 'd["id"]')
api POST "/services/$WHO/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
set_replicas "$WHO" "$ENV" 3
api POST "/services/$WHO/deployments?environment=$ENV" >/dev/null
W1=$(wait_active "$WHO" "$ENV")
RN=$(replica_nodes "$W1")
[[ "$RN" == *"$N1"* && "$RN" == *"$N2"* ]] || fail "replicas are not on both nodes: $RN"
H1=$(hostnames "$WHO" local); H2=$(hostnames "$WHO" node2)
[ "$(echo "$H1" | grep -c .)" -ge 1 ] && [ "$(echo "$H2" | grep -c .)" -ge 1 ] || fail "containers: node 1 [$H1] node 2 [$H2]"
[ $(( $(echo "$H1" | grep -c .) + $(echo "$H2" | grep -c .) )) = 3 ] || fail "want 3 containers: node 1 [$H1] node 2 [$H2]"
ok "replicas: $(echo "$H1" | grep -c .) on node 1, $(echo "$H2" | grep -c .) on node 2"

step "2. The domain reaches replicas on both nodes"
HOST=$(api POST "/services/$WHO/domains?environment=$ENV" '{}' | json 'd["hostname"]')
for _ in $(seq 1 30); do curl -s -m 3 "http://$HOST/" | grep -q '^Hostname:' && break; sleep 1; done
SEEN=$(answers "$HOST" 60)
echo "$SEEN" | grep -qxF -f <(echo "$H1") || fail "no answer from node 1's replicas: $SEEN"
echo "$SEEN" | grep -qxF -f <(echo "$H2") || fail "no answer from node 2's replicas: $SEEN"
ok "$(echo "$SEEN" | grep -c .) replicas answered on the domain, on both nodes"

step "3. Another service reaches replicas on both nodes by the private name"
CLI=$(api POST "/projects/$PID/services" '{"name":"cli","source":{"type":"image","image":"curlimages/curl:latest","autoDeploy":false},"variables":{"PORT":"8080"}}' | json 'd["id"]')
api GET "/services/$CLI/config?environment=$ENV" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c.setdefault('deploy',{})['startCommand']='sleep 100000'; c['deploy']['healthcheckPath']=''; print(json.dumps(c))" >"$WORK/cfg.json"
api PUT "/services/$CLI/config?environment=$ENV" "$(cat "$WORK/cfg.json")" >/dev/null
api POST "/services/$CLI/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
api POST "/services/$CLI/deployments?environment=$ENV" >/dev/null
wait_active "$CLI" "$ENV" >/dev/null
CCT=$(dexec local ps --filter "label=dev.servera.service=$CLI" --format '{{.Names}}' | head -1)
PRIV=$(for _ in $(seq 1 40); do docker exec "$CCT" curl -s -m 3 http://who.servera.internal/ | sed -n 's/^Hostname: //p'; done | sort -u)
echo "$PRIV" | grep -qxF -f <(echo "$H2") || fail "the private name never reached node 2's replicas: $PRIV"
echo "$PRIV" | grep -qxF -f <(echo "$H1") || fail "the private name never reached node 1's replicas: $PRIV"
ok "who.servera.internal reached $(echo "$PRIV" | grep -c .) replicas on both nodes"

step "4. A built image with two replicas runs a replica on node 2"
APP=$(api POST "/projects/$PID/services" '{"name":"app","variables":{"PORT":"8080"}}' | json 'd["id"]')
api POST "/services/$APP/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
set_replicas "$APP" "$ENV" 2
mkdir -p "$WORK/app"
cat >"$WORK/app/Dockerfile" <<EOF
FROM python:3.13-alpine
RUN echo "$(date +%s)" > /nonce && mkdir /www && hostname > /www/x
CMD ["sh", "-c", "hostname > /www/host && exec python -m http.server \${PORT:-8080} --directory /www"]
EOF
tar -czf "$WORK/app.tgz" -C "$WORK/app" .
SUM=$(shasum -a 256 "$WORK/app.tgz" | cut -d' ' -f1)
curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$APP/uploads?environment=$ENV" -H "Origin: $URL" \
  -H "Content-Type: application/gzip" -H "X-Content-SHA256: $SUM" --data-binary "@$WORK/app.tgz" >/dev/null
A1=$(wait_active "$APP" "$ENV")
[ "$(replica_nodes "$A1")" = "$N1,$N2" ] || fail "want replica 1 on node 1 and replica 2 on node 2: $(replica_nodes "$A1")"
logs_of "$A1" | grep -q "Replicas spread across servers" || fail "the deploy log does not say where the replicas went"
[ "$(hostnames "$APP" node2 | grep -c .)" = 1 ] || fail "node 2 does not run the built app's replica"
ok "the built image went to node 2 and runs a replica there"

step "5. Restarting the deployment restarts the replicas on every node"
started() { dexec "$1" ps --filter "label=dev.servera.service=$WHO" --format '{{.Names}}' | while read -r c; do dexec "$1" inspect -f '{{.State.StartedAt}}' "$c"; done | sort | head -1; }
B1=$(started local); B2=$(started node2)
api POST "/deployments/$W1/restart" >/dev/null
sleep 8
[ "$(started local)" != "$B1" ] || fail "node 1's replicas did not restart"
[ "$(started node2)" != "$B2" ] || fail "node 2's replicas did not restart"
ok "replicas restarted on both nodes"

step "6. Draining node 2 brings every replica to node 1 while requests are answered"
( ok=0; bad=0; while :; do if curl -s -m 2 "http://$HOST/" | grep -q '^Hostname:'; then ok=$((ok+1)); else bad=$((bad+1)); fi; echo "$ok $bad" >"$WORK/load"; sleep 0.1; done ) &
LOAD_PID=$!
sleep 2
api POST "/nodes/$N2/drain" >/dev/null
W2=$(wait_active "$WHO" "$ENV" "$W1")
[ -z "$(replica_nodes "$W2")" ] || fail "replicas still spread after the drain: $(replica_nodes "$W2")"
for _ in $(seq 1 30); do [ -z "$(hostnames "$WHO" node2)" ] && break; sleep 1; done
[ -z "$(hostnames "$WHO" node2)" ] || fail "node 2 still runs whoami"
sleep 3
kill "$LOAD_PID"; wait "$LOAD_PID" 2>/dev/null || true; LOAD_PID=""
read -r GOOD BAD <"$WORK/load"
[ "$BAD" = 0 ] || fail "$BAD of $((GOOD+BAD)) requests failed during the drain"
ok "all replicas on node 1; $GOOD requests during the drain, none failed"

step "7. With node 2 not taking work, replicas stay on one node as before"
api POST "/services/$WHO/deployments?environment=$ENV" >/dev/null
W3=$(wait_active "$WHO" "$ENV" "$W2")
[ -z "$(replica_nodes "$W3")" ] || fail "replicas spread to a cordoned node: $(replica_nodes "$W3")"
# The previous deployment's containers stop once its drain window ends.
for _ in $(seq 1 60); do [ "$(hostnames "$WHO" local | grep -c .)" = 3 ] && break; sleep 1; done
[ "$(hostnames "$WHO" local | grep -c .)" = 3 ] || fail "want 3 replicas on node 1, have $(hostnames "$WHO" local | grep -c .)"
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
ok "three replicas on node 1, none recorded elsewhere"

printf '\n\033[1;32mReplicas spread across nodes.\033[0m\n'
