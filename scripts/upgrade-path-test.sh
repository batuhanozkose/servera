#!/usr/bin/env bash
# Upgrade-path test (ADR 0021) on a fresh Ubuntu 26.04 VM (Lima, macOS):
#
#   1. builds an earlier version from a git ref (default: the last commit) and the current tree,
#      and installs the earlier one with its own installer
#   2. fills it: owner, a project with a variable, an app with a generated domain
#   3. upgrades to the current tree the way that version's users would (its upgrade.sh when it can
#      hand over to the new one, otherwise the new installer), while requesting the app every
#      200 ms: no request may fail unless the upgrade said the edge restarts
#   4. checks the data, the pre-upgrade backup, and that the earlier version still starts on the
#      new schema (expand/contract)
#   5. upgrades again to a version whose upgrade script and edge definition differ: the script must
#      hand over, warn about the edge, and the edge's restart is measured
#   6. upgrades to a broken version that also changes the stack: it must roll back the database,
#      the stack files and the images
#   7. `upgrade.sh --check` reports the installed version as the newest
#
# Needs Lima (brew install lima). Usage: scripts/upgrade-path-test.sh [--from REF] [--keep]
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VM=servera-pathvm
FROM_REF=HEAD
KEEP=0
while [ $# -gt 0 ]; do
  case $1 in
    --from) FROM_REF=$2; shift 2 ;;
    --keep) KEEP=1; shift ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
REG=ghcr.io/tayfunerbilen/servera
V0=v0.0.0-path.0 # the earlier version
V1=v0.0.0-path.1 # the current tree
V2=v0.0.0-path.2 # V1 with a different upgrade script and edge definition
V3=v0.0.0-path.3 # broken
WORK=$(mktemp -d)
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')

step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
vm() { limactl shell --workdir / "$VM" "$@"; }
vmsh() { vm sudo bash -c "$1"; }
check() { # DESC NEEDLE SHELL-COMMAND
  local out
  out=$(vmsh "$3" 2>&1 || true)
  if grep -qF -- "$2" <<<"$out"; then ok "$1"; else fail "$1: expected '$2' in: $(tail -c 400 <<<"$out")"; fi
}

