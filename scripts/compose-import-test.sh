#!/usr/bin/env bash
# Importing a Docker Compose file (ADR 0038), with real files, on the dev stack (make dev).
#
#   1. WordPress with MariaDB: a managed MariaDB, WordPress's installer answers on its domain
#      (it connects to the database with the credentials carried over)
#   2. Umami with Postgres 15: Postgres 16 managed, the URL's password a reference, the health path
#      read from the healthcheck, the app answers, and the cards sit where the preview drew them
#   3. What is not carried over: a build without a source, the Docker socket, a host file, a
#      profile left out, a missing required variable refused until it has a value
#   4. Choices: a database kept as a plain container, another opened with a TCP proxy
#   5. Into an existing project whose names are taken: the services get free names, and the
#      variables follow them
#   6. From a GitHub page URL (docker/awesome-compose), fetched as the raw file
#   7. An advanced stack: n8n in queue mode (a main service and two workers of one image, the
#      worker's command run through the image's entrypoint), Postgres, a passwordless Redis reached
#      by a host variable, nginx with two ports and its own command, Mailpit, an internal service,
#      YAML anchors and a profile: everything deploys, n8n and its workers reach Postgres and Redis,
#      nginx and Mailpit answer; an image its registry does not have is flagged in the preview
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
JAR=$(mktemp)
WORK=$(mktemp -d)
# The projects made, one "id|name" per line: project() runs in $(…), a subshell, so it records
# them in a file rather than an array.
CREATED=$WORK/created
cleanup() {
  if [ "${KEEP:-0}" != 1 ] && [ -f "$CREATED" ]; then
    local p
    while IFS= read -r p; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$URL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $URL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done <"$CREATED"
  fi
  rm -rf "$JAR" "$WORK"
}
trap cleanup EXIT

api() {
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" \
    -H "Origin: $URL" ${3:+-d "$3"}
}
status() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
# body <file> [values-json] [choices-json] [extra]: a request for the file
body() {
  local empty='{}'
  python3 -c "
import json,sys
print(json.dumps({'content': open(sys.argv[1]).read(), 'values': json.loads(sys.argv[2]), 'choices': json.loads(sys.argv[3]), **json.loads(sys.argv[4])}))
" "$1" "${2:-$empty}" "${3:-$empty}" "${4:-$empty}"
}
project() { # name → id|env
  local p
  p=$(api POST /projects "{\"name\":\"$1\"}")
  echo "$(echo "$p" | json 'd["project"]["id"]')|$1" >>"$CREATED"
  echo "$p" | json 'd["project"]["id"] + "|" + d["environment"]["id"]'
}
services() { docker exec servera-db psql -U servera -d servera -tAc "$1"; }
wait_all_active() { # project
  local s=""
  for _ in $(seq 1 120); do
    s=$(services "SELECT string_agg(s.name||'='||coalesce((SELECT status FROM deployments d WHERE d.service_id=s.id ORDER BY created_at DESC LIMIT 1),'none'), ' ' ORDER BY s.name) FROM services s WHERE s.project_id='$1' AND s.deleted_at IS NULL")
    echo "$s" | grep -qE "=(building|deploying|queued|pending|starting)" || break
    sleep 3
  done
  echo "$s"
}
domain_of() { services "SELECT hostname FROM domains d JOIN services s ON s.id=d.service_id WHERE s.project_id='$1' AND s.name='$2' LIMIT 1"; }
answers() { # host path code
  local c=""
  for _ in $(seq 1 60); do
    c=$(curl -s -o "$WORK/page" -w '%{http_code}' "http://$1$2" || true)
    [ "$c" = "$3" ] && return 0
    sleep 3
  done
  fail "http://$1$2 answered $c, want $3"
}
var_of() { # service-id env key
  api GET "/services/$1/variables?environment=$2" | json "[v['value'] for v in d['variables'] if v['key']=='$3'][0]"
}
sid() { services "SELECT id FROM services WHERE project_id='$1' AND name='$2' AND deleted_at IS NULL"; }

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null

