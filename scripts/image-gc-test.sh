#!/usr/bin/env bash
# Garbage collection of built images (ADR 0031). Needs the dev stack plus node 2 (scripts/dev-node.sh
# up). It restarts the control plane with SERVERA_IMAGE_GC_MIN_AGE=1s, and with the default again at
# the end.
#
#   1. five deploys of an app leave five images on node 1, and copies on node 2
#   2. collecting removes the two oldest on both nodes, and forgets the copies it removed
#   3. the last three, a cron service's image (no container runs it between runs) and images that are
#      not Servera's builds stay
#   4. the app still answers, and still moves to node 2 without a build
#   5. of a service from a registry the image of its oldest deployment goes, and what somebody else pulled
#      stays; going back to that deployment fetches it again (ADR 0140)
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
COMPOSE=(docker compose -f deploy/dev/compose.yaml --env-file deploy/dev/.env)
cd "$(dirname "$0")/.."
JAR=$(mktemp)
WORK=$(mktemp -d)
CREATED=() # "id|name"
cleanup() {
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
fail() { printf '\033[31m✖ %s\033[0m\n' "$*" >&2; exit 1; }
dexec() { local n=$1; shift; if [ "$n" = node2 ]; then docker exec servera-node2 docker "$@"; else docker "$@"; fi; }
has_image() { dexec "$1" image inspect "$2" >/dev/null 2>&1; }
psql_cp() { docker exec servera-db psql -U servera -d servera -Atc "$1"; }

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
image_of() { api GET "/deployments/$1" | json 'd["deployment"]["image"]'; }
upload() { # service env n: a build that differs from the others
  mkdir -p "$WORK/app"
  cat >"$WORK/app/Dockerfile" <<EOF
FROM python:3.13-alpine
RUN echo "$3 $(date +%s)" > /nonce && mkdir /www && cp /nonce /www/buildid
CMD ["sh", "-c", "exec python -m http.server \${PORT:-8080} --directory /www"]
EOF
  tar -czf "$WORK/app.tgz" -C "$WORK/app" .
  local sum
  sum=$(shasum -a 256 "$WORK/app.tgz" | cut -d' ' -f1)
  curl -sS --fail-with-body -b "$JAR" -X POST "$URL/api/v1/services/$1/uploads?environment=$2" -H "Origin: $URL" \
    -H "Content-Type: application/gzip" -H "X-Content-SHA256: $sum" --data-binary "@$WORK/app.tgz" >/dev/null
}

step "Control plane with SERVERA_IMAGE_GC_MIN_AGE=1s"
SERVERA_IMAGE_GC_MIN_AGE=1s "${COMPOSE[@]}" up -d servera-server >/dev/null
for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null 2>&1 && break; sleep 1; done
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['online'])")" = 2 ] && break; sleep 1; done
N1=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='local'][0]")
# Both nodes may still be reconnecting (a test before this one restarted the control plane).
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name'] in ('local','node2') and n['online'])")" = 2 ] && break; sleep 1; done
N2=$(api GET /nodes | json "[n['id'] for n in d if n['name']=='node2' and n['online']][0]")
api PATCH "/nodes/$N2" '{"schedulable":true}' >/dev/null
ok "both nodes online"

step "1. Five deploys leave five images"
NAME="image gc $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
APP=$(api POST "/projects/$PID/services" '{"name":"app","variables":{"PORT":"8080"}}' | json 'd["id"]')
api POST "/services/$APP/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
IMAGES=(); PREV=""
for n in 1 2 3 4 5; do
  upload "$APP" "$ENV" "$n"
  PREV=$(wait_active "$APP" "$ENV" "$PREV")
  IMAGES+=("$(image_of "$PREV")")
done
for _ in $(seq 1 60); do
  [ "$(psql_cp "select count(*) from deployment_images di join deployments d on d.id=di.deployment_id where d.service_id='$APP' and di.node_id='$N2'")" = 5 ] && break
  sleep 2
done
for img in "${IMAGES[@]}"; do has_image local "$img" || fail "node 1 lacks $img"; done
for img in "${IMAGES[@]}"; do has_image node2 "$img" || fail "node 2 lacks its copy of $img"; done
HOST=$(api POST "/services/$APP/domains?environment=$ENV" '{}' | json 'd["hostname"]')
ok "five images on node 1, five copies on node 2"

CRON=$(api POST "/projects/$PID/services" '{"name":"nightly","variables":{"PORT":"8080"}}' | json 'd["id"]')
api GET "/services/$CRON/config?environment=$ENV" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c.setdefault('deploy',{})['cronSchedule']='0 3 1 1 *'; print(json.dumps(c))" >"$WORK/cfg.json"
api PUT "/services/$CRON/config?environment=$ENV" "$(cat "$WORK/cfg.json")" >/dev/null
api POST "/services/$CRON/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
upload "$CRON" "$ENV" cron
CRONIMG=$(image_of "$(wait_active "$CRON" "$ENV")")
has_image local "$CRONIMG" || fail "the cron image is not on node 1"
[ -z "$(docker ps -aq --filter "ancestor=$CRONIMG")" ] || fail "a container uses the cron image; the test needs none"
ok "a cron service whose image no container uses"

