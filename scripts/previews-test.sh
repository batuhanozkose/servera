#!/usr/bin/env bash
# Pull request previews (ADR 0041) end to end against the local dev stack. GitHub's API is a fake
# (a static file of open pull requests the test rewrites), served beside the control plane, which
# is restarted pointed at it and restarted as before at the end; the code is a public repository
# (railwayapp/railpack, whose tags stand in for branches):
#
#   1. turning previews on gives a same-repository pull request an environment, pr-<n>, whose app
#      follows the pull request's branch, with its own domain, an empty database under a new
#      password, and the app answers there
#   2. a pull request from a fork gets none, nor one aimed at a branch the project does not build
#   3. over the limit, a pull request waits; when one closes, its preview goes and the waiting one
#      gets a preview
#   4. a preview deleted by hand is not made again while its pull request stays open
#   5. turning previews off deletes them
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
COMPOSE=(docker compose -f deploy/dev/compose.yaml --env-file deploy/dev/.env)
cd "$(dirname "$0")/.."
WORK=$(mktemp -d)
JAR=$WORK/cookies
FAKE=servera-fake-github
P=""
NAME="previews-test"
REPO=railwayapp/railpack

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
login() { api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null; }
up() { # the control plane, with the given environment
  env "$@" "${COMPOSE[@]}" up -d servera-server >/dev/null
  for _ in $(seq 1 60); do curl -sf "$URL/api/v1/setup" >/dev/null 2>&1 && break; sleep 1; done
}

cleanup() {
  [ -n "$P" ] && api DELETE "/projects/$P" "{\"confirmName\":\"$NAME\",\"skipFinalBackup\":true}" >/dev/null 2>&1 || true
  docker rm -f "$FAKE" >/dev/null 2>&1 || true
  up SERVERA_GITHUB_API_URL= || true
  rm -rf "$WORK"
}
trap cleanup EXIT

# The fake API: GET /repos/railwayapp/railpack/pulls answers the file the test writes.
mkdir -p "$WORK/gh/repos/$REPO"
pr() { # number head-ref head-sha base-ref head-repo
  printf '{"number":%s,"title":"Change %s","html_url":"https://github.com/%s/pull/%s","user":{"login":"someone"},"head":{"ref":"%s","sha":"%s","repo":{"full_name":"%s"}},"base":{"ref":"%s","repo":{"full_name":"%s","default_branch":"main"}}}' \
    "$1" "$1" "$REPO" "$1" "$2" "$3" "$5" "$4" "$REPO"
}
pulls() { local IFS=,; echo "[$*]" >"$WORK/gh/repos/$REPO/pulls"; }
pulls
docker rm -f "$FAKE" >/dev/null 2>&1 || true
docker run -d --name "$FAKE" --network servera-system -v "$WORK/gh:/srv:ro" python:3.13-alpine \
  python -m http.server 8000 -d /srv >/dev/null
up SERVERA_GITHUB_API_URL="http://$FAKE:8000"
login
# The commit a tag names: an annotated tag's ^{} line, else the tag itself.
tag_commit() { git ls-remote "https://github.com/$REPO" "refs/tags/$1*" | awk -v t="refs/tags/$1" '$2 == t "^{}" { d = $1 } $2 == t { p = $1 } END { print (d != "" ? d : p) }'; }
SHA44=$(tag_commit v0.44.0)
SHA43=$(tag_commit v0.43.0)
[ -n "$SHA44" ] && [ -n "$SHA43" ] || fail "cannot read $REPO's tags"

step "A project: a Flask app from $REPO@v0.45.0 with its Postgres, on a domain"
RES=$(api POST /projects "{\"name\":\"$NAME\"}")
P=$(echo "$RES" | json 'd["project"]["id"]')
PROD=$(echo "$RES" | json 'd["environment"]["id"]')
DB=$(api POST "/projects/$P/services" '{"template":"postgres","deploy":true}' | json 'd["id"]')
WEB=$(api POST "/projects/$P/services" "{\"name\":\"web\",\"source\":{\"type\":\"repo\",\"repo\":\"$REPO\",\"branch\":\"v0.45.0\",\"rootDir\":\"examples/python-flask\"},\"variables\":{\"DATABASE_URL\":\"\${{Postgres.DATABASE_URL}}\"}}" | json 'd["id"]')
api POST "/services/$WEB/domains?environment=$PROD" '{}' >/dev/null
api POST "/services/$WEB/deployments?environment=$PROD" >/dev/null
state() { api GET "/services/$1/deployments?environment=$2&limit=1" | json 'd[0]["status"] if d else "none"'; }
wait_active() { # service env
  local st=""
  for _ in $(seq 1 200); do
    st=$(state "$1" "$2")
    case $st in active) return 0 ;; failed | crashed) fail "deployment is $st: $(api GET "/services/$1/deployments?environment=$2&limit=1" | json 'd[0]["statusDetail"]')" ;; esac
    sleep 3
  done
  fail "deployment is $st"
}
wait_active "$WEB" "$PROD"
wait_active "$DB" "$PROD"
ok "the app runs in production"

step "1. Previews on: a pull request gets its environment"
pulls "$(pr 7 v0.44.0 "$SHA44" v0.45.0 "$REPO")" "$(pr 8 feature 0000000000000000000000000000000000000008 v0.45.0 someone/railpack)" \
  "$(pr 9 other 0000000000000000000000000000000000000009 main "$REPO")"
