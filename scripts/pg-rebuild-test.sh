#!/usr/bin/env bash
# Rebuilds of a Postgres database (ADR 0027) end to end against the local dev stack (make pg-images):
#   1. a database on the old postgres:18-alpine image, with a second database, a login role, grants,
#      contrib extensions, a database setting and a sequence, is rebuilt onto Servera's image:
#      every table counted on both sides, the code-point collation, roles, databases, settings and
#      extensions all there, the sequence continues, writes work
#   2. a rebuild is refused while one is open, and a major cannot go down
#   3. Roll Back returns to the previous image and data, writable again; the database keeps its
#      address on the network through every switch
#   4. rebuilt again and finished: the previous directory and its WAL are removed
#   5. PostgreSQL 16 is upgraded to 18 the same way
#
# Usage: scripts/pg-rebuild-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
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
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w'}))" "$1" "${2:-r}"; }
sql() { api POST "/services/$1/database/query?environment=$ENV" "$(q "$2")" | json 'd["rows"][0][0]'; }
write() { local c; c=$(code POST "/services/$1/database/query?environment=$ENV" "$(q "$2" w)"); [ "$c" = 200 ] || fail "$2: $(cat "$WORK/body")"; }
node() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$1'][0]$2"; }
wait_active() { # and accepting queries
  for _ in $(seq 1 150); do
    if [ "$(node "$1" '["deployment"]["status"]' 2>/dev/null || true)" = active ] &&
      [ "$(code POST "/services/$1/database/query?environment=$ENV" "$(q 'select 1')")" = 200 ]; then return; fi
    sleep 2
  done
  fail "the database did not become active"
}
addr() { # the database container's address on its environment network
  docker ps -q --filter "label=dev.servera.service=$1" | head -n 1 | xargs docker inspect |
    python3 -c "import sys,json; print(''.join(v['IPAddress'] for k, v in json.load(sys.stdin)[0]['NetworkSettings']['Networks'].items() if k.startswith('servera-env-')))"
}
version() { api GET "/services/$1/database/version?environment=$ENV" | json "$2"; }
wait_rebuild() { # service id, wanted status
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
  docker rm -f pg-rebuild-test-legacy >/dev/null 2>&1 || true
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"pg-rebuild-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "A database on the old Alpine image, with everything a real one has"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"pg-rebuild-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","name":"legacy","deploy":false}' | json 'd["id"]')
wait_active "$PG" # the template's own first deployment
CFG=$(api GET "/services/$PG/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['source']['image']='postgres:18-alpine'; print(json.dumps(d))")
api PUT "/services/$PG/config?environment=$ENV" "$CFG" >/dev/null
api PATCH "/services/$PG/variables?environment=$ENV" '{"set":{"PGDATA":"/var/lib/postgresql/data"},"remove":["POSTGRES_INITDB_ARGS"]}' >/dev/null
DEP=$(api POST "/services/$PG/deployments?environment=$ENV" | json 'd["id"]')
for _ in $(seq 1 60); do
  ST=$(api GET "/deployments/$DEP" | json 'd["deployment"]["status"] + "|" + d["deployment"]["statusDetail"]')
  case "$ST" in failed\|* | active\|*) break ;; esac
  sleep 2
