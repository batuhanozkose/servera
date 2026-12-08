#!/usr/bin/env bash
# The database browser (ADR 0026) end to end against the local dev stack, on a fresh Postgres and
# Valkey:
#   Postgres: a write is refused while read-only and runs with writes allowed; tables, a filtered
#   and sorted page with NULL told apart from ''; staged changes applied in one transaction, and a
#   batch with a stale row refused whole; health findings; extensions installed and removed.
#   Redis: keys found with SCAN by pattern; a hash read by field; a key created, expired, deleted;
#   a writing command refused while read-only; health.
#
# Usage: scripts/db-browser-test.sh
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
status() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w'}))" "$1" "${2:-r}"; }
hex() { printf '%s' "$1" | od -An -tx1 | tr -d ' \n'; }

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"db-browser-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "A Postgres and a Valkey"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"db-browser-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","deploy":true}' | json 'd["id"]')
RD=$(api POST "/projects/$P/services" '{"template":"valkey","deploy":true}' | json 'd["id"]')
for _ in $(seq 1 90); do
  states=$(api GET "/projects/$P/canvas?environment=$ENV" | json '",".join(sorted((s["deployment"] or {}).get("status","") for s in d["services"]))')
  [ "$states" = "active,active" ] && break
  sleep 2
done
expect "both run" "$states" "active,active"
PGB="/services/$PG/database"
RDB="/services/$RD/database"
E="environment=$ENV"

step "Postgres: read-only by default"
expect "a write is refused while read-only" "$(status POST "$PGB/query?$E" "$(q 'create table t (x int)')")" "422"
grep -q "Allow Writes" "$WORK/body" && ok "and says how to allow it" || fail "message: $(cat "$WORK/body")"
api POST "$PGB/query?$E" "$(q "create table customers (id serial primary key, name text not null, email text, plan text default 'free');
insert into customers (name, email, plan) select 'Customer ' || g, case when g % 10 = 0 then null when g % 10 = 1 then '' else 'c' || g || '@example.com' end, case when g % 4 = 0 then 'pro' else 'free' end from generate_series(1, 40) g;" w)" >/dev/null
ok "writes run once allowed"
expect "the last statement's result" "$(api POST "$PGB/query?$E" "$(q 'select 1; select count(*) as n, $$a;b$$ as s from customers')" | json '(d["columns"], d["rows"])')" "(['n', 's'], [['40', 'a;b']])"

step "Postgres: browse"
expect "the table is listed" "$(api GET "$PGB/tables?$E" | json '[(t["schema"], t["name"], t["hasPk"]) for t in d]')" "[('public', 'customers', True)]"
FILTER=$(python3 -c "import json,urllib.parse; print(urllib.parse.quote(json.dumps([{'c':'plan','op':'eq','v':'pro'}])))")
PAGE=$(api GET "$PGB/rows?$E&table=public.customers&limit=3&sort=id&desc=true&filters=$FILTER")
expect "filtered, sorted, counted" "$(echo "$PAGE" | json '(d["total"], d["exact"], [r[0] for r in d["rows"]])')" "(10, True, ['40', '36', '32'])"
expect "columns carry types and the key" "$(echo "$PAGE" | json '[(c["name"], c["type"], c["pk"]) for c in d["columns"]][:2]')" "[('id', 'integer', True), ('name', 'text', False)]"
expect "NULL and '' differ" "$(api GET "$PGB/rows?$E&table=public.customers&limit=11&sort=id" | json '(d["rows"][0][2], d["rows"][9][2])')" "('', None)"

