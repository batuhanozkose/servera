#!/usr/bin/env bash
# Tests scripts/upgrade.sh against the local dev stack:
#   1. a good upgrade (same code, new image tags): healthy, data kept
#   2. a bad upgrade: the "new version" deletes data and crashes; the upgrade must roll back,
#      restore the database from its pre-upgrade backup and run the previous images again
#
# Usage: scripts/upgrade-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DEV="$ROOT/deploy/dev"
BACKUPS=$(mktemp -d)
JAR=$(mktemp)

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
login() {
  for _ in $(seq 1 30); do api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null 2>&1 && return; sleep 2; done
  fail "cannot log in"
}
marker_exists() { docker exec servera-db psql -U servera -d servera -tAc "SELECT count(*) FROM projects WHERE name='upgrade-marker' AND deleted_at IS NULL"; }
upgrade() { "$ROOT/scripts/upgrade.sh" --dir "$DEV" --compose-file "$DEV/compose.yaml" --env-file "$DEV/.env" --backup-dir "$BACKUPS" --no-pull "$@"; }

cleanup() {
  # Back to the normal dev images.
  sed -i.bak '/^SERVERA_SERVER_IMAGE=/d; /^SERVERA_AGENT_IMAGE=/d' "$DEV/.env" && rm -f "$DEV/.env.bak"
  docker compose -f "$DEV/compose.yaml" --env-file "$DEV/.env" up -d servera-server servera-agent >/dev/null 2>&1 || true
  docker rmi servera/server:upgrade-good servera/agent:upgrade-good servera/server:upgrade-bad >/dev/null 2>&1 || true
  rm -f "$JAR"
}
trap cleanup EXIT

login
api POST /projects '{"name":"upgrade-marker"}' >/dev/null
[ "$(marker_exists)" = 1 ] && ok "marker project created"

step "Good upgrade"
docker tag servera/server:dev servera/server:upgrade-good
docker tag servera/agent:dev servera/agent:upgrade-good
upgrade --server-image servera/server:upgrade-good --agent-image servera/agent:upgrade-good
[ "$(docker inspect -f '{{.Config.Image}}' servera-server)" = servera/server:upgrade-good ] && ok "running the new image"
[ "$(marker_exists)" = 1 ] && ok "data kept"
ls "$BACKUPS"/*-before-upgrade.dump >/dev/null && ok "pre-upgrade backup written"

step "Bad upgrade (deletes data, then crashes)"
docker build -q -t servera/server:upgrade-bad - >/dev/null <<'DOCKERFILE'
FROM postgres:18-alpine
ENTRYPOINT ["sh", "-c", "psql \"$SERVERA_DATABASE_URL\" -c \"UPDATE projects SET deleted_at = now() WHERE name = 'upgrade-marker'\"; sleep 3; exit 1"]
DOCKERFILE
set +e
OUT=$(upgrade --server-image servera/server:upgrade-bad --agent-image servera/agent:upgrade-good --timeout 40 2>&1)
RC=$?
set -e
echo "$OUT" | tail -5
[ $RC -ne 0 ] && ok "upgrade reported failure" || fail "a broken upgrade reported success"
echo "$OUT" | grep -c "rolled back" >/dev/null && ok "rolled back" || fail "no rollback: $OUT"
[ "$(docker inspect -f '{{.Config.Image}}' servera-server)" = servera/server:upgrade-good ] && ok "previous image is running again"
curl -sf "$URL/healthz" >/dev/null && ok "control plane healthy"
[ "$(marker_exists)" = 1 ] && ok "database restored: the data the bad version deleted is back" || fail "data not restored"

step "Clean up"
login
PID=$(docker exec servera-db psql -U servera -d servera -tAc "SELECT id FROM projects WHERE name='upgrade-marker' AND deleted_at IS NULL LIMIT 1")
api DELETE "/projects/$PID" '{"confirmName":"upgrade-marker"}' >/dev/null && ok "marker project deleted"
printf '\n\033[1;32mUpgrade test passed.\033[0m\n'