done
case "$ST" in *"would start an empty database"*) ok "an image pointed beside the volume's cluster is refused" ;; *) fail "the deployment was not refused: $ST" ;; esac
# A legacy database: initialised by the Alpine image itself, in its old default directory, the
# way databases were before Servera had its own image (the template's cluster stays beside it).
C=$(docker ps -q --filter "label=dev.servera.service=$PG" | head -n 1)
VOL=$(docker inspect "$C" | python3 -c "import sys,json; print([m['Name'] for m in json.load(sys.stdin)[0]['Mounts'] if m['Type'] == 'volume'][0])")
docker rm -f pg-rebuild-test-legacy >/dev/null 2>&1 || true
docker run -d --name pg-rebuild-test-legacy -v "$VOL:/var/lib/postgresql" -e PGDATA=/var/lib/postgresql/data \
  $(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$C" | grep -E '^POSTGRES_(USER|PASSWORD|DB)=' | sed 's/^/-e /' | tr '\n' ' ') \
  postgres:18-alpine >/dev/null
for _ in $(seq 1 60); do docker logs pg-rebuild-test-legacy 2>&1 | grep -q "init process complete" && break; sleep 1; done
sleep 2
docker stop -t 30 pg-rebuild-test-legacy >/dev/null && docker rm pg-rebuild-test-legacy >/dev/null
api POST "/services/$PG/deployments?environment=$ENV" >/dev/null
for _ in $(seq 1 60); do [ "$(version "$PG" 'd["image"]' 2>/dev/null || true)" = postgres:18-alpine ] && break; sleep 2; done
wait_active "$PG"
write "$PG" "create role app_user login password 'app-secret'"
write "$PG" "create database analytics owner app_user"
write "$PG" "create extension hstore; create extension pg_trgm"
write "$PG" "create table items (id serial primary key, name text not null, tags hstore); insert into items (name, tags) select 'item ' || g, hstore('n', g::text) from generate_series(1, 1500) g; create index on items using gin (name gin_trgm_ops)"
write "$PG" "create schema billing; create table billing.invoices (id bigint generated always as identity primary key, total numeric(10,2)); insert into billing.invoices (total) select g * 1.5 from generate_series(1, 300) g"
write "$PG" "create view big_items as select * from items where id > 1000; comment on table items is 'the catalogue'; grant select on items to app_user"
write "$PG" "create table words (w text); insert into words values ('banana'), ('Apple'), ('apple'), ('Zebra'), ('éclair')"
write "$PG" "alter database app set work_mem = '8MB'"
expect "it runs postgres:18-alpine" "$(version "$PG" 'd["image"]')" "postgres:18-alpine"
expect "initialised by it, with musl's en_US.utf8" "$(version "$PG" 'd["collation"]')" "en_US.utf8"
expect "which sorts by code point (musl)" "$(version "$PG" '(d["codePoint"], d["keepLocale"], d["serveraImage"])')" "(True, '', False)"
expect "and can be rebuilt onto 18" "$(version "$PG" 'd["targets"]')" "['18']"
ADDR=$(addr "$PG")
[ -n "$ADDR" ] || fail "the database container has no address"

step "Rebuilt onto Servera's image"
expect "a major cannot go down" "$(code POST "/services/$PG/database/rebuild?environment=$ENV" '{"version":"16"}')" "422"
api POST "/services/$PG/database/rebuild?environment=$ENV" '{"version":"18"}' >/dev/null
expect "a second rebuild is refused while one runs" "$(code POST "/services/$PG/database/rebuild?environment=$ENV" '{"version":"18"}')" "409"
wait_rebuild "$PG" switched
expect "it runs Servera's image" "$(version "$PG" 'd["image"]')" "servera/postgres:18-dev"
expect "at the same address (clients that cache it keep working)" "$(addr "$PG")" "$ADDR"
expect "in a new directory" "$(sql "$PG" "select current_setting('data_directory') like '/var/lib/postgresql/18/rebuild-%'")" "t"
expect "with the builtin C.UTF-8 collation" "$(sql "$PG" "select datlocprovider::text || ':' || datlocale from pg_database where datname = current_database()")" "b:C.UTF-8"
expect "every table was counted on both sides" "$(version "$PG" '(d["rebuild"]["doc"]["tables"], d["rebuild"]["doc"]["rows"])')" "(3, 1805)"
expect "the second database came with it, owned by its role" "$(sql "$PG" "select pg_get_userbyid(datdba) from pg_database where datname = 'analytics'")" "app_user"
expect "the role keeps its password" "$(sql "$PG" "select rolcanlogin and rolpassword like 'SCRAM-SHA-256%' from pg_authid where rolname = 'app_user'")" "t"
expect "and its grant" "$(sql "$PG" "select has_table_privilege('app_user', 'public.items', 'select')")" "t"
expect "the extensions are there" "$(sql "$PG" "select string_agg(extname, ',' order by extname) from pg_extension where extname in ('hstore', 'pg_trgm')")" "hstore,pg_trgm"
expect "the database setting too" "$(sql "$PG" "select array_to_string(setconfig, ',') from pg_db_role_setting s join pg_database d on d.oid = s.setdatabase where d.datname = 'app'")" "work_mem=8MB"
expect "the view and the comment" "$(sql "$PG" "select count(*) || ':' || obj_description('public.items'::regclass) from big_items")" "500:the catalogue"
expect "text sorts by code point, as before" "$(sql "$PG" "select string_agg(w, ',' order by w) from words")" "Apple,Zebra,apple,banana,éclair"
write "$PG" "insert into items (name) values ('after the switch')"
expect "the sequence continues and writes work" "$(sql "$PG" "select max(id) from items")" "1501"
expect "the identity continues" "$(sql "$PG" "select max(id) from billing.invoices")" "300"
for _ in $(seq 1 40); do
  [ "$(api GET "/services/$PG/backups?environment=$ENV" | json '[b["trigger"] for b in d if b["kind"] == "base" and b["status"] == "succeeded"]')" = "['rebuild']" ] && break
  sleep 3
done
expect "a base backup of the new cluster was taken" "$(api GET "/services/$PG/backups?environment=$ENV" | json '[b["trigger"] for b in d if b["kind"] == "base" and b["status"] == "succeeded"]')" "['rebuild']"
expect "nothing is left to deploy" "$(node "$PG" '["settingsChanged"]')" "False"

step "Roll Back"
api POST "/services/$PG/database/rebuild/rollback?environment=$ENV" >/dev/null
wait_rebuild "$PG" rolled-back
expect "it runs the previous image again" "$(version "$PG" 'd["image"]')" "postgres:18-alpine"
expect "on its own data" "$(sql "$PG" "select current_setting('data_directory')")" "/var/lib/postgresql/data"
expect "still at the same address" "$(addr "$PG")" "$ADDR"
expect "without what was written after the switch" "$(sql "$PG" "select count(*) from items")" "1500"
write "$PG" "insert into items (name) values ('after roll back')"
expect "and writable again" "$(sql "$PG" "select count(*) from items")" "1501"
expect "the rebuilt directory is gone" "$(sql "$PG" "select count(*) from pg_ls_dir('/var/lib/postgresql/18') d where d like 'rebuild-%'")" "0"
expect "the WAL archive is back in place" "$(sql "$PG" "select count(*) from pg_ls_dir('/var/lib/postgresql') d where d like 'wal-archive-%'")" "0"

step "Rebuilt again, and finished"
api POST "/services/$PG/database/rebuild?environment=$ENV" '{"version":"18"}' >/dev/null
wait_rebuild "$PG" switched
expect "the rows written after the Roll Back came along" "$(sql "$PG" "select count(*) from items")" "1501"
for _ in $(seq 1 40); do
  [ "$(api GET "/services/$PG/backups?environment=$ENV" | json 'len([b for b in d if b["kind"] == "base" and b["status"] == "succeeded"])')" = 2 ] && break
  sleep 3
done
write "$PG" "insert into items (name) values ('pitr-A')"
sleep 2; TARGET=$(date -u +%Y-%m-%dT%H:%M:%SZ); sleep 2
write "$PG" "insert into items (name) values ('pitr-B')"
write "$PG" "select pg_switch_wal()"
sleep 3
NEW=$(api POST "/services/$PG/pitr?environment=$ENV" "{\"targetTime\":\"$TARGET\"}" | json 'd["id"]')
wait_active "$NEW"
expect "point-in-time recovery works on the rebuilt cluster (its own base backup and WAL)" "$(sql "$NEW" "select string_agg(name, ',' order by name) from items where name like 'pitr-%'")" "pitr-A"
api POST "/services/$PG/database/rebuild/finish?environment=$ENV" >/dev/null
expect "it is finished" "$(version "$PG" 'd["rebuild"]["status"]')" "finished"
expect "the previous directory is removed" "$(sql "$PG" "select count(*) from pg_ls_dir('/var/lib/postgresql') d where d = 'data'")" "0"
expect "and its WAL archive" "$(sql "$PG" "select count(*) from pg_ls_dir('/var/lib/postgresql') d where d like 'wal-archive-%'")" "0"
expect "nothing more to rebuild" "$(code POST "/services/$PG/database/rebuild?environment=$ENV" '{"version":"18"}')" "422"

step "PostgreSQL 16 upgraded to 18"
PG16=$(api POST "/projects/$P/services" '{"template":"postgres","name":"pg16","version":"16","deploy":true}' | json 'd["id"]')
wait_active "$PG16"
write "$PG16" "create extension vector; create table docs (id int primary key, embedding vector(3)); insert into docs select g, ('[' || g || ',1,2]')::vector from generate_series(1, 250) g"
expect "it runs 16, and offers the newer majors only" "$(version "$PG16" '(d["major"], d["targets"])')" "('16', ['18', '17'])"
api POST "/services/$PG16/database/rebuild?environment=$ENV" '{"version":"18"}' >/dev/null
wait_rebuild "$PG16" switched
expect "it runs 18" "$(sql "$PG16" "select current_setting('server_version_num')::int / 10000")" "18"
expect "in a directory of 18" "$(sql "$PG16" "select current_setting('data_directory') like '/var/lib/postgresql/18/rebuild-%'")" "t"
expect "with its vectors" "$(sql "$PG16" "select count(*) || ':' || (select embedding::text from docs where id = 7) from docs")" "250:[7,1,2]"
api POST "/services/$PG16/database/rebuild/finish?environment=$ENV" >/dev/null
expect "and 16's directory is gone" "$(sql "$PG16" "select count(*) from pg_ls_dir('/var/lib/postgresql/16') d")" "0"

printf '\n\033[1;32mPostgreSQL rebuild test passed.\033[0m\n'
