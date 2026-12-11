#!/usr/bin/env bash
# End-to-end test of the `servera` CLI and its MCP server against a running Servera
# (default: the local dev stack). It uses a throwaway CLI config, so your own login and
# links are not touched.
#
#   1. device login: `servera login --browserless`, approved through the API like the
#      dashboard's /cli-login page does
#   2. init, add an empty service, link it, set a variable, `servera up` a local directory
#      (Dockerfile build), generate a domain and fetch it over HTTP
#   3. variables (list/set/delete), `run`, `ssh` (command, exit code, stdin), logs (build
#      and runtime, filters), api, templates search, domain status, cron list, status,
#      deployment list, scale, restart, redeploy
#   4. a Postgres database: `connect` with SQL on stdin, backups
#   5. the MCP server over stdio: tool list, environment-status, get-logs, exec-command,
#      set-variables, list-variables, search-docs
#   6. down and project deletion
#
# Usage: make build-cli && scripts/cli-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CLI=${SERVERA_CLI:-$ROOT/bin/servera}
WORK=$(mktemp -d)
JAR=$WORK/cookies
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1
unset SERVERA_TOKEN
PROJECT=cli-test-$RANDOM

# The work directory is kept for inspection (it is in the system temp dir); only the
# throwaway config, which holds an API token, is removed.
cleanup() {
  if [ -f "$SERVERA_CONFIG" ] && [ -n "${LINKED:-}" ]; then
    (cd "$WORK/app" && "$CLI" project delete -y >/dev/null 2>&1) || true
  fi
  rm -f "$SERVERA_CONFIG"
}
trap cleanup EXIT

step() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
api() { # method path [json]
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" \
    -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { # description expected actual
  if [[ "$3" != *"$2"* ]]; then fail "$1: expected '$2' in: $3"; fi
  echo "ok: $1"
}
wait_active() { # service
  for _ in $(seq 1 120); do
    st=$("$CLI" status --json | python3 -c "import sys,json; d=json.load(sys.stdin); print(next((s.get('deployment') or {}).get('status','none') for s in d['services'] if s['service']['name']=='$1'))")
    case $st in active) echo "ok: $1 is active"; return ;; failed|crashed) fail "$1 is $st" ;; esac
    sleep 3
  done
  fail "$1 did not become active"
}

replicas() {
  "$CLI" status --json | python3 -c "import sys,json; d=json.load(sys.stdin); print(next(len([r for r in (s.get('replicas') or []) if r['state'] in ('running','healthy')]) for s in d['services'] if s['service']['name']=='web'))"
}
replicas_is() { [ "$(replicas)" = "$1" ]; }
eventually() { # description command... : retries for up to 3 minutes
  local desc=$1
  shift
  for _ in $(seq 1 90); do
    if "$@" >/dev/null 2>&1; then echo "ok: $desc"; return; fi
    sleep 2
  done
  fail "$desc"
}

[ -x "$CLI" ] || fail "build the CLI first: make build-cli"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null

step "Device login"
"$CLI" login "$URL" --browserless >"$WORK/login.out" 2>"$WORK/login.err" &
LOGIN_PID=$!
CODE=""
for _ in $(seq 1 50); do
  CODE=$(grep -oE '[A-Z0-9]{4}-[A-Z0-9]{4}' "$WORK/login.err" | head -1 || true)
  [ -n "$CODE" ] && break
  sleep 0.2
done
[ -n "$CODE" ] || fail "no login code printed: $(cat "$WORK/login.err")"
expect "verify URL printed" "/cli-login" "$(cat "$WORK/login.err")"
if grep -c 'cli-login?code=' "$WORK/login.err" >/dev/null; then fail "the approval link carries the code (it must be typed)"; fi
INFO=$(api GET "/cli/login-info?code=$CODE")
expect "login-info knows the code" "\"userCode\":\"$CODE\"" "$INFO"
expect "login-info shows where the request came from" "\"ip\":\"" "$INFO"
api POST /cli/login/approve "{\"userCode\":\"$CODE\",\"approve\":true}" >/dev/null
wait $LOGIN_PID || fail "login failed: $(cat "$WORK/login.err")"
expect "login succeeded" "Logged in as $EMAIL" "$(cat "$WORK/login.out")"
expect "whoami" "$EMAIL" "$("$CLI" whoami)"
expect "config is private" "600" "$(stat -f %Lp "$SERVERA_CONFIG" 2>/dev/null || stat -c %a "$SERVERA_CONFIG")"