step "1. WordPress with MariaDB"
cat >"$WORK/wordpress.yml" <<'EOF'
services:
  db:
    image: mariadb:10.11
    command: '--default-authentication-plugin=mysql_native_password'
    volumes: [db_data:/var/lib/mysql]
    restart: always
    environment:
      - MYSQL_ROOT_PASSWORD=somewordpress
      - MYSQL_DATABASE=wordpress
      - MYSQL_USER=wordpress
      - MYSQL_PASSWORD=wordpress
    expose: [3306, 33060]
  wordpress:
    image: wordpress:latest
    volumes: [wp_data:/var/www/html]
    ports: ["80:80"]
    restart: always
    environment:
      - WORDPRESS_DB_HOST=db
      - WORDPRESS_DB_USER=wordpress
      - WORDPRESS_DB_PASSWORD=wordpress
      - WORDPRESS_DB_NAME=wordpress
volumes:
  db_data:
  wp_data:
EOF
P=$(project "compose wp $(date +%H%M%S)"); PID=${P%%|*}; ENV=${P#*|}
PV=$(api POST /compose/preview "$(body "$WORK/wordpress.yml")")
[ "$(echo "$PV" | json '[s["database"] for s in d["plan"]["services"] if s["name"]=="db"][0]')" = mariadb ] || fail "db is not a managed MariaDB"
[ "$(echo "$PV" | json '[s["variables"]["WORDPRESS_DB_USER"] for s in d["plan"]["services"] if s["name"]=="wordpress"][0]')" = wordpress ] ||
  fail "a user named like the password must stay"
api POST "/projects/$PID/compose" "$(body "$WORK/wordpress.yml")" >/dev/null
echo "  $(wait_all_active "$PID")"
answers "$(domain_of "$PID" wordpress)" /wp-admin/install.php 200
grep -q "<title>WordPress" "$WORK/page" || fail "not WordPress's installer: $(head -c 200 "$WORK/page")"
ok "WordPress's installer answers on its domain, connected to the managed MariaDB"

step "2. Umami with Postgres 15"
cat >"$WORK/umami.yml" <<'EOF'
services:
  umami:
    image: ghcr.io/umami-software/umami:postgresql-latest
    ports: ["3000:3000"]
    environment:
      DATABASE_URL: postgresql://umami:umami@db:5432/umami
      DATABASE_TYPE: postgresql
      APP_SECRET: ${APP_SECRET:?generate one}
    depends_on:
      db: {condition: service_healthy}
    restart: always
    healthcheck:
      test: ["CMD-SHELL", "curl http://localhost:3000/api/heartbeat"]
      interval: 5s
  db:
    image: postgres:15-alpine
    environment:
      POSTGRES_DB: umami
      POSTGRES_USER: umami
      POSTGRES_PASSWORD: umami
    volumes: [umami-db-data:/var/lib/postgresql/data]
    restart: always
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}"]
volumes:
  umami-db-data:
