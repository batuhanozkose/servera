#!/usr/bin/env bash
# The database browser (ADR 0026) end to end against the local dev stack, on a fresh Postgres,
# Valkey, MySQL, MariaDB and MongoDB:
#   Postgres: a write is refused while read-only and runs with writes allowed; tables, a filtered
#   and sorted page with NULL told apart from ''; staged changes applied in one transaction, and a
#   batch with a stale row refused whole; health findings; extensions installed and removed.
#   Redis: keys found with SCAN by pattern; a hash read by field; a key created, expired, deleted;
#   a writing command refused while read-only; health.
#   MySQL and MariaDB: a write refused while read-only, DDL included; tables, a filtered page with
#   NULL told apart from the text NULL and binary values in hex; staged changes, and a batch with a
#   stale row refused whole; health.
#   MongoDB: collections across databases; documents filtered in the shell's notation; a document
#   inserted, replaced (its _id kept) and deleted; an expression's cursor read; a write refused while
#   read-only; health.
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

step "A Postgres, a Valkey, a MySQL, a MariaDB and a MongoDB"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"db-browser-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","deploy":true}' | json 'd["id"]')
RD=$(api POST "/projects/$P/services" '{"template":"valkey","deploy":true}' | json 'd["id"]')
MY=$(api POST "/projects/$P/services" '{"template":"mysql","deploy":true}' | json 'd["id"]')
MA=$(api POST "/projects/$P/services" '{"template":"mariadb","deploy":true}' | json 'd["id"]')
MO=$(api POST "/projects/$P/services" '{"template":"mongo","deploy":true}' | json 'd["id"]')
for _ in $(seq 1 150); do
  states=$(api GET "/projects/$P/canvas?environment=$ENV" | json '",".join(sorted((s["deployment"] or {}).get("status","") for s in d["services"]))')
  [ "$states" = "active,active,active,active,active" ] && break
  sleep 2
done
expect "all five run" "$states" "active,active,active,active,active"
# MySQL takes a few seconds after its container is up before it accepts connections.
for svc in $MY $MA; do
  for _ in $(seq 1 60); do [ "$(status POST "/services/$svc/database/query?environment=$ENV" "$(q 'select 1')")" = 200 ] && break; sleep 2; done
done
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

for svc in $MY $MA; do
  name=$([ "$svc" = "$MY" ] && echo MySQL || echo MariaDB)
  B="/services/$svc/database"
  step "$name: read-only by default"
  expect "DDL is refused while read-only" "$(status POST "$B/query?$E" "$(q 'create table t (x int)')")" "422"
  grep -q "Allow Writes" "$WORK/body" && ok "and says how to allow it" || fail "message: $(cat "$WORK/body")"
  api POST "$B/query?$E" "$(q "create table customers (id int auto_increment primary key, name text not null, email varchar(200), plan varchar(10) default 'free', avatar blob);
insert into customers (name, email, plan, avatar) values ('Ada', 'ada@example.com', 'pro', x'00ff'), ('Alan', NULL, 'free', NULL), ('NULL', '', 'pro', NULL), ('Grace', 'grace@example.com', 'free', NULL);
create table notes (body text)" w)" >/dev/null
  ok "writes run once allowed"
  expect "rows changed are counted" "$(api POST "$B/query?$E" "$(q "update customers set plan = 'pro' where id = 4" w)" | json 'd["status"]')" "1 row affected"
  expect "the last statement's result" "$(api POST "$B/query?$E" "$(q "select 1; select count(*) as n, 'a;b' as s from customers")" | json '(d["columns"], d["rows"])')" "(['n', 's'], [['4', 'a;b']])"

  step "$name: browse"
  expect "tables, with their keys" "$(api GET "$B/tables?$E" | json '[(t["schema"], t["name"], t["hasPk"]) for t in d]')" "[('app', 'customers', True), ('app', 'notes', False)]"
  FILTER=$(python3 -c "import json,urllib.parse; print(urllib.parse.quote(json.dumps([{'c':'plan','op':'eq','v':'pro'}])))")
  PAGE=$(api GET "$B/rows?$E&table=app.customers&sort=id&desc=true&filters=$FILTER")
  expect "filtered, sorted, counted" "$(echo "$PAGE" | json '(d["total"], d["exact"], [r[0] for r in d["rows"]])')" "(3, True, ['4', '3', '1'])"
  PAGE=$(api GET "$B/rows?$E&table=app.customers&sort=id")
  expect "NULL, '' and the text NULL differ" "$(echo "$PAGE" | json '(d["rows"][1][2], d["rows"][2][2], d["rows"][2][1])')" "(None, '', 'NULL')"
  expect "binary values read as hex, and are not edited" "$(echo "$PAGE" | json '(d["rows"][0][4], [c["generated"] for c in d["columns"] if c["name"]=="avatar"][0])')" "('0x00FF', True)"

  step "$name: staged changes"
  api POST "$B/rows?$E" '{"table":"app.customers","changes":[{"op":"update","key":{"id":"2"},"values":{"name":"Alan T.","email":null}},{"op":"delete","key":{"id":"3"}},{"op":"insert","values":{"name":"Linus"}}]}' >/dev/null
  expect "update, delete and insert applied" "$(api POST "$B/query?$E" "$(q "select group_concat(concat(id, ':', name, ':', coalesce(email, 'NULL')) order by id) as x from customers where id in (2, 3, 5)")" | json 'd["rows"][0][0]')" "2:Alan T.:NULL,5:Linus:NULL"
  expect "an update that changes nothing is still one row" "$(api POST "$B/rows?$E" '{"table":"app.customers","changes":[{"op":"update","key":{"id":"2"},"values":{"name":"Alan T."}}]}' | json 'd["applied"]')" "1"
  expect "a batch with a row that is gone is refused" "$(status POST "$B/rows?$E" '{"table":"app.customers","changes":[{"op":"update","key":{"id":"4"},"values":{"name":"Changed"}},{"op":"delete","key":{"id":"3"}}]}')" "409"
  expect "and nothing of it was saved" "$(api POST "$B/query?$E" "$(q 'select name from customers where id = 4')" | json 'd["rows"][0][0]')" "Grace"
  expect "a table without a key is not edited" "$(status POST "$B/rows?$E" '{"table":"app.notes","changes":[{"op":"delete","key":{"body":"x"}}]}')" "422"

  step "$name: health"
  expect "a version, the table without a key, the largest tables" "$(api GET "$B/health?$E" | json '(bool(d["version"]), any("primary key" in f["title"] for f in d["findings"]), sorted(o["name"] for o in d["objects"]))')" "(True, True, ['customers', 'notes'])"