step "Project, service and servera up"
mkdir -p "$WORK/app"
cd "$WORK/app"
cat >Dockerfile <<'DOCKERFILE'
FROM busybox:1.37
COPY index.html /www/index.html
EXPOSE 8080
CMD ["httpd", "-f", "-v", "-p", "8080", "-h", "/www"]
DOCKERFILE
echo "hello from servera up $PROJECT" >index.html
echo '{"deploy":{"preDeployCommand":["echo predeploy-from-railway-json"]}}' >railway.json
mkdir -p node_modules && echo "must not be uploaded" >node_modules/junk.txt
"$CLI" init -n "$PROJECT" >/dev/null
LINKED=1
"$CLI" add -s web >/dev/null
"$CLI" service link web >/dev/null
expect "status shows the linked service" "web" "$("$CLI" status)"
"$CLI" variable set GREETING=hello PORT=8080 --skip-deploys >/dev/null
"$CLI" up --ci -m "first upload" >"$WORK/up.log" 2>&1 || { cat "$WORK/up.log"; fail "servera up"; }
expect "up streamed the build" "Deployed" "$(cat "$WORK/up.log")"
wait_active web
DOMAIN=$("$CLI" domain --json | json 'd["hostname"]')
for _ in $(seq 1 30); do
  BODY=$(curl -s "http://$DOMAIN" || true)
  [[ "$BODY" == *"$PROJECT"* ]] && break
  sleep 1
done
expect "uploaded app answers on $DOMAIN" "hello from servera up $PROJECT" "$BODY"
expect "domain list" "$DOMAIN" "$("$CLI" domain list)"
expect "railway.json settings are applied" "railway.json sets preDeployCommand" "$("$CLI" logs -b -n 200)"
expect "railway.json pre-deploy command ran" "predeploy-from-railway-json" "$("$CLI" logs -b -n 200)"

step "Variables, run and ssh"
expect "variable list --kv" "GREETING=hello" "$("$CLI" variable list --kv)"
expect "variable list --json" '"GREETING": "hello"' "$("$CLI" variables --json)"
expect "run injects variables" "hello" "$("$CLI" run -- sh -c 'echo $GREETING')"
expect "ssh runs a command in the container" "hello" "$("$CLI" ssh -- printenv GREETING)"
expect "ssh: uploads skip node_modules" "absent" "$("$CLI" ssh -- sh -c 'ls /www; test -e /www/node_modules && echo present || echo absent')"
set +e
"$CLI" ssh -- sh -c 'exit 3'
RC=$?
set -e
expect "ssh returns the remote exit code" "3" "$RC"
expect "ssh forwards stdin" "piped-input" "$(echo piped-input | "$CLI" ssh -- cat)"
expect "service files browse" "index.html" "$("$CLI" service files browse /www)"
"$CLI" service files download /www/index.html "$WORK/dl-index.html" 2>/dev/null
expect "service files download (file)" "hello from servera up" "$(cat "$WORK/dl-index.html")"
"$CLI" service files download /www "$WORK/dl-www" 2>/dev/null
expect "service files download (directory)" "hello from servera up" "$(cat "$WORK/dl-www/index.html")"
"$CLI" variable set TEMP=1 --skip-deploys >/dev/null
"$CLI" variable delete TEMP --skip-deploys >/dev/null
if "$CLI" variable list --kv | grep -c '^TEMP=' >/dev/null; then fail "variable delete"; fi
echo "ok: variable set/delete"

