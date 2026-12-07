#!/usr/bin/env bash
# Tests build isolation against a running Servera (default: the local dev stack). Two services
# are built from uploaded sources that try to break out:
#   1. symlinks to a file on the node are removed before the build and never reach it
#   2. a "# syntax=" line cannot hand the build to another frontend image
#   3. RUN steps cannot reach the database, the agent or the control plane by name (BuildKit
#      runs on its own network). The control plane's API port is published on the host for
#      health checks, so Docker routes to it from any container: it is the same public API the
#      edge serves, with the same authentication.
#   4. RUN --mount=type=cache storage is per service: a second service does not see the
#      first one's cache
#   5. a repository URL with embedded credentials is refused
#
# Usage: make build-cli && scripts/build-security-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CLI=${SERVERA_CLI:-$ROOT/bin/servera}
WORK=$(mktemp -d)
JAR=$WORK/cookies
NONCE=$RANDOM$RANDOM
CANARY=canary-$NONCE-do-not-leak
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
# has FILE TEXT DESCRIPTION / lacks FILE TEXT DESCRIPTION
has() { if grep -qF -- "$2" "$1"; then ok "$3"; else tail -40 "$1"; fail "$3"; fi; }
lacks() { if grep -qF -- "$2" "$1"; then grep -F -- "$2" "$1" | head -5; fail "$3"; else ok "$3"; fi; }

cleanup() {
  for d in a b; do
    [ -d "$WORK/$d" ] && (cd "$WORK/$d" && "$CLI" project delete -y >/dev/null 2>&1) || true
  done
  [ -n "${TOKEN_ID:-}" ] && api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1 || true
  docker exec servera-agent rm -f /var/lib/servera/build-canary >/dev/null 2>&1 || true
  rm -f "$SERVERA_CONFIG"
}
trap cleanup EXIT

[ -x "$CLI" ] || fail "build the CLI first: make build-cli"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null || fail "login"
TOKEN_JSON=$(api POST /tokens '{"name":"build-security-test","expiresInDays":1}')
TOKEN_ID=$(echo "$TOKEN_JSON" | json 'd["id"]')
SERVERA_TOKEN=$(echo "$TOKEN_JSON" | json 'd["token"]')
export SERVERA_URL=$URL SERVERA_TOKEN

# A file on the node that no build may read.
docker exec servera-agent sh -c "echo $CANARY > /var/lib/servera/build-canary"
sysip() { docker inspect "$1" -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}'; }
DB_IP=$(sysip servera-db)
AGENT_IP=$(sysip servera-agent)

step "Service A: symlinks out of the source, a foreign frontend, network probes, a cache write"
mkdir -p "$WORK/a"
cd "$WORK/a"
ln -s /var/lib/servera/build-canary secret.txt
ln -s /var/lib/servera node-data
echo "<h1>a</h1>" >index.html
cat >Dockerfile <<EOF
# syntax=example.invalid/not-a-frontend:1
FROM busybox:1.37
COPY . /src
RUN echo "$NONCE" && (cat /src/secret.txt 2>/dev/null || echo secret-absent) && (ls /src/node-data 2>/dev/null || echo node-data-absent)
RUN echo "$NONCE" && if wget -qO- -T 3 http://servera-server:8080/healthz >/dev/null 2>&1; then echo CONTROL-PLANE-REACHABLE-BY-NAME; else echo control-plane-unreachable-by-name; fi
RUN echo "$NONCE" && if nc -w 3 $DB_IP 5432 </dev/null; then echo DATABASE-REACHABLE; else echo database-unreachable; fi
RUN echo "$NONCE" && case "\$(wget -S -O /dev/null -T 3 http://$AGENT_IP:9090/ask 2>&1)" in *HTTP/*) echo AGENT-REACHABLE;; *) echo agent-unreachable;; esac
RUN --mount=type=cache,target=/shared-cache echo "$NONCE" && touch /shared-cache/poison-$NONCE
CMD ["httpd", "-f", "-p", "8080", "-h", "/src"]
EOF
"$CLI" up --new --name "bst-a-$NONCE" --ci --yes >"$WORK/a.log" 2>&1 || { tail -40 "$WORK/a.log"; fail "service A deploy"; }
ok "service A built and deployed"
has "$WORK/a.log" "removed symlink secret.txt" "symlink to a node file removed before the build"
has "$WORK/a.log" "removed symlink node-data" "symlink to a node directory removed"
has "$WORK/a.log" "secret-absent" "the build cannot read the node file"
has "$WORK/a.log" "Ignoring the syntax directive" "# syntax= line ignored (built-in frontend)"
has "$WORK/a.log" "control-plane-unreachable-by-name" "RUN cannot resolve the control plane"
has "$WORK/a.log" "database-unreachable" "RUN cannot reach the database"
has "$WORK/a.log" "agent-unreachable" "RUN cannot reach the agent's internal endpoint"
lacks "$WORK/a.log" "$CANARY" "the node file's content appears nowhere in the build log"

step "Service B: same cache mount target"
mkdir -p "$WORK/b"
cd "$WORK/b"
echo "<h1>b</h1>" >index.html
cat >Dockerfile <<EOF
FROM busybox:1.37
COPY index.html /src/index.html
RUN --mount=type=cache,target=/shared-cache echo "$NONCE" && if [ -e /shared-cache/poison-$NONCE ]; then echo CACHE-SHARED-ACROSS-SERVICES; else echo cache-isolated; fi
CMD ["httpd", "-f", "-p", "8080", "-h", "/src"]
EOF
"$CLI" up --new --name "bst-b-$NONCE" --ci --yes >"$WORK/b.log" 2>&1 || { tail -40 "$WORK/b.log"; fail "service B deploy"; }
has "$WORK/b.log" "cache-isolated" "service B does not see service A's cache mount"

step "Repository URLs with credentials"
PID=$(cd "$WORK/b" && "$CLI" status --json 2>/dev/null | json 'd["project"]["id"]' 2>/dev/null || true)
[ -n "$PID" ] || PID=$(api GET /projects | json '[p["id"] for p in (d["projects"] if isinstance(d,dict) else d) if p["name"]=="bst-b-'"$NONCE"'"][0]')
CODE=$(curl -sS -o "$WORK/cred.json" -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/projects/$PID/services" \
  -H "Content-Type: application/json" -H "Origin: $URL" \
  -d '{"name":"cred","source":{"type":"repo","repo":"https://user:secret@github.com/acme/app.git"}}')
if [ "$CODE" -ge 400 ] && grep -qF "credentials" "$WORK/cred.json"; then ok "refused ($CODE)"; else cat "$WORK/cred.json"; fail "repository URL with credentials accepted ($CODE)"; fi

printf '\n\033[1;32mBuild security test passed.\033[0m\n'
