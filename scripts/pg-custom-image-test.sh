#!/usr/bin/env bash
# Custom PostgreSQL images (ADR 0027) end to end against the local dev stack (make pg-images):
#   1. an image of an older major is refused before the database stops: it keeps running, data intact
#   2. an image without an extension the database uses is refused
#   3. a PGDATA that points beside the data (an empty database) is refused
#   4. the official image of the same major is accepted, at the same address, with the data
#   5. a database on 17 is rebuilt onto a custom image (refused for an older release of the major)
#   6. Citus on the same major keeps its own start library, so the extension works, and a
#      redeploy leaves no unnamed volume behind
#
# Usage: scripts/pg-custom-image-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
CITUS=${CITUS_IMAGE:-citusdata/citus:14.2.0-pg17}
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
code() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w'}))" "$1" "${2:-r}"; }
sql() { api POST "/services/$1/database/query?environment=$ENV" "$(q "$2")" | json 'd["rows"][0][0]'; }
write() { local c; c=$(code POST "/services/$1/database/query?environment=$ENV" "$(q "$2" w)"); [ "$c" = 200 ] || fail "$2: $(cat "$WORK/body")"; }
node() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$1'][0]$2"; }
version() { api GET "/services/$1/database/version?environment=$ENV" | json "$2"; }
wait_active() {
  for _ in $(seq 1 150); do
    if [ "$(node "$1" '["deployment"]["status"]' 2>/dev/null || true)" = active ] &&
      [ "$(code POST "/services/$1/database/query?environment=$ENV" "$(q 'select 1')")" = 200 ]; then return; fi
    sleep 2
  done
  fail "the database did not become active"
}
addr() {
  docker ps -q --filter "label=dev.servera.service=$1" | head -n 1 | xargs docker inspect |
    python3 -c "import sys,json; print(''.join(v['IPAddress'] for k, v in json.load(sys.stdin)[0]['NetworkSettings']['Networks'].items() if k.startswith('servera-env-')))"
}
set_image() {
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['source']['image']=sys.argv[1]; print(json.dumps(d))" "$2")
  api PUT "/services/$1/config?environment=$ENV" "$cfg" >/dev/null
}
deploy() { # service id → the deployment's final status and detail, "status|detail"
  local id st
  id=$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 200); do
    st=$(api GET "/deployments/$id" | json 'd["deployment"]["status"] + "|" + d["deployment"]["statusDetail"]')
    case "$st" in active\|* | failed\|* | crashed\|*) echo "$st"; return ;; esac
    sleep 2
  done
  echo "timeout|$st"
}
wait_rebuild() {
  local st=""
  for _ in $(seq 1 300); do
    st=$(version "$1" 'd["rebuild"]["status"] + ":" + d["rebuild"]["step"]' 2>/dev/null || true)
    case "$st" in
      "$2:") return ;;
      failed:*) fail "the rebuild failed: $(version "$1" 'd["rebuild"]["detail"]')" ;;
    esac
    sleep 3
  done
  fail "the rebuild did not reach $2 (last: $st)"
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"pg-custom-image-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "A database on Servera's image, with data and pgvector"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"pg-custom-image-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","name":"main","deploy":true}' | json 'd["id"]')
wait_active "$PG"
write "$PG" "create extension vector; create table notes (id serial primary key, body text, v vector(3)); insert into notes (body) select 'note ' || g from generate_series(1, 250) g"
IMAGE=$(version "$PG" 'd["image"]')
ADDR=$(addr "$PG")
PGDATA=$(version "$PG" 'd["pgdata"]')
ok "PostgreSQL 18 on $IMAGE at $ADDR"

step "An older major is refused"
set_image "$PG" "$CITUS"
contains "the deployment fails" "$(deploy "$PG")" "failed|"
contains "saying why" "$(api GET "/services/$PG/deployments?environment=$ENV&limit=1" | json 'd[0]["statusDetail"]')" "cannot move back to an older major"
expect "the database keeps running on its image" "$(version "$PG" 'd["image"]')" "$IMAGE"
expect "with its data" "$(sql "$PG" "select count(*) from notes")" "250"