step "Logs, deployments, scale, restart, redeploy"
expect "build logs" "COPY" "$("$CLI" logs -b)"
curl -s "http://$DOMAIN" >/dev/null
sleep 2
"$CLI" logs -n 50 >"$WORK/runtime.log"
echo "ok: runtime logs ($(wc -l <"$WORK/runtime.log" | tr -d ' ') lines)"
expect "logs --filter on build logs" "COPY" "$("$CLI" logs -b -n 20 -f copy)"
expect "logs --since" "" "$("$CLI" logs -n 5 -S 10m)"
expect "api GET /me" "$EMAIL" "$("$CLI" api GET /me)"
expect "templates search" "postgres" "$("$CLI" templates search postgres)"
expect "domain status" "attached: true" "$("$CLI" domain status "$DOMAIN")"
expect "cron list" "No cron services" "$("$CLI" cron list)"
RID=$(curl -s -D - -o /dev/null "http://$DOMAIN/" | tr -d '\r' | sed -n 's/^[Xx]-[Rr]equest-[Ii]d: //p')
[ -n "$RID" ] || fail "edge did not return an X-Request-Id header"
echo "ok: edge returns X-Request-Id"
curl -s -o /dev/null "http://$DOMAIN/missing-page"
eventually "http logs record requests" sh -c '"$0" logs --http -n 20 | grep -q "missing-page"' "$CLI"
expect "http logs --status filter" "404" "$("$CLI" logs --http -n 5 --status 4xx)"
expect "http logs --request-id" "$RID" "$("$CLI" logs --http -n 5 --request-id "$RID" --json)"
expect "http metrics" '"requests"' "$("$CLI" api GET "/services/$("$CLI" status --json | json "[s for s in d['services'] if s['service']['name']=='web'][0]['service']['id']")/http-metrics?environment=$("$CLI" status --json | json "d['environment']['id']")")"
expect "deployment list" "first upload" "$("$CLI" deployment list --json)"
"$CLI" scale 2 >/dev/null
eventually "scaled to 2 running replicas" replicas_is 2
"$CLI" restart -y >/dev/null
echo "ok: restart"
"$CLI" variable set GREETING=updated >/dev/null # redeploys
eventually "variable change redeployed" sh -c '"$0" ssh -- printenv GREETING | grep -qx updated' "$CLI"
eventually "redeploy kept 2 replicas" replicas_is 2

step "A template from the CLI"
expect "add -t list names the templates" "uptime-kuma" "$("$CLI" add -t list)"
if "$CLI" add -t no-such-app >/dev/null 2>&1; then fail "an unknown template was accepted"; fi
echo "ok: an unknown template is refused"
expect "add -t creates the template's services" "Uptime Kuma" "$("$CLI" add -t uptime-kuma)"
wait_active "Uptime Kuma"