step "2. Collecting removes the two oldest, on both nodes"
sleep 2 # older than the minimum age
# The deployment before may still be closing its container, and a container keeps its image.
for _ in $(seq 1 60); do [ -z "$(docker ps -aq --filter "ancestor=${IMAGES[0]}" --filter "ancestor=${IMAGES[1]}")" ] && break; sleep 1; done
OUT=$(api POST /system/image-gc)
echo "$OUT" | python3 -c "import sys,json; [print('  %s: removed %d (%d MB), kept %d %s' % (o['node'], o['removed'], o['bytes']>>20, o['kept'], o.get('error',''))) for o in json.load(sys.stdin)]"
for i in 0 1; do
  has_image local "${IMAGES[$i]}" && fail "node 1 still has ${IMAGES[$i]}"
  has_image node2 "${IMAGES[$i]}" && fail "node 2 still has its copy of ${IMAGES[$i]}"
done
LEFT=$(psql_cp "select count(*) from deployment_images di join deployments d on d.id=di.deployment_id where d.service_id='$APP' and di.node_id='$N2'")
[ "$LEFT" = 3 ] || fail "node 2's records: want 3 copies left, have $LEFT"
ok "the two oldest are gone from both nodes, and their copies forgotten"

step "3. What must stay, stays"
for i in 2 3 4; do
  has_image local "${IMAGES[$i]}" || fail "node 1 lost ${IMAGES[$i]}"
  has_image node2 "${IMAGES[$i]}" || fail "node 2 lost its copy of ${IMAGES[$i]}"
done
has_image local "$CRONIMG" || fail "the cron image was removed"
for img in servera/server:dev servera/agent:dev servera/postgres:18-dev; do
  if docker image inspect "$img" >/dev/null 2>&1; then :; else fail "$img is gone"; fi
done
ok "the last three, the cron image and Servera's own images are there"

step "4. The app still answers, and moves without a build"
for _ in $(seq 1 30); do curl -s -m 3 "http://$HOST/buildid" | grep '^5 ' >/dev/null && break; sleep 1; done
curl -s -m 3 "http://$HOST/buildid" | grep '^5 ' >/dev/null || fail "the app does not answer with its last build"
api POST "/services/$APP/move?environment=$ENV" "{\"nodeId\":\"$N2\"}" >/dev/null
M=$(wait_active "$APP" "$ENV" "$PREV")
api GET "/deployments/$M/logs?format=json" | json '"\n".join(l["line"] for l in d["lines"])' | grep "nothing to build" >/dev/null || fail "the move rebuilt the app"
ok "answers with its last build; moved to node 2 from its kept copy"

step "5. Images from a registry"
docker pull -q traefik/whoami:v1.10.2 >/dev/null # somebody's own
# A deleted project keeps its images while it can be put back: those of earlier runs are to be gone for good.
psql_cp "update deletions set gone_at=now() where name like 'image gc %' and gone_at is null" >/dev/null
WHO=$(api POST "/projects/$PID/services" '{"name":"who","variables":{"PORT":"8080","WHOAMI_PORT_NUMBER":"8080"},"source":{"type":"image","image":"traefik/whoami:v1.8.7"}}' | json 'd["id"]')
api POST "/services/$WHO/move?environment=$ENV" "{\"nodeId\":\"$N1\"}" >/dev/null
DEPS=(); PREV=""
for v in v1.8.7 v1.9.0 v1.10.0 v1.10.4 v1.11.0; do
  api GET "/services/$WHO/config?environment=$ENV" | python3 -c "
import sys,json; c=json.load(sys.stdin); c=c.get('config',c); c['source']={'type':'image','image':'traefik/whoami:$v'}; print(json.dumps(c))" >"$WORK/cfg.json"
  api PUT "/services/$WHO/config?environment=$ENV" "$(cat "$WORK/cfg.json")" >/dev/null
  [ "$(latest "$WHO" "$ENV" | json 'd[0]["id"] if d else ""')" != "$PREV" ] || api POST "/services/$WHO/deployments?environment=$ENV" '{}' >/dev/null
  PREV=$(wait_active "$WHO" "$ENV" "$PREV")
  DEPS+=("$PREV")
done
FIRST=$(image_of "${DEPS[0]}")
has_image local traefik/whoami:v1.8.7 || fail "node 1 lacks $FIRST"
# What was asked for lately stays; only the agent's restart forgets that.
"${COMPOSE[@]}" restart servera-agent >/dev/null 2>&1
for _ in $(seq 1 60); do [ "$(api GET /nodes | json "sum(1 for n in d if n['name']=='local' and n['online'])")" = 1 ] && break; sleep 1; done
api POST /system/image-gc | python3 -c "import sys,json; [print('  %s: removed %d (%d MB), kept %d %s' % (o['node'], o['removed'], o['bytes']>>20, o['kept'], o.get('error',''))) for o in json.load(sys.stdin)]"
for v in v1.8.7 v1.9.0; do ! has_image local "traefik/whoami:$v" || fail "node 1 still has whoami $v"; done
for v in v1.10.0 v1.10.4 v1.11.0; do has_image local "traefik/whoami:$v" || fail "node 1 lost whoami $v"; done
has_image local traefik/whoami:v1.10.2 || fail "an image Servera never deployed was removed"
ok "the two oldest went; the last three and somebody else's image are there"
api POST "/deployments/${DEPS[0]}/redeploy" '{}' >/dev/null
BACK=$(wait_active "$WHO" "$ENV" "$PREV")
[ "$(image_of "$BACK")" = "$FIRST" ] || fail "going back runs $(image_of "$BACK"), not $FIRST"
ok "going back to the first deployment fetched its image again"
docker image rm traefik/whoami:v1.10.2 >/dev/null 2>&1 || true

printf '\n\033[1;32mImage garbage collection works.\033[0m\n'
