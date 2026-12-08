#!/usr/bin/env bash
# The Railway importer end to end against the local dev stack, with a fake Railway API
# (scripts/testdata/fake-railway.py) shaped like a real project: two environments that share one
# app on different branches and otherwise have services of their own.
#   1. the plan lists every environment, production first, each with its own services
#   2. one import creates both environments; each holds only its own services
#   3. the shared app keeps each environment's branch, variables and references
#   4. shared variables and generated domains are per environment
#   5. cards are laid out so a service sits below the services that use it
#   6. the older single-environment request still works
#
# Nothing is deployed (the fake repositories do not exist). Usage: scripts/import-test.sh
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
COMPOSE=(docker compose -f "$ROOT/deploy/dev/compose.yaml" --env-file "$ROOT/deploy/dev/.env")
CREATED=()

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
wait_server() {
  for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && return; sleep 2; done
  fail "server did not come back"
}

cleanup() {
  for p in "${CREATED[@]:-}"; do
    [ -n "$p" ] || continue
    name=$(api GET "/projects/$p" 2>/dev/null | json 'd["project"]["name"]' 2>/dev/null || true)
    [ -n "$name" ] && api DELETE "/projects/$p" "{\"confirmName\":\"$name\"}" >/dev/null 2>&1 || true
  done
  docker rm -f servera-test-railway >/dev/null 2>&1 || true
  "${COMPOSE[@]}" up -d servera-server >/dev/null 2>&1 || true # back to the real Railway API
  rm -rf "$WORK"
}
trap cleanup EXIT

step "Fake Railway and a server pointed at it"
docker rm -f servera-test-railway >/dev/null 2>&1 || true
docker run -d --name servera-test-railway --network servera-system -v "$ROOT/scripts/testdata:/t:ro" \
  python:3.13-alpine python -u /t/fake-railway.py 8080 >/dev/null
SERVERA_RAILWAY_API_URL=http://servera-test-railway:8080 "${COMPOSE[@]}" up -d servera-server >/dev/null
wait_server
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
ok "ready"

step "Plan: every environment, production first"
PLAN=$(api POST /import/railway/plan '{"token":"fake","projectId":"proj-1"}')
expect "environments in order" "$(echo "$PLAN" | json '",".join(e["name"] for e in d["environments"])')" "production,development"
expect "production services" "$(echo "$PLAN" | json '",".join(s["name"] for s in d["environments"][0]["services"])')" "Postgres,Redis,webapp,webapp-worker"
expect "development services" "$(echo "$PLAN" | json '",".join(s["name"] for s in d["environments"][1]["services"])')" "MCP,Postgres-dev,webapp"
expect "development branch in the plan" "$(echo "$PLAN" | json '[s for s in d["environments"][1]["services"] if s["name"]=="webapp"][0]["config"]["source"]["branch"]')" "development"

step "Import both environments in one go"
RES=$(api POST /import/railway '{"token":"fake","projectId":"proj-1","deploy":false}')
P=$(echo "$RES" | json 'd["project"]["id"]')
CREATED+=("$P")
expect "environments created" "$(echo "$RES" | json '",".join(e["name"] for e in d["environments"])')" "production,development"
PROD=$(echo "$RES" | json 'd["environments"][0]["id"]')
DEV=$(echo "$RES" | json 'd["environments"][1]["id"]')

canvas() { api GET "/projects/$P/canvas?environment=$1"; }
names() { canvas "$1" | json '",".join(sorted(s["service"]["name"] for s in d["services"]))'; }
sid() { canvas "$1" | json "[s['service']['id'] for s in d['services'] if s['service']['name']=='$2'][0]"; }
expect "production holds only its services" "$(names "$PROD")" "Postgres,Redis,webapp,webapp-worker"
expect "development holds only its services" "$(names "$DEV")" "MCP,Postgres-dev,webapp"

step "The shared app is configured per environment"
APP=$(sid "$PROD" webapp)
expect "same service in both" "$(sid "$DEV" webapp)" "$APP"
expect "production branch" "$(api GET "/services/$APP/config?environment=$PROD" | json 'd["source"]["branch"]')" "main"
expect "development branch" "$(api GET "/services/$APP/config?environment=$DEV" | json 'd["source"]["branch"]')" "development"
var() { api GET "/services/$1/variables?environment=$2" | json "[v['value'] for v in d['variables'] if v['key']=='$3'][0]"; }
expect "production reference" "$(var "$APP" "$PROD" DATABASE_URL)" '${{Postgres.DATABASE_URL}}'
expect "development reference" "$(var "$APP" "$DEV" DATABASE_URL)" '${{Postgres-dev.DATABASE_URL}}'
expect "production only variable" "$(api GET "/services/$APP/variables?environment=$DEV" | json "str(any(v['key']=='REDIS_URL' for v in d['variables']))")" "False"
expect "development connection" "$(canvas "$DEV" | json "len([c for c in d['connections'] if c['keys']==['DATABASE_URL']])")" "2"
PGDEV=$(sid "$DEV" Postgres-dev)
expect "each database keeps its password" "$(var "$PGDEV" "$DEV" POSTGRES_PASSWORD)" "dev-secret"

step "Cards are laid out by their connections"
y() { canvas "$PROD" | json "[s['service']['canvasY'] for s in d['services'] if s['service']['name']=='$1'][0]"; }
[ "$(python3 -c "print($(y webapp) < $(y Postgres))")" = True ] && ok "webapp sits above the Postgres it uses" || fail "layout: webapp $(y webapp), Postgres $(y Postgres)"

step "Shared variables and domains per environment"
expect "production shared variable" "$(api GET "/projects/$P/shared-variables?environment=$PROD" | json '",".join(v["key"] for v in d["variables"])')" "APP_NAME"
expect "development has none" "$(api GET "/projects/$P/shared-variables?environment=$DEV" | json 'len(d["variables"])')" "0"
DOM=$(canvas "$DEV" | json "[s['domains'][0]['hostname'] for s in d['services'] if s['service']['name']=='webapp'][0]")
case "$DOM" in *-development.*) ok "development domain $DOM" ;; *) fail "development domain: $DOM" ;; esac

step "The single-environment request still works"
RES=$(api POST /import/railway '{"token":"fake","projectId":"proj-1","environmentId":"env-dev","deploy":false}')
P2=$(echo "$RES" | json 'd["project"]["id"]')
CREATED+=("$P2")
expect "one environment, named after Railway's" "$(echo "$RES" | json '",".join(e["name"] for e in d["environments"])')" "development"

printf '\n\033[1;32mImport test passed\033[0m\n'