step "Postgres: staged changes"
api POST "$PGB/rows?$E" '{"table":"public.customers","changes":[{"op":"update","key":{"id":"2"},"values":{"name":"Ada","email":null}},{"op":"delete","key":{"id":"3"}},{"op":"insert","values":{"name":"Grace"}}]}' >/dev/null
expect "update, delete and insert applied" "$(api POST "$PGB/query?$E" "$(q "select string_agg(id || ':' || name || ':' || coalesce(email, 'NULL') || ':' || plan, ',' order by id) from customers where id in (2, 3, 41)")" | json 'd["rows"][0][0]')" "2:Ada:NULL:free,41:Grace:NULL:free"
expect "a batch with a row that is gone is refused" "$(status POST "$PGB/rows?$E" '{"table":"public.customers","changes":[{"op":"update","key":{"id":"4"},"values":{"name":"Changed"}},{"op":"delete","key":{"id":"3"}}]}')" "409"
expect "and nothing of it was saved" "$(api POST "$PGB/query?$E" "$(q 'select name from customers where id = 4')" | json 'd["rows"][0][0]')" "Customer 4"

step "Postgres: health and extensions"
expect "findings are a list" "$(api GET "$PGB/health?$E" | json 'type(d["findings"]).__name__')" "list"
expect "pg_stat_statements loads with new databases" "$(api GET "$PGB/health?$E" | json '"pg_stat_statements" in d["preload"]')" "True"
api POST "$PGB/extensions?$E" '{"name":"pgcrypto","install":true}' >/dev/null
expect "an extension installs" "$(api GET "$PGB/extensions?$E" | json '[e["installed"] is not None for e in d if e["name"]=="pgcrypto"][0]')" "True"
api POST "$PGB/extensions?$E" '{"name":"pgcrypto","install":false}' >/dev/null
expect "and is removed" "$(api GET "$PGB/extensions?$E" | json '[e["installed"] is None for e in d if e["name"]=="pgcrypto"][0]')" "True"
expect "a vacuum runs" "$(api POST "$PGB/actions?$E" '{"action":"vacuum"}' | json 'd["message"]')" "Vacuumed and analyzed."

step "Redis"
api POST "$RDB/key?$E" "{\"op\":\"create\",\"key\":\"$(hex user:1)\",\"value\":\"{\\\"name\\\":\\\"Ada\\\"}\"}" >/dev/null
api POST "$RDB/query?$E" "$(q 'HSET session:9 user 1 ip 10.0.0.1' w)" >/dev/null
for i in $(seq 1 30); do api POST "$RDB/key?$E" "{\"op\":\"create\",\"key\":\"$(hex "cache:$i")\",\"value\":\"v$i\",\"ttl\":600000}" >/dev/null; done
expect "keys by pattern (SCAN)" "$(api GET "$RDB/keys?$E&pattern=user:*" | json '[(k["key"]["text"], k["type"], k["preview"]["text"]) for k in d["keys"]]')" "[('user:1', 'string', '{\"name\":\"Ada\"}')]"
expect "every key, with its expiry" "$(api GET "$RDB/keys?$E&pattern=cache:*&limit=500" | json '(len(d["keys"]), all(0 < k["ttl"] <= 600000 for k in d["keys"]))')" "(30, True)"
expect "a hash by field" "$(api GET "$RDB/key?$E&key=$(hex session:9)" | json 'sorted((a["text"], b["text"]) for a, b in d["fields"])')" "[('ip', '10.0.0.1'), ('user', '1')]"
api POST "$RDB/key?$E" "{\"op\":\"expire\",\"key\":\"$(hex user:1)\",\"ttl\":60000}" >/dev/null
expect "an expiry is set" "$(api GET "$RDB/key?$E&key=$(hex user:1)" | json '0 < d["ttl"] <= 60000')" "True"
api POST "$RDB/key?$E" "{\"op\":\"delete\",\"key\":\"$(hex user:1)\"}" >/dev/null
expect "a deleted key is gone" "$(status GET "$RDB/key?$E&key=$(hex user:1)")" "404"
expect "a read command runs" "$(api POST "$RDB/query?$E" "$(q 'HGET session:9 ip')" | json 'd["reply"]')" "10.0.0.1"
expect "a writing command is refused while read-only" "$(status POST "$RDB/query?$E" "$(q 'FLUSHALL')")" "422"
expect "health reads INFO" "$(api GET "$RDB/health?$E" | json '("memory" in d["info"], type(d["findings"]).__name__)')" "(True, 'list')"

printf '\n\033[1;32mDatabase browser test passed.\033[0m\n'
