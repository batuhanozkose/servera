#!/usr/bin/env bash
# End-to-end test of cron services against a running Servera (default: the local dev stack).
# Cron services must behave as on Railway:
#   1. without a start command, a run executes the image's own command (hello-world prints its
#      greeting);
#   2. a run gets the service's volume (a file written by one run is there for the next);
#   3. a run that comes due while the last one still runs is skipped, not started over it;
#   4. a cron service keeps no container running between runs.
#
# Usage: SERVERA_URL=http://servera.localhost scripts/cron-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
PID=""
NAME="cron-test-$(date +%s)"
cleanup() {
  if [ -n "$PID" ] && [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/$PID" -H "Content-Type: application/json" \
      -H "Origin: $URL" -d "{\"confirmName\":\"$NAME\"}" || true
  fi
  rm -f "$JAR"
}
trap cleanup EXIT

api() { # method path [json]
  local method=$1 path=$2 body=${3:-}
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$method" "$URL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${body:+-d "$body"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
ok() { echo "✔ $*"; }
fail() { echo "✖ $*" >&2; exit 1; }
# log_of <service-id>: the latest deployment's log lines, one per line.
log_of() {
  local dep
  dep=$(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["id"]')
  # The endpoint streams server-sent events; every data line with log lines carries "line" fields.
  curl -sS -m 5 -b "$JAR" "$URL/api/v1/deployments/$dep/logs" 2>/dev/null | python3 -c '
import sys, json
for raw in sys.stdin:
    if not raw.startswith("data: "):
        continue
    try:
        d = json.loads(raw[6:])
    except ValueError:
        continue
    for l in d if isinstance(d, list) else [d]:
        if isinstance(l, dict) and "line" in l:
            print(l["line"])' || true
}
wait_active() {
  for _ in $(seq 1 90); do
    st=$(api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["status"]')
    [ "$st" = active ] && return 0
    [ "$st" = failed ] && fail "deployment failed"
    sleep 2
  done
  fail "deployment did not become active"
}
wait_log() { # service-id pattern seconds
  for _ in $(seq 1 "$3"); do
    grep -q -- "$2" <<<"$(log_of "$1")" && return 0
    sleep 1
  done
  return 1
}

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')

# 1. The image's own command.
HELLO=$(api POST "/projects/$PID/services" '{"name":"hello","source":{"type":"image","image":"hello-world:latest"}}' | json 'd["id"]')
api PUT "/services/$HELLO/config?environment=$ENV" '{"source":{"type":"image","image":"hello-world:latest"},"build":{},"deploy":{"cronSchedule":"0 0 1 1 *"},"networking":{},"backup":{}}' >/dev/null
api POST "/services/$HELLO/deployments?environment=$ENV" >/dev/null
wait_active "$HELLO"
api POST "/services/$HELLO/cron/run?environment=$ENV" >/dev/null
wait_log "$HELLO" "Hello from Docker" 90 || fail "the image's own command did not run"
ok "a cron run without a start command runs the image's command"

# 2 and 3. The volume, and no overlap.
JOB=$(api POST "/projects/$PID/services" '{"name":"job","source":{"type":"image","image":"alpine:3.22"}}' | json 'd["id"]')
api POST "/services/$JOB/volumes?environment=$ENV" '{"mountPath":"/data"}' >/dev/null
api PUT "/services/$JOB/config?environment=$ENV" '{"source":{"type":"image","image":"alpine:3.22"},"build":{},"deploy":{"cronSchedule":"0 0 1 1 *","startCommand":"echo run-$(cat /data/count 2>/dev/null || echo 0); echo $(( $(cat /data/count 2>/dev/null || echo 0) + 1 )) > /data/count; sleep 15"},"networking":{},"backup":{}}' >/dev/null
api POST "/services/$JOB/deployments?environment=$ENV" >/dev/null
wait_active "$JOB"
api POST "/services/$JOB/cron/run?environment=$ENV" >/dev/null
wait_log "$JOB" "run-0" 60 || fail "first run did not start"
api POST "/services/$JOB/cron/run?environment=$ENV" >/dev/null
wait_log "$JOB" "Cron run skipped: the previous run is still running" 10 || fail "a second run started over the first"
ok "a run that comes due while the last one runs is skipped"
wait_log "$JOB" "Cron run finished with exit code 0" 40 || fail "first run did not finish"
api POST "/services/$JOB/cron/run?environment=$ENV" >/dev/null
wait_log "$JOB" "run-1" 60 || fail "the second run did not see the first run's file"
ok "cron runs get the service's volume"

# 4. Nothing runs between runs.
sleep 20
running=$(docker ps --filter "label=dev.servera.service=$JOB" --format '{{.Names}}'; for n in $(docker ps --format '{{.Names}}' -f name='^servera-node[0-9]+$'); do docker exec "$n" docker ps --filter "label=dev.servera.service=$JOB" --format '{{.Names}}' 2>/dev/null || true; done)
[ -z "$running" ] || fail "a cron service has a container running between runs: $running"
ok "no container runs between cron runs"
echo "cron test passed"