step "Postgres: connect and backups"
"$CLI" add -d postgres >/dev/null
wait_active PostgreSQL
OUT=$(printf 'select 40 + 2 as answer;\n' | "$CLI" connect PostgreSQL)
expect "connect runs psql with stdin" "42" "$OUT"
printf 'create table drill_check (id int primary key, note text); insert into drill_check select g, md5(g::text) from generate_series(1,250) g;\n' | "$CLI" connect PostgreSQL >/dev/null
expect "backup create" '"status": "succeeded"' "$("$CLI" backup create -s PostgreSQL --json)"
DRILL=$("$CLI" backup drill -s PostgreSQL --json)
expect "restore drill succeeds" '"status": "succeeded"' "$DRILL"
expect "restore drill restored the table" "restored 1 tables" "$DRILL"
expect "restore drill rows" '"rows": 250' "$DRILL"
expect "restore drills list" "manual" "$("$CLI" backup drills -s PostgreSQL)"
if docker ps -a --format '{{.Names}}' | grep -c '^srv-drill-' >/dev/null; then fail "drill container left behind"; fi
echo "ok: drill containers are removed"
expect "backup list" "manual" "$("$CLI" backup list -s PostgreSQL)"
expect "postgres pitr status" "PITR enabled" "$("$CLI" postgres pitr status -s PostgreSQL)"
expect "volume browse" "18" "$("$CLI" volume browse -s PostgreSQL)"
"$CLI" volume files download 18/docker/PG_VERSION "$WORK/PG_VERSION" -s PostgreSQL 2>/dev/null
expect "volume files download" "18" "$(cat "$WORK/PG_VERSION")"
if "$CLI" volume files download ../../etc/passwd "$WORK/passwd" -s PostgreSQL 2>/dev/null; then fail "volume download escaped the volume"; fi
echo "ok: volume paths cannot escape the mount"
# Password rotation: a referencing variable and a literal copy must both follow.
OLD_PW=$("$CLI" variable list -s PostgreSQL --kv | sed -n 's/^POSTGRES_PASSWORD=//p')
"$CLI" variable set -s web 'DB_URL=${{PostgreSQL.DATABASE_URL}}' "LITERAL_PW=x:$OLD_PW" --skip-deploys >/dev/null
SID_PG=$("$CLI" status --json | json "[s for s in d['services'] if s['service']['name']=='PostgreSQL'][0]['service']['id']")
ENV_ID=$("$CLI" status --json | json "d['environment']['id']")
"$CLI" api POST "/services/$SID_PG/database/reset-password?environment=$ENV_ID" >/dev/null
rotation_done() { "$CLI" api GET "/services/$SID_PG/database/password-rotation?environment=$ENV_ID" | grep -c '"status": "succeeded"' >/dev/null; }
eventually "password rotation succeeds" rotation_done
NEW_PW=$("$CLI" variable list -s PostgreSQL --kv | sed -n 's/^POSTGRES_PASSWORD=//p')
[ -n "$NEW_PW" ] && [ "$NEW_PW" != "$OLD_PW" ] || fail "password unchanged"
expect "literal copies are updated" "x:$NEW_PW" "$("$CLI" variable list -s web --kv | grep '^LITERAL_PW=')"
expect "references resolve to the new password" "$NEW_PW" "$("$CLI" variable list -s web --kv | grep '^DB_URL=')"
eventually "database accepts the new password" sh -c 'echo "select 1;" | "$0" connect PostgreSQL | grep -q 1' "$CLI"
WEB_PW() { "$CLI" ssh -s web -- printenv DB_URL 2>/dev/null | grep -c "$NEW_PW" >/dev/null; }
eventually "dependent service redeployed with the new password" WEB_PW
TCP=$("$CLI" tcp-proxy create -s PostgreSQL --json)
TCP_PORT=$(echo "$TCP" | json 'd["publicPort"]')
expect "tcp-proxy list" ":$TCP_PORT" "$("$CLI" tcp-proxy list -s PostgreSQL)"
PUBLIC_URL=$("$CLI" variable list -s PostgreSQL --kv | sed -n 's/^DATABASE_PUBLIC_URL=//p')
expect "DATABASE_PUBLIC_URL uses the proxy" ":$TCP_PORT/" "$PUBLIC_URL"
# Connect from outside the project: on node 1 through the host's published port, on the
# simulated node 2 through its address on the servera-system network.
if [[ "$PUBLIC_URL" == *"@tcp."* ]]; then
  HOST_URL=$(echo "$PUBLIC_URL" | sed -E "s#@[^:/]+:#@host.docker.internal:#") DOCKER_NET=bridge
else
  HOST_URL=$PUBLIC_URL DOCKER_NET=servera-system
fi
for _ in $(seq 1 30); do
  OUT=$(docker run --rm --network "$DOCKER_NET" postgres:18-alpine psql "$HOST_URL" -tAc 'select 6 * 7' 2>&1 || true)
  [[ "$OUT" == *42* ]] && break
  sleep 2
done
expect "psql through the public TCP proxy" "42" "$OUT"
"$CLI" tcp-proxy delete "$TCP_PORT" -s PostgreSQL -y
if "$CLI" variable list -s PostgreSQL --kv | grep -c '^DATABASE_PUBLIC_URL=' >/dev/null; then fail "public URL left behind"; fi
echo "ok: tcp-proxy delete removes the public URL"