step "An image without an extension the database uses is refused"
set_image "$PG" "postgres:18"
D=$(deploy "$PG")
contains "the deployment fails" "$D" "failed|"
contains "naming the extension" "$D" "uses vector"
expect "the database keeps running" "$(version "$PG" 'd["image"]')" "$IMAGE"

step "A data directory beside the data is refused"
write "$PG" "drop extension vector cascade"
api PATCH "/services/$PG/variables?environment=$ENV" '{"set":{"PGDATA":"/var/lib/postgresql/18/elsewhere"}}' >/dev/null
D=$(deploy "$PG")
contains "the deployment fails" "$D" "failed|"
contains "saying it would start empty" "$D" "would start an empty database"
expect "the database keeps running" "$(sql "$PG" "select count(*) from notes")" "250"
api PATCH "/services/$PG/variables?environment=$ENV" "{\"set\":{\"PGDATA\":\"$PGDATA\"}}" >/dev/null

step "The official image of the same major is accepted"
contains "the deployment goes live" "$(deploy "$PG")" "active|"
wait_active "$PG"
expect "it runs the official image" "$(version "$PG" 'd["image"]')" "postgres:18"
expect "on the same data" "$(sql "$PG" "select count(*) from notes")" "250"
expect "at the same address" "$(addr "$PG")" "$ADDR"

step "PostgreSQL 17 rebuilt onto a custom image"
PG17=$(api POST "/projects/$P/services" '{"template":"postgres","name":"pg17","version":"17","deploy":true}' | json 'd["id"]')
wait_active "$PG17"
write "$PG17" "create table events (id bigserial primary key, kind text not null); insert into events (kind) select 'e' || (g % 7) from generate_series(1, 900) g"
expect "an image that is not PostgreSQL is refused before anything changes" "$(code POST "/services/$PG17/database/rebuild?environment=$ENV" '{"image":"busybox:1.37"}')" "422"
expect "a version that does not match the image is refused" "$(code POST "/services/$PG17/database/rebuild?environment=$ENV" "{\"image\":\"postgres:17\",\"version\":\"18\"}")" "422"
if [ "$(code POST "/services/$PG17/database/rebuild?environment=$ENV" "{\"image\":\"$CITUS\"}")" = 422 ]; then
  contains "an older release of the major is refused (a dump only loads forward)" "$(cat "$WORK/body")" "older than the database's"
else
  wait_rebuild "$PG17" rolled-back 2>/dev/null || true
  fail "$CITUS was accepted: pick a Citus tag older than Servera's 17 for this check"
fi
api POST "/services/$PG17/database/rebuild?environment=$ENV" '{"image":"postgres:17"}' >/dev/null
wait_rebuild "$PG17" switched
expect "it runs the custom image" "$(version "$PG17" 'd["image"]')" "postgres:17"
expect "every row came with it" "$(sql "$PG17" "select count(*) from events")" "900"
expect "counted on both sides" "$(version "$PG17" 'd["rebuild"]["doc"]["rows"]')" "900"
api POST "/services/$PG17/database/rebuild/finish?environment=$ENV" >/dev/null

step "Citus deployed on the same major keeps its own start library"
set_image "$PG17" "$CITUS"
contains "the deployment goes live" "$(deploy "$PG17")" "active|"
wait_active "$PG17"
expect "the image's own library loads first" "$(sql "$PG17" "show shared_preload_libraries")" "citus,pg_stat_statements"
write "$PG17" "create extension citus"
contains "so the extension works" "$(sql "$PG17" "select citus_version()")" "Citus"
expect "on the same data" "$(sql "$PG17" "select count(*) from events")" "900"
ANON=$(docker volume ls -q --filter dangling=true | grep -cE '^[0-9a-f]{64}$' || true)
set_image "$PG17" "postgres:17"
contains "an image without Citus is refused while it is in use" "$(deploy "$PG17")" "uses citus"
write "$PG17" "drop extension citus"
contains "and accepted once it is dropped" "$(deploy "$PG17")" "active|"
expect "leaves no unnamed volume behind" "$(docker volume ls -q --filter dangling=true | grep -cE '^[0-9a-f]{64}$' || true)" "$ANON"

printf '\n\033[1;32mCustom PostgreSQL images work.\033[0m\n'
