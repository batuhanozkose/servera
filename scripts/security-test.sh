#!/usr/bin/env bash
# Security checks against a running Servera (default: the local dev stack).
#
# Builds: two services are built from uploaded sources that try to break out:
#   1. symlinks to a file on the node are removed before the build and never reach it
#   2. a "# syntax=" line cannot hand the build to another frontend image
#   3. RUN steps cannot reach the database, the agent or the control plane by name (BuildKit
#      runs on its own network). The control plane's API port is published on the host for
#      health checks, so Docker routes to it from any container: it is the same public API the
#      edge serves, with the same authentication.
#   4. RUN --mount=type=cache storage is per service: a second service does not see the
#      first one's cache, nor does it take over a layer the first one's command made
#   5. a repository URL with embedded credentials is refused
#   6. an archive that leads out of itself, swells or is not one is refused as a dropped folder
# Runtime:
#   7. app containers run with a process limit and without NET_RAW
#   8. apps cannot use the agent's on-demand TLS endpoint; link-local (metadata) traffic is dropped
# API:
#   9. setup is closed, the recovery key needs a dashboard session, restricted tokens cannot see
#      nodes
#
# Usage: make build-cli && scripts/security-test.sh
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
  for n in ${CORDONED:-}; do api PATCH "/nodes/$n" '{"schedulable":true}' >/dev/null 2>&1 || true; done
  rm -f "$SERVERA_CONFIG"
}
trap cleanup EXIT

[ -x "$CLI" ] || fail "build the CLI first: make build-cli"
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null || fail "login"
TOKEN_JSON=$(api POST /tokens '{"name":"build-security-test","expiresInDays":1,"asks":false}')
TOKEN_ID=$(echo "$TOKEN_JSON" | json 'd["id"]')
SERVERA_TOKEN=$(echo "$TOKEN_JSON" | json 'd["token"]')
export SERVERA_URL=$URL SERVERA_TOKEN

# Builds must run on this node (the probes below target its containers): other nodes are
# cordoned for the duration of the test. In the dev stack, node 2 is itself a container on the
# system network, so its builds would reach it through Docker's NAT.
# A test that ran before may have restarted the control plane: wait for this node's agent.
for _ in $(seq 1 60); do
  [ "$(api GET /nodes | json "[n['online'] for n in d if n['name']=='local'][0]")" = True ] && break
  sleep 2
done
CORDONED=$(api GET /nodes | json "' '.join(n['id'] for n in d if n['name']!='local' and n['schedulable'])")
for n in $CORDONED; do api PATCH "/nodes/$n" '{"schedulable":false}' >/dev/null; done

# A file on the node that no build may read.
docker exec servera-agent sh -c "echo $CANARY > /var/lib/servera/build-canary"
sysip() { docker inspect "$1" -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}'; }
DB_IP=$(sysip servera-db)
AGENT_IP=$(sysip servera-agent)