OUT=$(api PUT "/projects/$P/previews" '{"enabled":true,"limit":1}')
expect "the project builds $REPO" "$(echo "$OUT" | json '",".join(d["repos"])')" "$REPO"
expect "#7 is previewed" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==7][0]')" "active"
ENVS=$(api GET "/projects/$P")
PR7=$(echo "$ENVS" | json '[e["id"] for e in d["environments"] if (e.get("preview") or {}).get("number")==7][0]')
expect "its environment is pr-7, with the pull request's title" "$(echo "$ENVS" | json "[(e['name'], e['preview']['title']) for e in d['environments'] if e['id']=='$PR7'][0]")" "('pr-7', 'Change 7')"
CFG=$(api GET "/services/$WEB/config?environment=$PR7")
expect "the app follows the pull request's branch" "$(echo "$CFG" | json '(d["source"]["branch"], d["source"]["autoDeploy"])')" "('v0.44.0', True)"
PWPROD=$(api GET "/services/$DB/variables?environment=$PROD" | json '[v["value"] for v in d["variables"] if v["key"]=="POSTGRES_PASSWORD"][0]')
PWPR=$(api GET "/services/$DB/variables?environment=$PR7" | json '[v["value"] for v in d["variables"] if v["key"]=="POSTGRES_PASSWORD"][0]')
[ -n "$PWPR" ] && [ "$PWPR" != "$PWPROD" ] && ok "its database has a new password" || fail "the preview's database password is production's"
HOST=$(api GET "/services/$WEB/domains?environment=$PR7" | json 'd[0]["hostname"]')
[[ "$HOST" == web-*-pr-7.* ]] && ok "the app has its own domain: $HOST" || fail "preview domain: $HOST"
wait_active "$DB" "$PR7"
wait_active "$WEB" "$PR7"
COMMIT=$(api GET "/services/$WEB/deployments?environment=$PR7&limit=1" | json 'd[0]["source"]["commit"]')
expect "the preview runs the pull request's commit" "$COMMIT" "$SHA44"
code=000
for _ in $(seq 1 40); do
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "http://$HOST/" || true)
  [ "$code" = 200 ] && break
  sleep 3
done
expect "the preview answers on its domain" "$code" "200"

step "2. Forks and other branches get no preview"
expect "#8, from a fork, is listed as such" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==8][0]')" "fork"
expect "#9, aimed at another branch, is not listed" "$(echo "$OUT" | json 'len([p for p in d["previews"] if p["number"]==9])')" "0"
expect "only pr-7 was made" "$(api GET "/projects/$P" | json 'len([e for e in d["environments"] if e.get("preview")])')" "1"

step "3. The limit, and a pull request closing"
pulls "$(pr 7 v0.44.0 "$SHA44" v0.45.0 "$REPO")" "$(pr 10 v0.43.0 "$SHA43" v0.45.0 "$REPO")"
OUT=$(api POST "/projects/$P/previews/sync")
expect "#10 waits for a slot (limit 1)" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==10][0]')" "waiting"
expect "#8, gone from the list, is forgotten" "$(echo "$OUT" | json 'len([p for p in d["previews"] if p["number"]==8])')" "0"
pulls "$(pr 10 v0.43.0 "$SHA43" v0.45.0 "$REPO")"
OUT=$(api POST "/projects/$P/previews/sync")
expect "#7 closed: its preview is gone" "$(api GET "/projects/$P" | json "len([e for e in d['environments'] if e['id']=='$PR7'])")" "0"
expect "and #10 has its preview" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==10][0]')" "active"
code=200
for _ in $(seq 1 20); do
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "http://$HOST/" || true)
  [ "$code" != 200 ] && break
  sleep 2
done
[ "$code" != 200 ] && ok "pr-7's domain no longer answers ($code)" || fail "pr-7's domain still answers"

step "4. A preview deleted by hand stays deleted"
PR10=$(api GET "/projects/$P" | json '[e["id"] for e in d["environments"] if (e.get("preview") or {}).get("number")==10][0]')
api DELETE "/projects/$P/environments/$PR10" '{"confirmName":"pr-10"}' >/dev/null
OUT=$(api POST "/projects/$P/previews/sync")
expect "#10 is dismissed" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==10][0]')" "dismissed"
expect "and has no environment" "$(api GET "/projects/$P" | json 'len([e for e in d["environments"] if e.get("preview")])')" "0"

step "5. Previews off"
pulls "$(pr 10 v0.43.0 "$SHA43" v0.45.0 "$REPO")" "$(pr 11 v0.44.0 "$SHA44" v0.45.0 "$REPO")"
OUT=$(api POST "/projects/$P/previews/sync")
expect "#11 gets a preview" "$(echo "$OUT" | json '[p["state"] for p in d["previews"] if p["number"]==11][0]')" "active"
OUT=$(api PUT "/projects/$P/previews" '{"enabled":false}')
expect "turning previews off deletes them" "$(echo "$OUT" | json 'len(d["previews"])'),$(api GET "/projects/$P" | json 'len([e for e in d["environments"] if e.get("preview")])')" "0,0"
expect "production is untouched" "$(state "$WEB" "$PROD")" "active"

printf '\n\033[1;32mPreviews test passed.\033[0m\n'
