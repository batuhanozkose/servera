#!/usr/bin/env bash
# What apps connected to a database go through while Servera redeploys, restarts and rebuilds it
# (scripts/client-matrix/README.md). Long-running clients in Node, Bun, Python, Go and Java, and
# nginx, query Postgres and Redis every 250 ms on the project's private network, by the names apps
# use (postgres.railway.internal, redis.railway.internal), while each event runs.
#
# Events: redeploys, restarts, a Redis image change, a Postgres rebuild, a new database created
# while apps already wait for it (as an import does), and Redis moving to the other node (its
# clients then reach it across the mesh).
#
# A client passes an event when it recovers on its own, without a restart: it answers again within
# RECOVER seconds of the database being ready, and every attempt after that succeeds. Errors while
# the database itself restarts are counted and shown, not failed: in-flight work cannot survive a
# single-instance restart.
#
# Usage: scripts/client-matrix-test.sh            # every event, against the local dev stack
#        SERVERA_URL=https://servera.example.com SERVERA_TOKEN=… DOCKER_HOST=ssh://root@host \
#          EVENTS="redis-restart pg-restart" scripts/client-matrix-test.sh   # a real server
#        EVENTS="redis-redeploy" scripts/client-matrix-test.sh
#        KEEP=1 ...                                # leave the project and clients for a look
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
EVENTS=${EVENTS:-pg-redeploy redis-redeploy pg-restart redis-restart redis-update pg-rebuild new-service redis-move mysql-redeploy mysql-restart mysql-upgrade mariadb-redeploy mariadb-restart mariadb-upgrade}
OBSERVE=${OBSERVE:-45}
RECOVER=${RECOVER:-15}
RUNTIMES="nginx node bun python go java"
HERE=$(cd "$(dirname "$0")" && pwd)
WORK=$(mktemp -d)
JAR=$WORK/cookies
P=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
# With SERVERA_TOKEN, an API token instead of signing in: for a server elsewhere, with
# DOCKER_HOST=ssh://root@host so the clients are built and run there, on its real DNS.
AUTH=()
[ -n "${SERVERA_TOKEN:-}" ] && AUTH=(-H "Authorization: Bearer $SERVERA_TOKEN")
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" ${AUTH[@]+"${AUTH[@]}"} -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
code() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" ${AUTH[@]+"${AUTH[@]}"} -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
now() { python3 -c 'import time; print(int(time.time()*1000))'; }
q() { python3 -c "import json,sys; print(json.dumps({'query': sys.argv[1], 'write': False}))" "$1"; }
answers() { # service id, probe: the database answers through Servera
  if [ "$2" = VERSION ]; then # MySQL and MariaDB: their version comes from the server itself
    [ "$(code GET "/services/$1/database/version?environment=$ENV")" = 200 ]
  else
    [ "$(code POST "/services/$1/database/query?environment=$ENV" "$(q "$2")")" = 200 ]
  fi
}
active() { api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$1'][0]['deployment']['status']" 2>/dev/null || true; }
wait_ready() { # service id, probe query
  for _ in $(seq 1 300); do
    if [ "$(active "$1")" = active ] && answers "$1" "$2"; then return; fi
    sleep 1
  done
  fail "the database did not come back"
}
deploy_and_wait() { # service id → waits for the deployment to finish
  local id st=""
  id=$(api POST "/services/$1/deployments?environment=$ENV" | json 'd["id"]')
  for _ in $(seq 1 300); do
    st=$(api GET "/deployments/$id" | json 'd["deployment"]["status"]')
    case "$st" in active | failed | crashed | cancelled) break ;; esac
    sleep 1
  done
  [ "$st" = active ] || fail "the deployment ended $st"
}