EOF
P=$(project "compose umami $(date +%H%M%S)"); PID=${P%%|*}; ENV=${P#*|}
PV=$(api POST /compose/preview "$(body "$WORK/umami.yml")")
echo "$PV" | json 'd["plan"]["variables"][0]["name"] + " " + str(d["plan"]["variables"][0]["required"])' | grep -qx "APP_SECRET True" || fail "APP_SECRET must be asked for"
code=$(status POST "/projects/$PID/compose" "$(body "$WORK/umami.yml")")
[ "$code" = 422 ] && grep -q APP_SECRET "$WORK/body" || fail "an import without APP_SECRET must be refused: $code $(cat "$WORK/body")"
api POST "/projects/$PID/compose" "$(body "$WORK/umami.yml" '{"APP_SECRET":"a-long-random-secret-for-the-test"}')" >/dev/null
DB=$(sid "$PID" db); APP=$(sid "$PID" umami)
[ "$(api GET "/services/$DB/config?environment=$ENV" | json 'd["source"]["image"]')" != "" ] || fail "no image for db"
echo "  db image: $(api GET "/services/$DB/config?environment=$ENV" | json 'd["source"]["image"]')"
[[ "$(api GET "/services/$DB/config?environment=$ENV" | json 'd["source"]["image"]')" == *":16-"* ]] || fail "Postgres 15 should become 16"
[ "$(var_of "$APP" "$ENV" DATABASE_URL)" = 'postgresql://umami:${{db.POSTGRES_PASSWORD}}@db:5432/umami' ] || fail "DATABASE_URL: $(var_of "$APP" "$ENV" DATABASE_URL)"
[ "$(api GET "/services/$APP/config?environment=$ENV" | json 'd["deploy"].get("healthcheckPath")')" = /api/heartbeat ] || fail "the health path"
echo "  $(wait_all_active "$PID")"
answers "$(domain_of "$PID" umami)" /api/heartbeat 200
ok "Umami answers, on Postgres 16 with the file's credentials, checked at /api/heartbeat"
want=$(echo "$PV" | json '",".join(f"{k}={v[0]:.0f}:{v[1]:.0f}" for k,v in sorted(d["positions"].items()))')
got=$(services "SELECT string_agg(name||'='||canvas_x::int||':'||canvas_y::int, ',' ORDER BY name) FROM services WHERE project_id='$PID'")
[ "$want" = "$got" ] || fail "cards are not where the preview drew them: preview $want, canvas $got"
ok "the cards sit where the preview drew them ($got)"

step "3. What is not carried over"
cat >"$WORK/mixed.yml" <<'EOF'
services:
  api:
    build: {context: ./api}
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
    environment: {REDIS_URL: "redis://cache:6379/0"}
  cache:
    image: redis:7-alpine
  admin:
    image: adminer
    profiles: [tools]
EOF
P=$(project "compose mixed $(date +%H%M%S)"); PID=${P%%|*}; ENV=${P#*|}
PV=$(api POST /compose/preview "$(body "$WORK/mixed.yml")")
notes=$(echo "$PV" | json '"|".join(n["what"] for s in d["plan"]["services"] if s["name"]=="api" for n in s.get("notCarried",[]))')
for n in "build: ./api" "the Docker socket" "file ./nginx.conf"; do
  [[ "$notes" == *"$n"* ]] || fail "api should list '$n' as not carried over: $notes"
done
[ "$(echo "$PV" | json 'd["plan"]["skipped"][0]["name"]')" = admin ] || fail "admin is behind a profile"
api POST "/projects/$PID/compose" "$(body "$WORK/mixed.yml")" >/dev/null
API=$(sid "$PID" api); CACHE=$(sid "$PID" cache)
[ "$(api GET "/services/$API/config?environment=$ENV" | json 'd["source"].get("type","")')" = "" ] || fail "a build has no source"
[ "$(services "SELECT count(*) FROM deployments WHERE service_id='$API'")" = 0 ] || fail "a service without a source is not deployed"
[ -z "$(sid "$PID" admin)" ] || fail "admin was imported"
[ "$(var_of "$API" "$ENV" REDIS_URL)" = 'redis://default:${{cache.REDIS_PASSWORD}}@cache:6379/0' ] || fail "REDIS_URL: $(var_of "$API" "$ENV" REDIS_URL)"
[ "$(services "SELECT template FROM services WHERE id='$CACHE'")" = redis ] || fail "cache (redis:7) should be a managed Redis"
ok "a build waits for its repository, the socket and the file are listed, the profile is left out, Redis gets a password"

step "4. Choices: a plain container, and a TCP proxy"
cat >"$WORK/choices.yml" <<'EOF'
services:
  pg:
    image: postgres:17
    environment: {POSTGRES_PASSWORD: choose-me-please}
  mongo:
    image: mongo:7
    environment: {MONGO_INITDB_ROOT_USERNAME: root, MONGO_INITDB_ROOT_PASSWORD: example-pass}
EOF
P=$(project "compose choices $(date +%H%M%S)"); PID=${P%%|*}; ENV=${P#*|}
api POST "/projects/$PID/compose" "$(body "$WORK/choices.yml" '{}' '{"pg":{"managed":false},"mongo":{"public":"tcp"}}')" >/dev/null
PG=$(sid "$PID" pg); MG=$(sid "$PID" mongo)
[ "$(services "SELECT kind||'/'||template FROM services WHERE id='$PG'")" = "app/" ] || fail "pg should stay a plain container"
[ "$(api GET "/services/$PG/config?environment=$ENV" | json 'd["source"]["image"]')" = postgres:17 ] || fail "pg keeps the file's image"
[ "$(services "SELECT count(*) FROM tcp_proxies WHERE service_id='$MG'")" = 1 ] || fail "mongo should have a TCP proxy"
[[ "$(var_of "$MG" "$ENV" MONGO_PUBLIC_URL)" == *"tls=true"* ]] || fail "MONGO_PUBLIC_URL"
[ "$(var_of "$MG" "$ENV" MONGO_INITDB_ROOT_USERNAME)" = root ] || fail "mongo keeps the file's user"
ok "pg runs the file's image as it is; mongo is managed, with a TCP proxy and its public URL"

step "5. Into an existing project whose names are taken"
cat >"$WORK/clash.yml" <<'EOF'
services:
  web:
    image: nginx:alpine
    ports: ["80:80"]
    environment: {UPSTREAM: "http://pg:5432"}
  pg:
    image: postgres:16
    environment: {POSTGRES_PASSWORD: another-password}
EOF
PV=$(api POST /compose/preview "$(body "$WORK/clash.yml" '{}' '{}' "{\"projectId\":\"$PID\"}")")
slug=$(echo "$PV" | json '[s["slug"] for s in d["plan"]["services"] if s["name"]=="pg"][0]')
[ "$slug" = pg-2 ] || fail "pg is taken here: want pg-2, got $slug"
[ "$(echo "$PV" | json '[s["variables"]["UPSTREAM"] for s in d["plan"]["services"] if s["name"]=="web"][0]')" = "http://pg-2:5432" ] || fail "UPSTREAM should follow pg-2"
api POST "/projects/$PID/compose" "$(body "$WORK/clash.yml")" >/dev/null
[ "$(services "SELECT name FROM services WHERE project_id='$PID' AND slug='pg-2'")" = pg-2 ] || fail "the new pg should be named and reached as pg-2"
ok "the new pg is pg-2, by name too, and web's variable names pg-2"

step "6. From a GitHub page URL"
GH=https://github.com/docker/awesome-compose/blob/master/nginx-golang/compose.yaml
code=$(status POST /compose/preview "{\"url\":\"$GH\"}")
[ "$code" = 200 ] || fail "preview from $GH: $code $(head -c 300 "$WORK/body")"
n=$(json 'len(d["plan"]["services"])' <"$WORK/body")
[ "$n" -ge 2 ] && json 'd["content"]' <"$WORK/body" | grep -q services: || fail "the fetched file: $(head -c 300 "$WORK/body")"
ok "fetched the raw file behind the GitHub page: $n services"
code=$(status POST /compose/preview '{"url":"http://example.com/compose.yaml"}')
[ "$code" = 422 ] || fail "a plain http URL must be refused: $code"
ok "only https:// URLs are fetched"

step "7. An advanced stack: n8n in queue mode, nginx, Mailpit"
P=$(project "compose advanced $(date +%H%M%S)"); PID=${P%%|*}; ENV=${P#*|}
ADV=$(dirname "$0")/compose/advanced.yml
PV=$(api POST /compose/preview "$(body "$ADV" '{}' '{}')")
check() { echo "$PV" | json "$1"; }
[ "$(check '",".join(sorted(s["name"] for s in d["plan"]["services"]))')" = "mailpit,n8n,n8n-worker,postgres,proxy,redis,whoami" ] ||
  fail "services: $(check '[s["name"] for s in d["plan"]["services"]]')"
[ "$(check 'd["plan"]["skipped"][0]["name"]')" = prometheus ] || fail "prometheus is behind a profile"
svc() { echo "$PV" | json "[s for s in d['plan']['services'] if s['name']=='$1'][0]$2"; }
[ "$(svc n8n-worker '["startCommand"]')" = "exec tini -- /docker-entrypoint.sh worker" ] || fail "worker start command: $(svc n8n-worker '["startCommand"]')"
[ "$(svc n8n-worker '["replicas"]')" = 2 ] && [ "$(svc n8n-worker '["memoryMB"]')" = 1024 ] || fail "worker replicas and limits"
[ "$(svc n8n '["variables"]["QUEUE_BULL_REDIS_PASSWORD"]')" = '${{redis.REDIS_PASSWORD}}' ] || fail "n8n gets the Redis password beside its host"
[ "$(svc n8n '["variables"]["DB_POSTGRESDB_PASSWORD"]')" = '${{postgres.POSTGRES_PASSWORD}}' ] || fail "n8n's Postgres password is a reference"
[ "$(svc n8n '["healthcheckPath"]')" = /healthz ] || fail "n8n's health path"
[ "$(svc proxy '["port"]')" = 80 ] && [ "$(svc proxy '["public"]')" = domain ] || fail "proxy: port 80 gets the domain"
[ "$(svc proxy '["startCommand"]')" = "exec /docker-entrypoint.sh nginx -g 'daemon off;'" ] || fail "proxy start: $(svc proxy '["startCommand"]')"
[ "$(svc proxy '["healthcheckPath"]')" = / ] || fail "proxy health path"
[ "$(svc mailpit '["port"]')" = 8025 ] || fail "mailpit: the web port, not SMTP"
[ "$(svc whoami '["public"]')" = "" ] || fail "whoami is internal"
[ "$(svc postgres '["database"]') $(svc redis '["database"]')" = "postgres redis" ] || fail "managed postgres and redis"
echo "$PV" | json '"|".join(n["what"] for s in d["plan"]["services"] for n in s.get("notCarried",[]))' | grep -q "directory ./init-data" ||
  fail "the init directory is listed"
ok "the plan: worker command through n8n's entrypoint, Redis password added, health paths, ports, limits, profile"
echo 'services: {storage: {image: "minio/minio:latest"}}' >"$WORK/gone.yml"
gone=$(api POST /compose/preview "$(body "$WORK/gone.yml")" | json '"|".join(n["what"] for n in d["plan"]["services"][0].get("notCarried",[]))')
[[ "$gone" == *"image minio/minio:latest"* ]] || fail "an image its registry lacks should be flagged: $gone"
ok "an image the registry does not have (MinIO left Docker Hub) is flagged before anything is created"
api POST "/projects/$PID/compose" "$(body "$ADV" '{"POSTGRES_PASSWORD":"pg-secret-for-the-test","ENCRYPTION_KEY":"an-encryption-key-for-the-test","PROXY_PASSWORD":"proxy-secret-for-the-test"}')" >/dev/null
echo "  $(wait_all_active "$PID")"
st=$(wait_all_active "$PID")
[[ "$st" != *"failed"* && "$st" != *"crashed"* ]] || fail "a service did not start: $st"
answers "$(domain_of "$PID" n8n)" /healthz 200
answers "$(domain_of "$PID" proxy)" / 200
answers "$(domain_of "$PID" mailpit)" / 200
W=$(sid "$PID" n8n-worker)
# What the worker's containers print, on whichever servers run them.
worker_logs() {
  local n c
  for n in "" servera-node2 servera-node3; do
    for c in $(${n:+docker exec "$n"} docker ps --filter "label=dev.servera.service=$W" --format '{{.Names}}' 2>/dev/null); do
      ${n:+docker exec "$n"} docker logs --tail 50 "$c" 2>&1
    done
  done
}
logs=""
for _ in $(seq 1 40); do
  logs=$(worker_logs)
  echo "$logs" | grep -qi "worker.*ready\|ready.*worker\|Worker started" && break
  sleep 3
done
echo "$logs" | grep -qi "worker.*ready\|ready.*worker\|Worker started" || fail "the n8n worker did not report ready: $(echo "$logs" | tail -5)"
[ "$(services "SELECT count(*) FROM deployments d WHERE d.service_id='$W' AND d.status='active'")" -ge 1 ] || fail "worker not active"
ok "n8n answers, its workers run against Postgres and Redis, nginx and Mailpit answer on their domains"

printf '\n\033[1;32mCompose import test passed.\033[0m\n'
