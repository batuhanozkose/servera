#!/usr/bin/env bash
# Image copies between nodes (ADR 0031). Needs the dev stack plus node 2 (scripts/dev-node.sh up).
#
#   1. a service built on node 1 keeps a copy of its image on node 2
#   2. moving it to node 2 runs that image: nothing is built, the build id it serves is unchanged
#   3. draining node 2 moves it back the same way
#   4. a service running a registry image keeps its digest when it moves
#   5. when no online node holds the image, a move builds the same source again
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
WORK=$(mktemp -d)
CREATED=() # "id|name"
N2=""
cleanup() {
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
node_of_dep() { api GET "/deployments/$1" | json 'd["deployment"]["nodeId"]'; }
logs_of() { api GET "/deployments/$1/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])'; }
fetch_id() { # host → the build id the app serves, retrying while routes settle
  local out=""
  for _ in $(seq 1 45); do
    out=$(curl -s -m 5 "http://$1/buildid" || true)
    [[ "$out" =~ ^[0-9a-f-]{36}$ ]] && { echo "$out"; return 0; }
    sleep 1
  done
  fail "http://$1/buildid did not answer with a build id (last: ${out:0:80})"
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null

step "Setup: an uploaded app built on node 1"
NAME="image copy $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
SVC=$(api POST "/projects/$PID/services" '{"name":"web","variables":{"PORT":"8080"}}' | json 'd["id"]')
api POST "/services/$SVC/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
mkdir -p "$WORK/app"
# The run's own Dockerfile, so no earlier run's cached layer gives the same build id.
cat >"$WORK/app/Dockerfile" <<EOF
FROM python:3.13-alpine
RUN echo "$(date +%s%N)" > /nonce && mkdir /www && cat /proc/sys/kernel/random/uuid > /www/buildid
CMD ["sh", "-c", "exec python -m http.server \${PORT:-8080} --directory /www"]
EOF
tar -czf "$WORK/app.tgz" -C "$WORK/app" .
SUM=$(shasum -a 256 "$WORK/app.tgz" | cut -d' ' -f1)
curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$SVC/uploads?environment=$ENV" -H "Origin: $URL" \
  -H "Content-Type: application/gzip" -H "X-Content-SHA256: $SUM" --data-binary "@$WORK/app.tgz" >/dev/null
D1=$(wait_active "$SVC" "$ENV")
[ "$(node_of_dep "$D1")" = "$N1" ] || fail "the first deployment is not on node 1"
HOST=$(api POST "/services/$SVC/domains?environment=$ENV" '{}' | json 'd["hostname"]')
B1=$(fetch_id "$HOST")
ok "built on node 1, serving build $B1"

step "1. A copy of the image is kept on node 2"
IMAGE=$(api GET "/deployments/$D1" | json 'd["deployment"]["image"]')
for _ in $(seq 1 60); do logs_of "$D1" | grep -q "Kept a copy of the image on node2" && break; sleep 2; done
logs_of "$D1" | grep -q "Kept a copy of the image on node2" || fail "no copy was kept: $(logs_of "$D1" | tail -3)"
dexec node2 image inspect "$IMAGE" >/dev/null 2>&1 || fail "node 2 does not have $IMAGE"
[ "$(dexec node2 image inspect -f '{{.Id}}' "$IMAGE")" = "$(docker image inspect -f '{{.Id}}' "$IMAGE")" ] || fail "the copy is a different image"
ok "node 2 holds $IMAGE, the same image id"

step "2. Moving to node 2 runs the same image without building"
api POST "/services/$SVC/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
D2=$(wait_active "$SVC" "$ENV" "$D1")
[ "$(node_of_dep "$D2")" = "$N2" ] || fail "the moved deployment is not on node 2"
L2=$(logs_of "$D2")
echo "$L2" | grep -q "nothing to build" || fail "the move did not reuse the image: $(echo "$L2" | head -5)"
echo "$L2" | grep -q "Building with" && fail "the move built the image again"
[ "$(api GET "/deployments/$D2" | json 'd["deployment"]["image"]')" = "$IMAGE" ] || fail "the move runs another image"
sleep 3
B2=$(fetch_id "$HOST")
[ "$B2" = "$B1" ] || fail "build id changed: $B1 → $B2"
ok "on node 2, same image, same build $B2"

step "3. Draining node 2 moves it back the same way"
api POST "/nodes/$N2/drain" >/dev/null
D3=$(wait_active "$SVC" "$ENV" "$D2")
[ "$(node_of_dep "$D3")" = "$N1" ] || fail "the drained deployment is not on node 1"
logs_of "$D3" | grep -q "nothing to build" || fail "the drain rebuilt the image"
sleep 3
B3=$(fetch_id "$HOST")
[ "$B3" = "$B1" ] || fail "build id changed: $B1 → $B3"
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
ok "back on node 1, same build $B3"

step "4. A registry image keeps its digest when it moves"
WHO=$(api POST "/projects/$PID/services" '{"name":"who","source":{"type":"image","image":"traefik/whoami:latest","autoDeploy":false},"variables":{"PORT":"80"}}' | json 'd["id"]')
api POST "/services/$WHO/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
api POST "/services/$WHO/deployments?environment=$ENV" >/dev/null
W1=$(wait_active "$WHO" "$ENV")
I1=$(api GET "/deployments/$W1" | json 'd["deployment"]["image"]')
api POST "/services/$WHO/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
W2=$(wait_active "$WHO" "$ENV" "$W1")
I2=$(api GET "/deployments/$W2" | json 'd["deployment"]["image"]')
[ "$(node_of_dep "$W2")" = "$N2" ] || fail "whoami did not move to node 2"
[ "$I1" = "$I2" ] && [[ "$I1" == *@sha256:* ]] || fail "the image changed on the move: $I1 → $I2"
ok "same image by digest: ${I2##*@}"

step "5. With no online node holding the image, a move builds the same source again"
api PATCH "/nodes/$N2" '{"schedulable":false}' >/dev/null # no spare copy for this one
SOLO=$(api POST "/projects/$PID/services" '{"name":"solo","variables":{"PORT":"8080"}}' | json 'd["id"]')
api POST "/services/$SOLO/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$SOLO/uploads?environment=$ENV" -H "Origin: $URL" \
  -H "Content-Type: application/gzip" -H "X-Content-SHA256: $SUM" --data-binary "@$WORK/app.tgz" >/dev/null
S1=$(wait_active "$SOLO" "$ENV")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
docker stop servera-agent >/dev/null # node 1, the only holder, goes away
trap 'docker start servera-agent >/dev/null 2>&1 || true; cleanup' EXIT
for _ in $(seq 1 30); do [ "$(api GET /nodes | json "[n['online'] for n in d if n['id']=='$N1'][0]")" = False ] && break; sleep 1; done
api POST "/services/$SOLO/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
S2=$(wait_active "$SOLO" "$ENV" "$S1")
docker start servera-agent >/dev/null
L5=$(logs_of "$S2")
echo "$L5" | grep -q "building it again from the same source" || fail "the move did not fall back to a build: $(echo "$L5" | head -4)"
[ "$(node_of_dep "$S2")" = "$N2" ] || fail "the rebuilt deployment is not on node 2"
ok "built again on node 2 from the same upload, and live"

printf '\n\033[1;32mImage copies work.\033[0m\n'
