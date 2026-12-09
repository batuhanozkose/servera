#!/usr/bin/env bash
# MySQL and MariaDB databases (ADR 0027) end to end against the local dev stack:
#   1. MariaDB 11.8 (whose image has no mysql* tools): backup, restore drill, restore and a new
#      password all work, and the terminal's client is found
#   2. an image of the other family (MySQL) is refused, and so is an older MariaDB: the database
#      keeps running with its data
#   3. Upgrade to MariaDB 12.3 in place: a backup is taken first, the data is converted and kept
#   4. MySQL 8.4 offers 9.7 LTS, upgrades with a backup first, and is refused back to 8.4
#
# Usage: scripts/mysql-image-test.sh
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
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
contains() { case "$2" in *"$3"*) ok "$1" ;; *) fail "$1: '$2' does not say '$3'" ;; esac; }
version() { api GET "/services/$1/database/version?environment=$ENV" | json "$2"; }
# The database's container, wherever it runs (this Docker or the dev stack's second node).
dk_of() {
  if [ -n "$(docker ps -q --filter "label=dev.servera.service=$1")" ]; then echo docker; return; fi
  for c in $(docker ps --format '{{.Names}}' | grep -E '^servera-node[0-9]+$' || true); do
    [ -n "$(docker exec "$c" docker ps -q --filter "label=dev.servera.service=$1")" ] && { echo "docker exec -i $c docker"; return; }
  done
}
sqlq() { # service id, SQL → rows (tab-separated)
  local d
  d=$(dk_of "$1")
  $d exec "$($d ps -q --filter "label=dev.servera.service=$1" | head -n 1)" sh -c \
    'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" "$(command -v mysql || command -v mariadb)" -h 127.0.0.1 -u root "$MYSQL_DATABASE" -N -B -e "$1"' sh "$2"
}
wait_ready() {
  for _ in $(seq 1 150); do
    [ "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" "$URL/api/v1/services/$1/database/version?environment=$ENV")" = 200 ] && return
    sleep 2
  done
  fail "the database did not answer"
}
set_image() {
  local cfg
  cfg=$(api GET "/services/$1/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['source']['image']=sys.argv[1]; print(json.dumps(d))" "$2")
  api PUT "/services/$1/config?environment=$ENV" "$cfg" >/dev/null
}
deploy() { # → "status|detail"
  local id st
  id=$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 300); do
    st=$(api GET "/deployments/$id" | json 'd["deployment"]["status"] + "|" + d["deployment"]["statusDetail"]')
    case "$st" in active\|* | failed\|* | crashed\|*) echo "$st"; return ;; esac
    sleep 2
  done
  echo "timeout|$st"
}
backups() { api GET "/services/$1/backups?environment=$ENV" | json "[b['trigger'] for b in d if b['status'] == 'succeeded']"; }

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"mysql-image-test","skipFinalBackup":true}' >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "MariaDB 11.8, whose image has only mariadb* tools"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"mysql-image-test"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
MA=$(api POST "/projects/$P/services" '{"template":"mariadb","name":"mariadb","version":"11.8","deploy":true}' | json 'd["id"]')
wait_ready "$MA"
expect "it runs MariaDB 11.8" "$(version "$MA" '(d["flavor"], d["version"].rsplit(".", 1)[0], d["upgrades"])')" "('mariadb', '11.8', ['12.3'])"
sqlq "$MA" "create table orders (id int primary key auto_increment, total int); insert into orders (total) values (10),(20),(30)"
B=$(api POST "/services/$MA/backups?environment=$ENV&wait=true")
expect "a backup succeeds" "$(echo "$B" | json 'd["status"]')" "succeeded"
D=$(api POST "/services/$MA/backups/drills?environment=$ENV&wait=true")
expect "the restore drill succeeds" "$(echo "$D" | json 'd["status"]')" "succeeded"
expect "and finds the table" "$(echo "$D" | json 'd["tables"]')" "1"
sqlq "$MA" "delete from orders"
api POST "/backups/$(echo "$B" | json 'd["id"]')/restore" >/dev/null
expect "a restore brings the rows back" "$(sqlq "$MA" "select count(*) from orders")" "3"
api POST "/services/$MA/database/reset-password?environment=$ENV" >/dev/null # it redeploys the database itself
for _ in $(seq 1 120); do
  R=$(api GET "/services/$MA/deployments?environment=$ENV&limit=1" | json 'd[0]["trigger"] + "|" + d[0]["status"]')
  case "$R" in password-rotation\|active | *\|failed) break ;; esac
  sleep 2
done
expect "a new password applies" "$R" "password-rotation|active"
wait_ready "$MA"
expect "and the database answers with it" "$(sqlq "$MA" "select sum(total) from orders")" "60"

step "Images that cannot open the data are refused"
set_image "$MA" "mysql:9.7"
contains "MySQL on MariaDB's data" "$(deploy "$MA")" "neither can open"
set_image "$MA" "mariadb:11.4"
contains "an older MariaDB" "$(deploy "$MA")" "cannot go back"
expect "the database keeps running with its data" "$(sqlq "$MA" "select count(*) from orders")" "3"
set_image "$MA" "mariadb:11.8"

step "Upgraded to MariaDB 12.3 in place"
api POST "/services/$MA/database/update-image?environment=$ENV" '{"version":"12.3"}' >/dev/null
contains "the upgrade goes live" "$(deploy "$MA")" "active|"
wait_ready "$MA"
expect "it runs 12.3" "$(version "$MA" 'd["version"].rsplit(".", 1)[0]')" "12.3"
contains "after a backup" "$(backups "$MA")" "pre-upgrade"
expect "with the data" "$(sqlq "$MA" "select count(*) from orders")" "3"
expect "nothing newer is offered" "$(version "$MA" 'd["upgrades"]')" "[]"

step "MySQL 8.4 upgraded to 9.7 LTS"
MY=$(api POST "/projects/$P/services" '{"template":"mysql","name":"mysql","version":"8.4","deploy":true}' | json 'd["id"]')
wait_ready "$MY"
expect "9.7 is offered" "$(version "$MY" 'd["upgrades"]')" "['9.7']"
sqlq "$MY" "create table t (v varchar(20)); insert into t values ('kept')"
api POST "/services/$MY/database/update-image?environment=$ENV" '{"version":"9.7"}' >/dev/null
contains "the upgrade goes live" "$(deploy "$MY")" "active|"
wait_ready "$MY"
expect "it runs 9.7" "$(version "$MY" 'd["version"].rsplit(".", 1)[0]')" "9.7"
contains "after a backup" "$(backups "$MY")" "pre-upgrade"
expect "with the data" "$(sqlq "$MY" "select v from t")" "kept"
set_image "$MY" "mysql:8.4"
contains "and it cannot go back to 8.4" "$(deploy "$MY")" "cannot go back"
expect "the database keeps running" "$(sqlq "$MY" "select v from t")" "kept"

printf '\n\033[1;32mMySQL and MariaDB versions work.\033[0m\n'