step "Config as code"
"$CLI" config pull -f "$WORK/servera.json" >/dev/null
expect "config plan after pull is empty" "No changes" "$("$CLI" config plan -f "$WORK/servera.json")"
python3 - "$WORK/servera.json" <<'EOF'
import json, sys
p = sys.argv[1]; d = json.load(open(p))
d["services"]["web"].setdefault("variables", {})["FROM_IAC"] = "yes"
d["services"]["worker"] = {"config": {"source": {"type": "image", "image": "busybox:1.37"}, "deploy": {"startCommand": "sleep 3600"}}}
json.dump(d, open(p, "w"), indent=2)
EOF
PLAN=$("$CLI" config plan -f "$WORK/servera.json")
expect "config plan shows a new service" "create-service" "$PLAN"
expect "config plan shows variables" "FROM_IAC" "$PLAN"
"$CLI" config apply -f "$WORK/servera.json" -y --no-deploy >/dev/null
expect "config apply created the service" "worker" "$("$CLI" service list)"
expect "config apply set the variable" "FROM_IAC=yes" "$("$CLI" variable list -s web --kv)"
expect "config apply set the start command" "sleep 3600" "$("$CLI" api GET "/services/$("$CLI" status --json | json "[s for s in d['services'] if s['service']['name']=='worker'][0]['service']['id']")/config?environment=$("$CLI" status --json | json "d['environment']['id']")")"
expect "config is idempotent" "No changes" "$("$CLI" config plan -f "$WORK/servera.json")"
python3 -c "import json,sys; p=sys.argv[1]; d=json.load(open(p)); d['services'].pop('worker'); d['services']['web']['variables'].pop('FROM_IAC'); json.dump(d,open(p,'w'))" "$WORK/servera.json"
expect "without --prune nothing is removed" "not in the file (kept" "$("$CLI" config plan -f "$WORK/servera.json")"
expect "--prune removes variables but never services" "remove-variables" "$("$CLI" config plan -f "$WORK/servera.json" --prune)"
# servera.ts: generated from the environment, then hand-written with secret() and a new service.
"$CLI" config init >/dev/null
[ -f servera.ts ] && [ -f servera-env.d.ts ] || fail "config init did not write servera.ts and its types"
expect "servera.ts from init plans no changes" "No changes" "$("$CLI" config plan)"
cat >servera.ts <<EOF
import { defineConfig, service, secret } from "servera/config";
export default defineConfig(({ environment }) => ({
  project: "$PROJECT",
  services: [
    service("ts-worker", {
      source: { image: "busybox:1.37" },
      deploy: { startCommand: "sleep 3600", replicas: environment === "production" ? 1 : 2 },
      variables: { API_KEY: secret("CLI_TEST_SECRET") },
    }),
  ],
}));
EOF
if "$CLI" config plan >/dev/null 2>&1; then fail "secret() without the variable should fail"; fi
export CLI_TEST_SECRET=from-ci
expect "servera.ts plan creates the service" "ts-worker" "$("$CLI" config plan)"
"$CLI" config apply -y --no-deploy >/dev/null
expect "servera.ts apply set the secret from the environment" "API_KEY=from-ci" "$("$CLI" variable list -s ts-worker --kv)"
expect "servera.ts is idempotent" "No changes" "$("$CLI" config plan)"
unset CLI_TEST_SECRET

step "Scoped API tokens"
VIEWER=$("$CLI" token create "viewer for $PROJECT" --project "$PROJECT" --role viewer)
MEMBER=$("$CLI" token create "member for $PROJECT" --project "$PROJECT" --role member --expires-in 1)
as() { local tok=$1; shift; SERVERA_TOKEN=$tok "$CLI" "$@"; }
expect "scoped token sees its project" "$PROJECT" "$(as "$VIEWER" list)"
[ "$(as "$VIEWER" list --json | json 'len(d)')" = 1 ] || fail "scoped token sees other projects"
echo "ok: scoped token sees only its project"
expect "viewer can read status" "web" "$(as "$VIEWER" status)"
if as "$VIEWER" variable list -s web >/dev/null 2>&1; then fail "viewer token read secrets"; fi
if as "$VIEWER" variable set NOPE=1 -s web --skip-deploys 2>/dev/null; then fail "viewer token changed a variable"; fi
echo "ok: viewer token cannot change anything"
as "$MEMBER" variable set SCOPED_OK=1 -s web --skip-deploys >/dev/null
echo "ok: member token can deploy-level changes"
if as "$MEMBER" api POST /projects '{"name":"escape"}' >/dev/null 2>&1; then fail "scoped token created a project"; fi
if as "$MEMBER" token create escalate >/dev/null 2>&1; then fail "scoped token created a token"; fi
if as "$MEMBER" api GET /settings/backup-target >/dev/null 2>&1; then fail "scoped token read installation settings"; fi
if as "$MEMBER" api GET /nodes >/dev/null 2>&1; then fail "scoped token listed the nodes"; fi
if as "$MEMBER" api GET /github/repos >/dev/null 2>&1; then fail "scoped token listed GitHub repositories"; fi
echo "ok: scoped tokens cannot escalate"
if "$CLI" api GET /settings/recovery-key >/dev/null 2>&1; then fail "an API token read the backup recovery key"; fi
echo "ok: the backup recovery key needs a dashboard session"
expect "whoami shows the scope" "Token scope: 1 project(s), role ceiling member" "$(as "$MEMBER" whoami)"
for t in "viewer for $PROJECT" "member for $PROJECT"; do
  ID=$("$CLI" token list --json | json "[x['id'] for x in d if x['name']=='$t'][0]")
  "$CLI" token revoke "$ID" -y >/dev/null