cleanup() {
  if [ "$KEEP" -eq 0 ]; then limactl delete -f "$VM" >/dev/null 2>&1 || true; else echo "VM kept: limactl shell $VM"; fi
  git -C "$ROOT" worktree remove --force "$WORK/from" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT
command -v limactl >/dev/null || fail "install Lima first: brew install lima"

build() { # VERSION SOURCE-DIR
  for t in server agent; do
    docker build -q -f "$2/deploy/docker/Dockerfile" --target "$t" --platform "linux/$ARCH" \
      --build-arg VERSION="$1" -t "$REG-$t:$1" "$2" >/dev/null
  done
}

step "Build $V0 from $FROM_REF and $V1 from the working tree"
git -C "$ROOT" worktree add --detach "$WORK/from" "$FROM_REF" >/dev/null 2>&1
build "$V0" "$WORK/from"
build "$V1" "$ROOT"
# V2: the same programs; an upgrade script and an edge definition that differ from V1's.
mkdir -p "$WORK/v2" "$WORK/v3"
cp "$ROOT/scripts/upgrade.sh" "$WORK/v2/upgrade.sh" && echo "# $V2" >>"$WORK/v2/upgrade.sh"
sed 's|^    container_name: servera-edge$|    container_name: servera-edge\n    labels: { dev.servera.test: "'"$V2"'" }|' \
  "$ROOT/deploy/production/compose.yaml" >"$WORK/v2/compose.yaml"
grep -q "dev.servera.test" "$WORK/v2/compose.yaml" || fail "could not change the edge definition for $V2"
printf 'FROM %s\nLABEL org.opencontainers.image.version=%s\nCOPY upgrade.sh compose.yaml /usr/local/share/servera/\n' "$REG-agent:$V1" "$V2" |
  docker build -q --platform "linux/$ARCH" -t "$REG-agent:$V2" -f - "$WORK/v2" >/dev/null
docker tag "$REG-server:$V1" "$REG-server:$V2"
# V3: a stack change and a control plane that never becomes healthy.
sed "s|$V2|$V3|" "$WORK/v2/compose.yaml" >"$WORK/v3/compose.yaml"
cp "$WORK/v2/upgrade.sh" "$WORK/v3/upgrade.sh"
printf 'FROM %s\nLABEL org.opencontainers.image.version=%s\nCOPY compose.yaml /usr/local/share/servera/\n' "$REG-agent:$V2" "$V3" |
  docker build -q --platform "linux/$ARCH" -t "$REG-agent:$V3" -f - "$WORK/v3" >/dev/null
printf 'FROM alpine:3.22\nLABEL org.opencontainers.image.version=%s\nENTRYPOINT ["sh", "-c", "sleep 2; exit 1"]\n' "$V3" |
  docker build -q --platform "linux/$ARCH" -t "$REG-server:$V3" - >/dev/null
for v in "$V0" "$V1" "$V2" "$V3"; do docker save -o "$WORK/servera-$v.tar" "$REG-server:$v" "$REG-agent:$v"; done
ok "images built"

step "Fresh Ubuntu 26.04 VM with $V0, installed by its own installer"
limactl delete -f "$VM" >/dev/null 2>&1 || true
limactl create --name "$VM" --cpus 4 --memory 6 --disk 40 --mount-none --tty=false template://ubuntu-26.04 >/dev/null 2>&1
limactl start "$VM" >/dev/null 2>&1
limactl copy "$WORK/from/scripts/install.sh" "$VM:/tmp/install-$V0.sh"
limactl copy "$ROOT/scripts/install.sh" "$VM:/tmp/install-$V1.sh"
for v in "$V0" "$V1" "$V2" "$V3"; do limactl copy "$WORK/servera-$v.tar" "$VM:/tmp/servera-$v.tar"; done
vmsh "bash /tmp/install-$V0.sh --version $V0 --images /tmp/servera-$V0.tar --panel-domain servera.test --apps-domain apps.servera.test --tls internal --yes" 2>&1 | tail -3
check "control plane on $V0" "\"$V0\"" "curl -fsS http://127.0.0.1:8080/healthz"

step "Data: owner, project, variable, app"
API="curl -fsSk --resolve servera.test:443:127.0.0.1 -c /tmp/jar -b /tmp/jar -H Content-Type:application/json -H Origin:https://servera.test https://servera.test/api/v1"
OWNER='"email":"owner@example.com","name":"Owner","password":"path-test-password-123"'
TOKEN=$(vmsh "sed -n 's/^SERVERA_SETUP_TOKEN=//p' /opt/servera/.env")
vmsh "$API/setup -d '{$OWNER${TOKEN:+,\"setupToken\":\"$TOKEN\"}}' >/dev/null" || fail "owner setup"
login() { vmsh "$API/auth/login -d '{\"email\":\"owner@example.com\",\"password\":\"path-test-password-123\"}' >/dev/null"; }
PROJECT=$(vmsh "$API/projects -d '{\"name\":\"pathtest\"}'" | python3 -c 'import sys,json; print(json.load(sys.stdin)["project"]["id"])')
ENV=$(vmsh "$API/projects/$PROJECT" | python3 -c 'import sys,json; print(json.load(sys.stdin)["environments"][0]["id"])')
SVC=$(vmsh "$API/projects/$PROJECT/services -d '{\"name\":\"hello\",\"source\":{\"type\":\"image\",\"image\":\"traefik/whoami:v1.10\"},\"deploy\":true}'" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
vmsh "$API/services/$SVC/variables?environment=$ENV -X PATCH -d '{\"set\":{\"PATH_TEST\":\"kept-across-upgrades\"}}' >/dev/null" || fail "set a variable"
HOST=$(vmsh "$API/services/$SVC/domains?environment=$ENV -d '{}'" | python3 -c 'import sys,json; print(json.load(sys.stdin)["hostname"])')
APP="curl -fsSk --max-time 10 --resolve $HOST:443:127.0.0.1 https://$HOST/"
for _ in $(seq 1 60); do grep -q Hostname <<<"$(vmsh "$APP" 2>/dev/null)" && break; sleep 3; done
check "app answers on $HOST" "Hostname" "$APP"

# probe_start/probe_stop request the app every 200 ms during an upgrade and count failures.
probe_start() {
  vmsh "rm -f /tmp/probe.log; nohup bash -c 'while :; do curl -sk -o /dev/null -w \"%{http_code}\n\" --max-time 2 --resolve $HOST:443:127.0.0.1 https://$HOST/ >>/tmp/probe.log; sleep 0.2; done' >/dev/null 2>&1 & echo \$! >/tmp/probe.pid"
}
probe_stop() { # prints "failed total"
  vmsh "kill \$(cat /tmp/probe.pid) 2>/dev/null; sleep 0.3; echo \$(grep -vc '^200\$' /tmp/probe.log) \$(wc -l </tmp/probe.log)"
}
data_kept() {
  login
  check "$1: project kept" "pathtest" "$API/projects/$PROJECT"
  check "$1: variable kept" "kept-across-upgrades" "$API/services/$SVC/variables?environment=$ENV"
  check "$1: domain kept" "$HOST" "$API/services/$SVC/domains?environment=$ENV"
}

step "Upgrade $V0 → $V1 the way $V0's users would"
probe_start
if vmsh "grep -q SERVERA_UPGRADE_HANDOFF /opt/servera/upgrade.sh"; then
  OUT=$(vmsh "docker load -q -i /tmp/servera-$V1.tar >/dev/null && /opt/servera/upgrade.sh --version $V1 --no-pull" 2>&1) || { echo "$OUT"; fail "upgrade to $V1"; }
else
  OUT=$(vmsh "bash /tmp/install-$V1.sh --version $V1 --images /tmp/servera-$V1.tar --yes" 2>&1) || { echo "$OUT"; fail "upgrade to $V1"; }
fi
read -r FAILED TOTAL <<<"$(probe_stop)"
echo "$OUT" | tail -4
check "control plane on $V1" "\"$V1\"" "curl -fsS http://127.0.0.1:8080/healthz"
if grep -q "edge (Caddy)" <<<"$OUT"; then
  ok "the edge restarted (announced): $FAILED of $TOTAL requests failed"
else
  [ "$FAILED" -eq 0 ] && ok "the app answered all $TOTAL requests during the upgrade" || fail "$FAILED of $TOTAL requests failed while the edge did not change"
fi
data_kept "$V1"
check "pre-upgrade backup written" "before-upgrade.dump" "ls /var/lib/servera/upgrade-backups/"
check "the stack definition is $V1's" "same" "cmp /opt/servera/compose.yaml <(docker run --rm --entrypoint cat $REG-agent:$V1 /usr/local/share/servera/compose.yaml) && echo same"

step "$V0 still starts on $V1's schema"
vmsh "set -a; . /opt/servera/.env; set +a; docker run -d --name path-old --network servera-system -p 127.0.0.1:8090:8080 \
  -e SERVERA_DATABASE_URL=postgres://servera:\$SERVERA_DB_PASSWORD@servera-db:5432/servera?sslmode=disable \
  -e SERVERA_SECRET_KEY=\$SERVERA_SECRET_KEY -e SERVERA_BASE_DOMAIN=\$SERVERA_BASE_DOMAIN -e SERVERA_PANEL_DOMAIN=\$SERVERA_PANEL_DOMAIN \
  -e SERVERA_STORAGE_ADMIN_TOKEN=\$SERVERA_STORAGE_ADMIN_TOKEN -e SERVERA_TLS_MODE=internal $REG-server:$V0 >/dev/null"
for _ in $(seq 1 20); do vmsh "curl -fsS http://127.0.0.1:8090/healthz" >/dev/null 2>&1 && break; sleep 1; done
check "$V0 healthy on the new schema" "\"$V0\"" "curl -fsS http://127.0.0.1:8090/healthz"
OLDAPI="curl -fsS -c /tmp/oldjar -b /tmp/oldjar -H Content-Type:application/json -H Origin:http://127.0.0.1:8090 http://127.0.0.1:8090/api/v1"
vmsh "$OLDAPI/auth/login -d '{\"email\":\"owner@example.com\",\"password\":\"path-test-password-123\"}' >/dev/null" || fail "$V0 cannot sign in on the new schema"
check "$V0 reads the project and its variables" "kept-across-upgrades" "$OLDAPI/services/$SVC/variables?environment=$ENV"
vmsh "docker rm -f path-old >/dev/null"

step "Upgrade $V1 → $V2: a new upgrade script and a new edge"
vmsh "docker load -q -i /tmp/servera-$V2.tar >/dev/null"
probe_start
OUT=$(vmsh "/opt/servera/upgrade.sh --version $V2 --no-pull" 2>&1) || { echo "$OUT"; fail "upgrade to $V2"; }
read -r FAILED TOTAL <<<"$(probe_stop)"
echo "$OUT" | tail -5
grep -q "Handing over" <<<"$OUT" && ok "handed over to $V2's upgrade script" || fail "no hand-over to the new upgrade script"
grep -q "edge (Caddy)" <<<"$OUT" && ok "the edge restart was announced" || fail "the edge changed without a warning"
check "the edge runs $V2's definition" "$V2" "docker inspect -f '{{index .Config.Labels \"dev.servera.test\"}}' servera-edge"
check "upgrade.sh is $V2's" "# $V2" "tail -1 /opt/servera/upgrade.sh"
ok "edge restart: $FAILED of $TOTAL requests failed (≈ $((FAILED * 200)) ms)"
[ "$FAILED" -le 15 ] || fail "the edge restart took more than about 3 seconds"
check "app answers after the edge restart" "Hostname" "$APP"

step "Upgrade $V2 → $V3, which never becomes healthy"
vmsh "docker load -q -i /tmp/servera-$V3.tar >/dev/null"
set +e
OUT=$(vmsh "/opt/servera/upgrade.sh --version $V3 --no-pull --timeout 45" 2>&1)
RC=$?
set -e
echo "$OUT" | tail -4
[ $RC -ne 0 ] && grep -q "rolled back" <<<"$OUT" && ok "the upgrade failed and rolled back" || fail "no rollback: $OUT"
check "control plane back on $V2's images" "$REG-server:$V2" "grep SERVERA_SERVER_IMAGE /opt/servera/.env"
check "stack files restored" "$V2" "grep dev.servera.test /opt/servera/compose.yaml"
check "the edge runs $V2's definition again" "$V2" "docker inspect -f '{{index .Config.Labels \"dev.servera.test\"}}' servera-edge"
check "control plane healthy" "\"status\":\"ok\"" "curl -fsS http://127.0.0.1:8080/healthz"
check "app answers" "Hostname" "$APP"
data_kept "after the rollback"

step "upgrade.sh --check"
vmsh "docker tag $REG-agent:$V2 $REG-agent:latest"
check "--check reports the newest version and changes nothing" "up to date" "/opt/servera/upgrade.sh --check --no-pull"

printf '\n\033[1;32mUpgrade-path test passed (from %s).\033[0m\n' "$FROM_REF"