NODE_CTR=""
dk() { if [ -n "$NODE_CTR" ]; then docker exec -i "$NODE_CTR" docker "$@"; else docker "$@"; fi; }
cleanup() {
  if [ "${KEEP:-}" = 1 ]; then
    echo "kept: project $P, containers cm-*"
  else
    for c in $RUNTIMES dns2 late; do dk rm -f "cm-$c" >/dev/null 2>&1 || true; done
    [ -n "$P" ] && api DELETE "/projects/$P" '{"confirmName":"client-matrix","skipFinalBackup":true}' >/dev/null 2>&1 || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

step "Client images"
for rt in $RUNTIMES; do
  docker build -q -t "servera-cm-$rt" "$HERE/client-matrix/$rt" >/dev/null || fail "build $rt"
done
ok "built: $RUNTIMES"

step "A project with Postgres and Redis"
[ -n "${SERVERA_TOKEN:-}" ] || api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
RES=$(api POST /projects '{"name":"client-matrix"}')
P=$(echo "$RES" | json 'd["project"]["id"]')
ENV=$(echo "$RES" | json 'd["environment"]["id"]')
PG=$(api POST "/projects/$P/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
RD=$(api POST "/projects/$P/services" '{"template":"valkey","name":"redis","deploy":true}' | json 'd["id"]')
MY=$(api POST "/projects/$P/services" '{"template":"mysql","name":"mysql","version":"8.4","deploy":true}' | json 'd["id"]')
MA=$(api POST "/projects/$P/services" '{"template":"mariadb","name":"mariadb","version":"11.8","deploy":true}' | json 'd["id"]')
wait_ready "$PG" "select 1"
wait_ready "$RD" "PING"
wait_ready "$MY" VERSION
wait_ready "$MA" VERSION
NET="servera-env-${ENV//-/}"
# The node Postgres runs on: this Docker, or one of the dev stack's other nodes (Docker in
# Docker). The clients run there, beside it; Redis on another node is reached through its proxy.
NODE_CTR=""
where() { # service id → "" for this Docker, else the node container
  [ -n "$(docker ps -q --filter "label=dev.servera.service=$1")" ] && return
  for c in $(docker ps --format '{{.Names}}' | grep -E '^servera-node[0-9]+$' || true); do
    if [ -n "$(docker exec "$c" docker ps -q --filter "label=dev.servera.service=$1")" ]; then echo "$c"; return; fi
  done
  echo "?"
}
NODE_CTR=$(where "$PG")
RD_NODE=$(where "$RD")
[ "$NODE_CTR" != "?" ] && [ "$RD_NODE" != "?" ] || fail "the databases' containers were not found"
[ "$NODE_CTR" = "$RD_NODE" ] || echo "note: Redis runs on ${RD_NODE:-this Docker}, Postgres on ${NODE_CTR:-this Docker}: Redis is reached through its proxy"
dk() { if [ -n "$NODE_CTR" ]; then docker exec -i "$NODE_CTR" docker "$@"; else docker "$@"; fi; }
if [ -n "$NODE_CTR" ]; then
  for rt in $RUNTIMES; do
    if [ "$(docker image inspect -f '{{.Id}}' "servera-cm-$rt")" != "$(dk image inspect -f '{{.Id}}' "servera-cm-$rt" 2>/dev/null || true)" ]; then
      docker save "servera-cm-$rt" | dk load >/dev/null
    fi
  done
fi
envof() { # service id, variable: read from its container, on whichever node runs it
  local node c
  node=$(where "$1")
  dkn() { if [ -n "$node" ]; then docker exec -i "$node" docker "$@"; else docker "$@"; fi; }
  c=$(dkn ps -q --filter "label=dev.servera.service=$1" | head -n 1)
  [ -n "$c" ] || fail "no container for service $1"
  dkn inspect "$c" -f '{{range .Config.Env}}{{println .}}{{end}}' | sed -n "s/^$2=//p"
}
DATABASE_URL="postgresql://postgres:$(envof "$PG" POSTGRES_PASSWORD)@postgres.railway.internal:5432/app"
REDIS_URL="redis://default:$(envof "$RD" REDIS_PASSWORD)@redis.railway.internal:6379"
MYSQL_URL="mysql://root:$(envof "$MY" MYSQL_ROOT_PASSWORD)@mysql.railway.internal:3306/app"
MARIADB_URL="mysql://root:$(envof "$MA" MYSQL_ROOT_PASSWORD)@mariadb.railway.internal:3306/app"
ok "on $NET${NODE_CTR:+ (on $NODE_CTR)}"

step "Clients"
dk run -d --name cm-nginx --network "$NET" -e PG_HOST=postgres.railway.internal -e REDIS_HOST=redis.railway.internal \
  -e MYSQL_HOST=mysql.railway.internal -e MARIADB_HOST=mariadb.railway.internal servera-cm-nginx >/dev/null
for rt in node bun python go java; do
  dk run -d --name "cm-$rt" --network "$NET" -e DATABASE_URL="$DATABASE_URL" -e REDIS_URL="$REDIS_URL" -e NGINX_HOST=cm-nginx \
    -e MYSQL_URL="$MYSQL_URL" -e MARIADB_URL="$MARIADB_URL" \
    -e DNS_NAMES="postgres.railway.internal redis.railway.internal postgres.servera.internal redis.servera.internal mysql.railway.internal mariadb.railway.internal" \
    "servera-cm-$rt" >/dev/null
done
sleep 30
BASELINE=$(now)
sleep 10
collect() { for c in node bun python go java dns2 late; do dk logs "cm-$c" 2>/dev/null; done | grep '^{' || true; }
collect >"$WORK/warm.jsonl"
python3 - "$WORK/warm.jsonl" "$BASELINE" <<'PY' || fail "every client must work before the events"
import json, sys
lines = [json.loads(l) for l in open(sys.argv[1]) if l.startswith("{")]
since = int(sys.argv[2])
clients = sorted({l["c"] for l in lines})
expected = {"node-pg", "node-postgresjs", "node-ioredis", "node-redis", "bun-sql", "bun-postgresjs", "bun-redis",
            "bun-ioredis", "py-psycopg", "py-sqlalchemy", "py-redis", "go-pgxpool", "go-database-sql", "go-redis",
            "nginx-pg", "nginx-redis", "java-hikari", "java-jedis", "dns-postgres", "dns-redis"}
for kind in ("mysql", "mariadb"):
    expected |= {f"node-mysql2-{kind}", f"bun-sql-{kind}", f"py-sqlalchemy-{kind}", f"go-mysql-{kind}", f"nginx-{kind}",
                 f"java-hikari-{kind}", f"dns-{kind}"}
print("clients:", " ".join(clients))
if expected - set(clients):
    print("clients that never ran:", sorted(expected - set(clients)))
    sys.exit(1)
bad = [c for c in clients if any(not l["ok"] for l in lines if l["c"] == c and l["t"] >= since)]
if bad:
    print("failing before any event:", bad)
    sys.exit(1)
PY
ok "every client answers"

# Events: "name start ready end" lines for the report.
: >"$WORK/events"
event() { # name, command…
  local name=$1 start ready
  shift
  step "$name"
  start=$(now)
  "$@"
  ready=$(now)
  sleep "$OBSERVE"
  echo "$name $start $ready $(now)" >>"$WORK/events"
  ok "ready after $(((ready - start) / 1000)) s; observed $OBSERVE s"
}
restart() { # service id, probe
  local dep
  dep=$(api GET "/projects/$P/canvas?environment=$ENV" | json "[s for s in d['services'] if s['service']['id']=='$1'][0]['deployment']['id']")
  api POST "/deployments/$dep/restart" >/dev/null
  sleep 3
  wait_ready "$1" "$2"
}
rebuild() {
  api POST "/services/$PG/database/rebuild?environment=$ENV" '{"image":"postgres:18"}' >/dev/null
  for _ in $(seq 1 300); do
    st=$(api GET "/services/$PG/database/version?environment=$ENV" | json 'd["rebuild"]["status"] + ":" + d["rebuild"]["step"]' 2>/dev/null || true)
    case "$st" in switched:) break ;; failed:*) fail "the rebuild failed" ;; esac
    sleep 2
  done
  wait_ready "$PG" "select 1"
}
redis_update() { # onto the plain image and back to the bundle: two image changes
  local cfg
  cfg=$(api GET "/services/$RD/config?environment=$ENV" | python3 -c "import sys,json; d=json.load(sys.stdin); d['source']['image']='valkey/valkey:9-alpine'; print(json.dumps(d))")
  api PUT "/services/$RD/config?environment=$ENV" "$cfg" >/dev/null
  deploy_and_wait "$RD"
  wait_ready "$RD" "PING"
  api POST "/services/$RD/database/update-image?environment=$ENV" >/dev/null
  deploy_and_wait "$RD"
  wait_ready "$RD" "PING"
}
new_service() { # a second Redis, created while a client already wants it and a watcher resolves its name
  dk run -d --name cm-dns2 --network "$NET" -e ONLY_DNS=1 -e DNS_NAMES="cache2.railway.internal cache2.servera.internal" servera-cm-go >/dev/null
  C2=$(api POST "/projects/$P/services" '{"template":"valkey","name":"cache2","deploy":true}' | json 'd["id"]')
  echo "$(now)" >"$WORK/created"
  local url=""
  for _ in $(seq 1 30); do
    url=$(api GET "/services/$C2/variables?environment=$ENV" | json 'd["resolved"].get("REDIS_URL", "")' 2>/dev/null || true)
    [ -n "$url" ] && break
    sleep 1
  done
  dk run -d --name cm-late --network "$NET" -e PREFIX=late- -e DATABASE_URL="$DATABASE_URL" -e REDIS_URL="$url" servera-cm-bun >/dev/null
  wait_ready "$C2" "PING"
}
node_of() { api GET "/services/$1/deployments?environment=$ENV&limit=1" | json 'd[0]["nodeId"]'; }
move_redis() { # to the other node than its own; the clients stay where they are
  local from to st
  from=$(node_of "$RD")
  to=$(api GET /nodes | json "[n['id'] for n in d if n['id'] != '$from' and n.get('online')][0]" 2>/dev/null || true)
  [ -n "$to" ] || fail "redis-move needs a second node online"
  api PATCH "/nodes/$to" '{"schedulable":true}' >/dev/null
  api POST "/services/$RD/move?environment=$ENV" "{\"nodeId\":\"$to\"}" >/dev/null
  for _ in $(seq 1 300); do
    st=$(api GET "/services/$RD/deployments?environment=$ENV&limit=1" | json 'd[0]["nodeId"] + "|" + d[0]["status"]')
    [ "$st" = "$to|active" ] && break
    sleep 2
  done
  [ "$st" = "$to|active" ] || fail "Redis did not move (last: $st)"
  wait_ready "$RD" "PING"
}
mysql_upgrade() { # service id, version: the in-place upgrade, with its backup first
  api POST "/services/$1/database/update-image?environment=$ENV" "{\"version\":\"$2\"}" >/dev/null
  deploy_and_wait "$1"
  wait_ready "$1" VERSION
  [ "$(api GET "/services/$1/database/version?environment=$ENV" | json 'd["version"].rsplit(".", 1)[0]')" = "$2" ] || fail "not upgraded to $2"
  [ "$(api GET "/services/$1/backups?environment=$ENV" | json '[b["trigger"] for b in d if b["status"] == "succeeded"].count("pre-upgrade")')" -ge 1 ] || fail "no backup before the upgrade"
}
for e in $EVENTS; do
  case "$e" in
    pg-redeploy) event "$e" eval 'deploy_and_wait "$PG"; wait_ready "$PG" "select 1"' ;;
    redis-redeploy) event "$e" eval 'deploy_and_wait "$RD"; wait_ready "$RD" "PING"' ;;
    pg-restart) event "$e" restart "$PG" "select 1" ;;
    redis-restart) event "$e" restart "$RD" "PING" ;;
    redis-update) event "$e" redis_update ;;
    pg-rebuild) event "$e" rebuild ;;
    new-service) event "$e" new_service ;;
    redis-move) event "$e" move_redis ;;
    mysql-redeploy) event "$e" eval 'deploy_and_wait "$MY"; wait_ready "$MY" VERSION' ;;
    mysql-restart) event "$e" restart "$MY" VERSION ;;
    mysql-upgrade) event "$e" mysql_upgrade "$MY" 9.7 ;;
    mariadb-redeploy) event "$e" eval 'deploy_and_wait "$MA"; wait_ready "$MA" VERSION' ;;
    mariadb-restart) event "$e" restart "$MA" VERSION ;;
    mariadb-upgrade) event "$e" mysql_upgrade "$MA" 12.3 ;;
    *) fail "unknown event $e" ;;
  esac