done

MOB="/services/$MO/database"
mq() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': sys.argv[2] == 'w', 'database': sys.argv[3]}))" "$1" "${2:-r}" "${3:-shop}"; }
step "MongoDB: read-only by default"
expect "a write is refused while read-only" "$(status POST "$MOB/query?$E" "$(mq 'db.orders.insertOne({ n: 1 })')")" "422"
api POST "$MOB/query?$E" "$(mq 'db.orders.insertMany([{ n: 1, status: "paid", total: NumberDecimal("19.90"), at: new Date("2026-12-01") }, { n: 2, status: "open" }, { n: 3 }])' w)" >/dev/null
api POST "$MOB/query?$E" "$(mq 'db.users.insertOne({ name: "Ada" })' w app)" >/dev/null
ok "writes run once allowed"
expect "a cursor is read" "$(api POST "$MOB/query?$E" "$(mq 'db.orders.find({}, { _id: 0, n: 1 }).sort({ n: -1 })')" | json '(d["result"], d["more"])')" "([{'n': 3}, {'n': 2}, {'n': 1}], False)"
expect "an expression that is not one says so" "$(status POST "$MOB/query?$E" "$(mq 'db.orders.find(')")" "422"

step "MongoDB: browse and edit"
expect "collections of every database" "$(api GET "$MOB/tables?$E" | json '[(t["schema"], t["name"], t["estimate"]) for t in d]')" "[('app', 'users', 1), ('shop', 'orders', 3)]"
DOCS=$(api GET "$MOB/documents?$E&table=shop.orders&filter=$(python3 -c "import urllib.parse; print(urllib.parse.quote('{ status: \"paid\" }'))")")
expect "filtered in the shell's notation, typed values kept" "$(echo "$DOCS" | json '(d["total"], d["exact"], d["documents"][0]["total"])')" "(1, True, {'\$numberDecimal': '19.90'})"
ID=$(echo "$DOCS" | json 'json.dumps(d["documents"][0]["_id"])')
BODY=$(python3 -c "import json,sys; i=json.loads(sys.argv[1]); print(json.dumps({'table':'shop.orders','op':'replace','id':sys.argv[1],'document':json.dumps({'n':1,'status':'refunded'})}))" "$ID")
api POST "$MOB/documents?$E" "$BODY" >/dev/null
expect "a document is replaced, its _id kept" "$(api GET "$MOB/document?$E&table=shop.orders&id=$(python3 -c "import urllib.parse,sys; print(urllib.parse.quote(sys.argv[1]))" "$ID")" | json 'd["status"]')" "refunded"
expect "its _id cannot change" "$(status POST "$MOB/documents?$E" "$(python3 -c "import json,sys; print(json.dumps({'table':'shop.orders','op':'replace','id':sys.argv[1],'document':json.dumps({'_id':{'\$oid':'000000000000000000000000'}})}))" "$ID")")" "422"
api POST "$MOB/documents?$E" '{"table":"shop.orders","op":"insert","document":"{\"n\": 4, \"at\": {\"$date\": \"2026-12-10T00:00:00Z\"}}"}' >/dev/null
expect "a document is inserted" "$(api GET "$MOB/documents?$E&table=shop.orders" | json 'd["total"]')" "4"
api POST "$MOB/documents?$E" "{\"table\":\"shop.orders\",\"op\":\"delete\",\"id\":$(python3 -c "import json,sys; print(json.dumps(sys.argv[1]))" "$ID")}" >/dev/null
expect "and one deleted" "$(api GET "$MOB/documents?$E&table=shop.orders" | json 'd["total"]')" "3"
expect "a document that is gone is not deleted twice" "$(status POST "$MOB/documents?$E" "{\"table\":\"shop.orders\",\"op\":\"delete\",\"id\":$(python3 -c "import json,sys; print(json.dumps(sys.argv[1]))" "$ID")}")" "409"
expect "health lists the collections" "$(api GET "$MOB/health?$E" | json '(bool(d["version"]), sorted(o["schema"] + "." + o["name"] for o in d["objects"]))')" "(True, ['app.users', 'shop.orders'])"

printf '\n\033[1;32mDatabase browser test passed.\033[0m\n'