done
if as "$VIEWER" list >/dev/null 2>&1; then fail "revoked token still works"; fi
echo "ok: revoked tokens stop working"

step "Webhooks and monitors"
# A receiver on the system network prints every delivery as one JSON line.
docker rm -f servera-hook-receiver >/dev/null 2>&1 || true
docker run -d --name servera-hook-receiver --network servera-system python:3.13-alpine python -u -c '
import http.server, json
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        print(json.dumps({"headers": dict(self.headers), "body": body}), flush=True)
        self.send_response(204); self.end_headers()
    def log_message(self, *a): pass
http.server.HTTPServer(("", 8080), H).serve_forever()' >/dev/null
HOOK=$("$CLI" webhook add http://servera-hook-receiver:8080/hook --json)
SECRET=$(echo "$HOOK" | json 'd["secret"]')
eventually "webhook test delivery" sh -c '"$0" webhook test | grep -q Delivered' "$CLI"
received() { docker logs servera-hook-receiver 2>/dev/null | grep -c "$1" >/dev/null; }
"$CLI" redeploy -y -s web >/dev/null
eventually "webhook receives deployment.succeeded" received 'deployment.succeeded'
docker logs servera-hook-receiver 2>/dev/null | grep 'deployment.succeeded' | head -1 | python3 -c '
import sys, json, hmac, hashlib
d = json.loads(sys.stdin.readline()); h = {k.lower(): v for k, v in d["headers"].items()}
want = "sha256=" + hmac.new(sys.argv[1].encode(), (h["x-servera-timestamp"] + "." + d["body"]).encode(), hashlib.sha256).hexdigest()
assert hmac.compare_digest(h["x-servera-signature"], want), "bad signature"
ev = json.loads(d["body"]); assert ev["service"]["name"] == "web" and ev["type"] == "deployment.succeeded", ev
print("ok: webhook signature and payload verified")' "$SECRET"
for _ in 1 2 3 4 5; do curl -s -o /dev/null "http://$DOMAIN/"; done
"$CLI" monitor add http_requests --threshold 0 --for 1 -s web --name "traffic check" >/dev/null
expect "monitor list" "traffic check" "$("$CLI" monitor list -s web)"
for _ in $(seq 1 12); do curl -s -o /dev/null "http://$DOMAIN/"; sleep 5; received 'monitor.triggered' && break; done
eventually "monitor triggers and notifies" received 'monitor.triggered'
expect "monitor state is alerting" "alerting" "$("$CLI" monitor list -s web)"
docker rm -f servera-hook-receiver >/dev/null

step "Metrics history"
WEB_ID=$("$CLI" status --json | json "[s for s in d['services'] if s['service']['name']=='web'][0]['service']['id']")
ENV_ID=$("$CLI" status --json | json "d['environment']['id']")
has_points() { [ "$("$CLI" api GET "$1" | json 'len(d["points"])')" -ge 1 ]; }
eventually "service metrics history has samples" has_points "/services/$WEB_ID/metrics?environment=$ENV_ID&since=1h"
NODE_ID=$("$CLI" node list --json | json 'd[0]["id"]')
eventually "node metrics history has samples" has_points "/nodes/$NODE_ID/metrics?since=1h"
expect "node reports host memory in use" "memoryUsed" "$("$CLI" node list --json)"

step "MCP server"
python3 - "$CLI" <<'PY'
import json, subprocess, sys
p = subprocess.Popen([sys.argv[1], "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
n = 0
def call(method, params=None, notify=False):
    global n
    msg = {"jsonrpc": "2.0", "method": method}
    if params is not None: msg["params"] = params
    if not notify:
        n += 1; msg["id"] = n
    p.stdin.write(json.dumps(msg) + "\n"); p.stdin.flush()
    if notify: return None
    while True:
        r = json.loads(p.stdout.readline())
        if r.get("id") == n: return r
def tool(name, **args):
    r = call("tools/call", {"name": name, "arguments": args})["result"]
    text = r["content"][0]["text"]
    if r.get("isError"): raise SystemExit(f"FAIL: {name}: {text}")
    return text
def expect(desc, want, got):
    if want not in got: raise SystemExit(f"FAIL: {desc}: expected {want!r} in {got[:500]!r}")
    print("ok:", desc)
call("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "cli-test", "version": "1"}})
call("notifications/initialized", notify=True)
tools = [t["name"] for t in call("tools/list")["result"]["tools"]]
assert len(tools) >= 50, tools
print(f"ok: {len(tools)} MCP tools")
expect("mcp whoami", "@", tool("whoami"))
expect("mcp environment-status", '"Status": "active"', tool("environment-status"))
expect("mcp describe-service", '"replicas"', tool("describe-service", service="web"))
expect("mcp get-logs build", "COPY", tool("get-logs", service="web", type="build"))
expect("mcp exec-command", "updated", tool("exec-command", service="web", command=["printenv", "GREETING"]))
tool("set-variables", service="web", variables={"FROM_MCP": "yes"}, skipDeploy=True)
expect("mcp list-variables", "FROM_MCP", tool("list-variables", service="web"))
expect("mcp describe-database", "DATABASE_URL", tool("describe-database", service="PostgreSQL"))
expect("mcp get-database-stats", "database_size", tool("get-database-stats", service="PostgreSQL"))
expect("mcp install-database-extension", "installed", tool("install-database-extension", service="PostgreSQL", extension="pg_trgm"))
expect("mcp list-database-extensions", "pg_trgm", tool("list-database-extensions", service="PostgreSQL"))
tool("exec-command", service="PostgreSQL", command=["sh", "-c", 'PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "CREATE TABLE notes (id int, body text)"'])
expect("mcp create-database-index", "created index", tool("create-database-index", service="PostgreSQL", table="notes", columns=["body"]))
expect("mcp list-database-indexes", "notes_body_idx", tool("list-database-indexes", service="PostgreSQL"))
expect("mcp audit-database", "table without primary key", tool("audit-database", service="PostgreSQL"))
expect("mcp drop-database-index", "dropped", tool("drop-database-index", service="PostgreSQL", index="notes_body_idx"))
try:
    tool("create-database-index", service="PostgreSQL", table='notes"; DROP TABLE notes; --', columns=["body"])
    raise SystemExit("FAIL: identifier injection was accepted")
except SystemExit as e:
    if "invalid name" not in str(e): raise
    print("ok: mcp rejects unsafe identifiers")
expect("mcp list-workspaces", "role", tool("list-workspaces"))
expect("mcp search-docs", "guides/backups.md", tool("search-docs", query="backup restore"))
expect("mcp fetch-docs", "# ", tool("fetch-docs", path="guides/backups.md"))
expect("mcp http-requests", '"requests"', tool("http-requests", service="web", since="1h"))
expect("mcp http-response-time", "p95Ms", tool("http-response-time", service="web"))
expect("mcp get-logs http", "GET", tool("get-logs", service="web", type="http", lines=10))
expect("mcp list-webhooks", "servera-hook-receiver", tool("list-webhooks"))
expect("mcp list-monitors", "traffic check", tool("list-monitors", service="web"))
expect("mcp get-service-metrics history", '"history"', tool("get-service-metrics", service="web", since="1h"))
expect("mcp get-service-config", '"deploy"', tool("get-service-config", service="web"))
expect("mcp update-service", '"replicas": 1', tool("update-service", service="web", config={"deploy": {"replicas": 1}}))
p.stdin.close(); p.wait(timeout=10)
PY

step "Down and delete"
"$CLI" down -y -s web >/dev/null
expect "down stopped the service" "removed" "$("$CLI" deployment list --json -s web)"
"$CLI" delete -y >/dev/null
LINKED=
expect "project is gone" "" "$( "$CLI" list | grep "$PROJECT" || true)"
if "$CLI" list | grep -c "$PROJECT" >/dev/null; then fail "project still listed"; fi
# A deleted project releases its domains: a new project can take the same host name (a project
# imported again, a domain moved between projects).
"$CLI" init "$PROJECT-again" >/dev/null
"$CLI" add -s again >/dev/null
"$CLI" domain "$DOMAIN" -s again >/dev/null || fail "the deleted project's domain $DOMAIN is still taken"
echo "ok: a deleted project's domain can be used again"
"$CLI" delete -y >/dev/null

printf '\n\033[1;32mCLI and MCP end-to-end test passed\033[0m\n'