done

step "Report"
collect >"$WORK/all.jsonl"
python3 - "$WORK/all.jsonl" "$WORK/events" "$RECOVER" "$(cat "$WORK/created" 2>/dev/null || echo 0)" <<'PY'
import json, sys
lines = [json.loads(l) for l in open(sys.argv[1]) if l.startswith("{")]
events = [l.split() for l in open(sys.argv[2]) if l.strip()]
recover = int(sys.argv[3]) * 1000
created = int(sys.argv[4])
clients = sorted({l["c"] for l in lines})
by = {c: sorted((l for l in lines if l["c"] == c), key=lambda l: l["t"]) for c in clients}
failed = False
for name, start, ready, end in events:
    start, ready, end = int(start), int(ready), int(end)
    target = name.split("-")[0]  # pg, redis, mysql, mariadb; new-service: redis
    if target not in ("pg", "mysql", "mariadb"):
        target = "redis"
    print(f"\n{name} (ready after {(ready - start) / 1000:.1f} s)")
    print(f"  {'client':<18} {'errors':>6}  {'last error after ready':>22}  verdict")
    for c in clients:
        if name == "new-service":
            # The new database's clients and its name only. The name must resolve from a few
            # seconds after the service is created (the next desired state) and never fail again.
            if not (c.startswith("late-bun-redis") or c.startswith("late-bun-ioredis") or c == "dns-cache2"):
                continue
        elif c.startswith("late-") or c == "dns-cache2":
            continue
        elif target in ("mysql", "mariadb"):
            if not (c.endswith("-" + target) or c == "dns-" + target):
                continue
        elif c.endswith("-mysql") or c.endswith("-mariadb"):
            continue
        elif (target == "pg") != any(k in c for k in ("pg", "sql", "psycopg", "hikari", "postgres")):
            continue
        win = [l for l in by[c] if start <= l["t"] <= end]
        if c == "dns-cache2":
            win = [l for l in win if l["t"] >= created + 5000]
        errs = [l for l in win if not l["ok"]]
        tail = [l for l in win if l["t"] > end - 10_000]
        last_err = max((l["t"] for l in errs), default=None)
        late = last_err is not None and last_err - ready > recover
        broken = not tail or not all(l["ok"] for l in tail)
        verdict = "ok"
        if c.startswith("dns-") and errs:
            verdict = "NAME DID NOT RESOLVE"  # a resolver may keep that failure for up to an hour
        elif broken:
            verdict = "NOT RECOVERED"
        elif late:
            verdict = f"slow (>{recover // 1000} s)"
        if verdict != "ok":
            failed = True
        after = "" if last_err is None else f"{(last_err - ready) / 1000:+.1f} s"
        sample = next((l.get("e") for l in reversed(errs) if l.get("e")), "") or ""
        print(f"  {c:<18} {len(errs):>6}  {after:>22}  {verdict}{'  — ' + sample[:90] if verdict != 'ok' else ''}")
sys.exit(1 if failed else 0)
PY