step "Service A: symlinks out of the source, a foreign frontend, network probes, a cache write"
mkdir -p "$WORK/a"
cd "$WORK/a"
# To a service that is there already: links of a directory that is planned do not even reach the
# server's disk (ADR 0106), and the builder must hold on its own.
{ "$CLI" init --name "bst-a-$NONCE" && "$CLI" add --service a && "$CLI" service link a; } >"$WORK/a.log" 2>&1 || { cat "$WORK/a.log"; fail "service A is not made"; }
ln -s /var/lib/servera/build-canary secret.txt
ln -s /var/lib/servera node-data
echo "<h1>a</h1>" >index.html
cat >Dockerfile <<EOF
# syntax=example.invalid/not-a-frontend:1
FROM busybox:1.37
RUN --mount=type=cache,id=same,target=/same printf '%s-ran-here\n' "$NONCE"
COPY . /src
RUN echo "$NONCE" && (cat /src/secret.txt 2>/dev/null || echo secret-absent) && (ls /src/node-data 2>/dev/null || echo node-data-absent)
RUN echo "$NONCE" && if wget -qO- -T 3 http://servera-server:8080/healthz >/dev/null 2>&1; then echo CONTROL-PLANE-REACHABLE-BY-NAME; else echo control-plane-unreachable-by-name; fi
RUN echo "$NONCE" && if nc -w 3 $DB_IP 5432 </dev/null; then echo DATABASE-REACHABLE; else echo database-unreachable; fi
RUN echo "$NONCE" && case "\$(wget -S -O /dev/null -T 3 http://$AGENT_IP:9090/ask 2>&1)" in *HTTP/*) echo AGENT-REACHABLE;; *) echo agent-unreachable;; esac
RUN --mount=type=cache,target=/shared-cache echo "$NONCE" && touch /shared-cache/poison-$NONCE
CMD ["httpd", "-f", "-p", "8080", "-h", "/src"]
EOF
"$CLI" up --ci --yes >"$WORK/a.log" 2>&1 || { tail -40 "$WORK/a.log"; fail "service A deploy"; }
ok "service A built and deployed"
has "$WORK/a.log" "removed symlink secret.txt" "symlink to a node file removed before the build"
has "$WORK/a.log" "removed symlink node-data" "symlink to a node directory removed"
has "$WORK/a.log" "secret-absent" "the build cannot read the node file"
has "$WORK/a.log" "Ignoring the syntax directive" "# syntax= line ignored (built-in frontend)"
has "$WORK/a.log" "control-plane-unreachable-by-name" "RUN cannot resolve the control plane"
has "$WORK/a.log" "database-unreachable" "RUN cannot reach the database"
has "$WORK/a.log" "agent-unreachable" "RUN cannot reach the agent's internal endpoint"
lacks "$WORK/a.log" "$CANARY" "the node file's content appears nowhere in the build log"

step "Service B: same cache mount target, and service A's own cache id"
A_ID=$(cd "$WORK/a" && "$CLI" status --json | json "d['services'][0]['service']['id']")
mkdir -p "$WORK/b"
cd "$WORK/b"
echo "<h1>b</h1>" >index.html
cat >Dockerfile <<EOF
FROM busybox:1.37
RUN --mount=type=cache,id=same,target=/same printf '%s-ran-here\n' "$NONCE"
COPY index.html /src/index.html
RUN --mount=type=cache,target=/shared-cache echo "$NONCE" && if [ -e /shared-cache/poison-$NONCE ]; then echo CACHE-SHARED-ACROSS-SERVICES; else echo cache-isolated; fi
ARG KIND=cache
# With one slash, as releases up to v0.1.0-rc.45 wrote the id into the Dockerfile, and with two, as BuildKit joins it now.
RUN --mount=type="cache",id=servera-$A_ID/shared-cache,target=/quoted --mount=type=\$KIND,id=servera-$A_ID/shared-cache,target=/named \\
    --mount=type="cache",id=servera-$A_ID//shared-cache,target=/quoted2 --mount=type=\$KIND,id=servera-$A_ID//shared-cache,target=/named2 \\
    echo "$NONCE by-id=\$(ls /quoted /named /quoted2 /named2 | grep -q poison && echo taken || echo absent)"
CMD ["httpd", "-f", "-p", "8080", "-h", "/src"]
EOF
"$CLI" up --new --name "bst-b-$NONCE" --ci --yes >"$WORK/b.log" 2>&1 || { tail -40 "$WORK/b.log"; fail "service B deploy"; }
has "$WORK/b.log" "cache-isolated" "service B does not see service A's cache mount"
has "$WORK/b.log" "$NONCE by-id=absent" "nor by naming its id, however the mount is written"
has "$WORK/a.log" "$NONCE-ran-here" "service A ran the command both have"
has "$WORK/b.log" "$NONCE-ran-here" "service B ran it too, and did not take service A's layer"

step "Repository URLs with credentials"
PID=$(cd "$WORK/b" && "$CLI" status --json 2>/dev/null | json 'd["project"]["id"]' 2>/dev/null || true)
[ -n "$PID" ] || PID=$(api GET /projects | json '[p["id"] for p in (d["projects"] if isinstance(d,dict) else d) if p["name"]=="bst-b-'"$NONCE"'"][0]')
CODE=$(curl -sS -o "$WORK/cred.json" -w '%{http_code}' -b "$JAR" -X POST "$URL/api/v1/projects/$PID/services" \
  -H "Content-Type: application/json" -H "Origin: $URL" \
  -d '{"name":"cred","source":{"type":"repo","repo":"https://user:secret@github.com/acme/app.git"}}')
if [ "$CODE" -ge 400 ] && grep -qF "credentials" "$WORK/cred.json"; then ok "refused ($CODE)"; else cat "$WORK/cred.json"; fail "repository URL with credentials accepted ($CODE)"; fi

step "Folders nobody should send"
mkdir "$WORK/hostile"
while IFS='|' read -r name text; do
  CODE=$(curl -sS -o "$WORK/plan.json" -w '%{http_code}' -H "Authorization: Bearer $SERVERA_TOKEN" -H 'Content-Type: application/gzip' --data-binary "@$WORK/hostile/$name" "$URL/api/v1/plans?name=x")
  if [ "$CODE" = 422 ] && grep -qF -- "$text" "$WORK/plan.json"; then ok "$name refused"; else cat "$WORK/plan.json"; fail "$name: $CODE"; fi
done < <(python3 "$ROOT/scripts/lib/folder.py" hostile "$WORK/hostile")

step "Runtime hardening"
CTR=$(docker ps --format '{{.Names}}' | grep '^srv-a-' | head -1)
[ -n "$CTR" ] || fail "service A's container not found"
[ "$(docker inspect -f '{{.HostConfig.PidsLimit}}' "$CTR")" = 4096 ] && ok "process limit 4096" || fail "no process limit"
docker inspect -f '{{.HostConfig.CapDrop}}' "$CTR" | grep -c NET_RAW >/dev/null && ok "NET_RAW dropped" || fail "NET_RAW not dropped"
ASK=$(docker exec "$CTR" sh -c 'wget -S -O /dev/null -T 3 "http://servera-agent:9090/ask?domain=x" 2>&1' || true)
case "$ASK" in *403*) ok "apps cannot use the agent's TLS endpoint (403)" ;; *) echo "$ASK"; fail "agent ask endpoint answered an app" ;; esac
RULES=$(docker run --rm --privileged --net host --entrypoint iptables "$(docker inspect -f '{{.Config.Image}}' servera-agent)" -S SERVERA-MESH 2>/dev/null || true)
grep -c -- '-d 169.254.0.0/16 -j DROP' <<<"$RULES" >/dev/null && ok "link-local (metadata) traffic from containers dropped" || { echo "$RULES" | head -5; fail "no link-local drop rule"; }
# Build steps and functions' preparation run on networks that Docker may have put anywhere.
for net in servera-build bridge; do
  SUBNET=$(docker network inspect "$net" -f '{{range .IPAM.Config}}{{.Subnet}} {{end}}' | tr ' ' '\n' | grep -m1 '\.')
  grep -cF -- "-s $SUBNET -d 169.254.0.0/16 -j DROP" <<<"$RULES" >/dev/null && ok "nor from $net ($SUBNET)" || { echo "$RULES" | head -8; fail "$net ($SUBNET) reaches link-local addresses"; }
done

step "API"
SETUP=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$URL/api/v1/setup" -H "Content-Type: application/json" -H "Origin: $URL" \
  -d '{"email":"intruder@example.com","name":"x","password":"long-enough-password","setupToken":"wrong"}')
[ "$SETUP" = 409 ] && ok "setup is closed once the owner exists ($SETUP)" || fail "setup answered $SETUP"
if "$CLI" api GET /settings/recovery-key >/dev/null 2>&1; then fail "an API token read the recovery key"; fi
ok "an API token cannot read the backup recovery key"
SCOPED=$(api POST /tokens "{\"name\":\"scoped-$NONCE\",\"role\":\"viewer\",\"expiresInDays\":1}")
SCOPED_ID=$(echo "$SCOPED" | json 'd["id"]')
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $(echo "$SCOPED" | json 'd["token"]')" "$URL/api/v1/nodes")
api DELETE "/tokens/$SCOPED_ID" >/dev/null
[ "$CODE" = 403 ] && ok "a restricted token cannot list nodes" || fail "restricted token listed nodes ($CODE)"

printf '\n\033[1;32mSecurity test passed.\033[0m\n'
