#!/usr/bin/env bash
# Copying MySQL and MariaDB data from a connection URL (as the Railway import does), end to end
# against the local dev stack. The sources are Servera databases reached by their private name:
#   1. MySQL 8.4 (Railway's mysql:8) into MySQL 9.7: every database, a name with a space, binary
#      data, a view, a routine, a trigger and an event arrive; the target's own databases are
#      replaced; accounts other than root are reported, not copied; the rows are verified
#   2. the safety backup taken first holds every database of the target, not only MYSQL_DATABASE
#   3. a source that cannot be read (a wrong password) leaves the target as it was
#   4. MariaDB 10.11, which offers no TLS, is refused before anything changes
#   5. MariaDB 11.8 into MariaDB 12.3 copies
#
# Usage: scripts/mysql-import-test.sh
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
# Like api, but prints the body of a refused request instead of failing.
try() { curl -sS -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
dk_of() {
  if [ -n "$(docker ps -q --filter "label=dev.servera.service=$1")" ]; then echo docker; return; fi
  for c in $(docker ps --format '{{.Names}}' | grep -E '^servera-node[0-9]+$' || true); do
    [ -n "$(docker exec "$c" docker ps -q --filter "label=dev.servera.service=$1")" ] && { echo "docker exec -i $c docker"; return; }
  done
}
sql() { # service id, SQL → rows (tab-separated), no default database
  local d
  d=$(dk_of "$1")
  $d exec -i "$($d ps -q --filter "label=dev.servera.service=$1" | head -n 1)" sh -c \
    'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" "$(command -v mysql || command -v mariadb)" -h 127.0.0.1 -u root -N -B -e "$1"' sh "$2"
}
wait_ready() {
  for _ in $(seq 1 150); do
    [ "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" "$URL/api/v1/services/$1/database/version?environment=$ENV")" = 200 ] && return
    sleep 2
  done
  fail "the database did not answer"
}
db() { # template, name, version → service id, running
  local id
  id=$(api POST "/projects/$P/services" "{\"template\":\"$1\",\"name\":\"$2\",\"version\":\"$3\",\"deploy\":true}" | json 'd["id"]')
  wait_ready "$id"
  echo "$id"
}
root_url() { # service id → mysql://root:…@<private name>:3306
  api GET "/services/$1/variables?environment=$ENV" | python3 -c '
import sys, json, urllib.parse
d = json.load(sys.stdin)
r = d["resolved"]
print("mysql://root:%s@%s:3306" % (urllib.parse.quote(r["MYSQL_ROOT_PASSWORD"], safe=""), r["MYSQLHOST"]))'
}
import_from() { try POST "/services/$1/import-data?environment=$ENV" "{\"sourceUrl\":\"$2\"}"; }
schemas() { sql "$1" "SELECT GROUP_CONCAT(schema_name ORDER BY schema_name) FROM information_schema.schemata WHERE schema_name NOT IN ('mysql','sys','information_schema','performance_schema')"; }

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"mysql-import-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "MySQL 8.4 (Railway's mysql:8) into MySQL 9.7"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"mysql-import-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
SRC=$(db mysql mysql-src 8.4)
DST=$(db mysql mysql-dst 9.7)
sql "$SRC" "
CREATE TABLE app.users (id INT PRIMARY KEY AUTO_INCREMENT, name VARCHAR(50), avatar BLOB, visits INT DEFAULT 0);
INSERT INTO app.users (name, avatar) VALUES ('ada', UNHEX('00FF10E2808B7F')), ('linus', NULL), ('grace', REPEAT(UNHEX('C3A7'), 2000));
CREATE TABLE app.audit (user_id INT, at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);
CREATE TRIGGER app.users_audit AFTER INSERT ON app.users FOR EACH ROW INSERT INTO app.audit (user_id) VALUES (NEW.id);
CREATE VIEW app.names AS SELECT name FROM app.users;
CREATE FUNCTION app.greet(n VARCHAR(50)) RETURNS VARCHAR(60) DETERMINISTIC RETURN CONCAT('hello ', n);
CREATE EVENT app.tick ON SCHEDULE EVERY 1 DAY DISABLE DO UPDATE app.users SET visits = visits + 1;
CREATE DATABASE analytics;
CREATE TABLE analytics.events (id BIGINT PRIMARY KEY, kind VARCHAR(20));
SET SESSION cte_max_recursion_depth = 10000;
INSERT INTO analytics.events WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000) SELECT i, 'view' FROM n;
CREATE DATABASE \`my db\`;
CREATE TABLE \`my db\`.\`odd table\` (v VARCHAR(10));
INSERT INTO \`my db\`.\`odd table\` VALUES ('kept');
CREATE USER 'reporter'@'%' IDENTIFIED BY 'reporter-pass';"
sql "$DST" "CREATE TABLE app.stale (v INT); INSERT INTO app.stale VALUES (1); CREATE DATABASE old_stuff; CREATE TABLE old_stuff.t (v INT); INSERT INTO old_stuff.t VALUES (7);"
SRC_URL=$(root_url "$SRC")
OUT=$(import_from "$DST" "$SRC_URL")
expect "every table's rows match" "$(echo "$OUT" | json 'sorted((c["name"], c["source"] == c["target"] and c["source"] >= 0) for c in d["counts"])')" \
  "[('analytics.events', True), ('app.audit', True), ('app.users', True), ('my db.odd table', True)]"
expect "with the counts of the source" "$(echo "$OUT" | json '{c["name"]: c["target"] for c in d["counts"]}["analytics.events"]')" "5000"
contains "accounts other than root are reported" "$(echo "$OUT" | json 'd.get("warnings")')" "reporter@%"
expect "the databases are the source's" "$(schemas "$DST")" "analytics,app,my db"
expect "binary data is byte for byte" "$(sql "$DST" "SELECT SHA2(GROUP_CONCAT(HEX(COALESCE(avatar, '')) ORDER BY id), 256) FROM app.users")" \
  "$(sql "$SRC" "SELECT SHA2(GROUP_CONCAT(HEX(COALESCE(avatar, '')) ORDER BY id), 256) FROM app.users")"
expect "the view works" "$(sql "$DST" "SELECT COUNT(*) FROM app.names")" "3"
expect "the function works" "$(sql "$DST" "SELECT app.greet('servera')")" "hello servera"
expect "the event is there" "$(sql "$DST" "SELECT event_name FROM information_schema.events WHERE event_schema = 'app'")" "tick"
sql "$DST" "INSERT INTO app.users (name) VALUES ('new')"
expect "the trigger fires" "$(sql "$DST" "SELECT COUNT(*) FROM app.audit")" "1"
expect "the account was not created" "$(sql "$DST" "SELECT COUNT(*) FROM mysql.user WHERE user = 'reporter'")" "0"

step "The safety backup holds every database of the target"
B=$(api GET "/services/$DST/backups?environment=$ENV" | json '[b["id"] for b in d if b["trigger"] == "pre-restore" and b["status"] == "succeeded"][0]')
R=$(try POST "/backups/$B/restore")
[ -z "$R" ] || fail "the restore failed: $R"
expect "restoring it brings back old_stuff" "$(sql "$DST" "SELECT v FROM old_stuff.t")" "7"
expect "and app.stale" "$(sql "$DST" "SELECT v FROM app.stale")" "1"

step "A source that cannot be read changes nothing"
BEFORE=$(schemas "$DST")
BAD=$(echo "$SRC_URL" | sed -E 's#root:[^@]*@#root:wrong-password@#')
contains "the copy fails" "$(import_from "$DST" "$BAD")" "Access denied"
expect "the target is as it was" "$(schemas "$DST")" "$BEFORE"
expect "with its data" "$(sql "$DST" "SELECT v FROM old_stuff.t")" "7"

step "MariaDB 10.11, which offers no TLS, is refused"
M10=$(db mariadb maria-old 10.11)
M12=$(db mariadb maria-dst 12.3)
sql "$M10" "CREATE TABLE app.t (v INT); INSERT INTO app.t VALUES (1), (2);"
sql "$M12" "CREATE TABLE app.mine (v INT); INSERT INTO app.mine VALUES (9);"
contains "the copy is refused" "$(import_from "$M12" "$(root_url "$M10")")" "no encrypted connection"
expect "the target is as it was" "$(sql "$M12" "SELECT v FROM app.mine")" "9"

step "MariaDB 11.8 into MariaDB 12.3"
M11=$(db mariadb maria-src 11.8)
sql "$M11" "CREATE TABLE app.orders (id INT PRIMARY KEY, total DECIMAL(10,2)); INSERT INTO app.orders VALUES (1, 9.99), (2, 120.50); CREATE PROCEDURE app.total() SELECT SUM(total) FROM app.orders;"
OUT=$(import_from "$M12" "$(root_url "$M11")")
expect "the rows match" "$(echo "$OUT" | json '[(c["name"], c["source"], c["target"]) for c in d["counts"]]')" "[('app.orders', 2, 2)]"
expect "the procedure works" "$(sql "$M12" "CALL app.total()")" "130.49"
expect "the target's own table is gone" "$(sql "$M12" "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'app' AND table_name = 'mine'")" "0"

printf '\n\033[1;32mMySQL and MariaDB data copies work.\033[0m\n'
