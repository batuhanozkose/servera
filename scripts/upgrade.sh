#!/usr/bin/env bash
# Upgrade (or downgrade) a Servera installation to other images, safely:
#
#   1. checks the new images exist (pulling them if needed)
#   2. backs up the control-plane database (pg_dump, verified) and records the current images
#   3. switches the images in .env and restarts the stack (running apps keep serving)
#   4. waits until the control plane is healthy and reports the expected version, and the
#      agent has reconnected
#   5. if that does not happen in time, rolls back: restores the database from the backup
#      (schema migrations are forward-only, so old images need the old schema) and the
#      previous images, and waits until they are healthy again
#
# Installed as /opt/servera/upgrade.sh; the installer calls it for upgrades.
#
#   sudo /opt/servera/upgrade.sh --version v0.4.0
#   sudo /opt/servera/upgrade.sh --server-image ghcr.io/…/servera-server:v0.4.0 --agent-image …
#
# Flags:
#   --version V          use ghcr.io/<owner>/servera-{server,agent}:V (see --registry)
#   --registry PREFIX    image prefix (default ghcr.io/tayfunerbilen/servera)
#   --server-image IMG   control-plane image (overrides --version)
#   --agent-image IMG    agent image (overrides --version)
#   --dir DIR            installation directory (default /opt/servera)
#   --compose-file F     compose file (default DIR/compose.yaml)
#   --env-file F         env file holding SERVERA_*_IMAGE (default DIR/.env)
#   --backup-dir DIR     where pre-upgrade database dumps go (default /var/lib/servera/upgrade-backups)
#   --health-url URL     control-plane health URL (default http://127.0.0.1:8080/healthz)
#   --timeout SECONDS    how long to wait for health (default 180)
#   --no-pull            the images are already present locally
#   --agent-only         nodes without a control plane: switch the agent image only
set -euo pipefail

DIR=/opt/servera
COMPOSE_FILE=""
ENV_FILE=""
BACKUP_DIR=/var/lib/servera/upgrade-backups
HEALTH_URL=http://127.0.0.1:8080/healthz
TIMEOUT=180
REGISTRY=ghcr.io/tayfunerbilen/servera
VERSION=""
NEW_SERVER=""
NEW_AGENT=""
PULL=1
AGENT_ONLY=0

log()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --version)      VERSION=$2; shift 2 ;;
    --registry)     REGISTRY=$2; shift 2 ;;
    --server-image) NEW_SERVER=$2; shift 2 ;;
    --agent-image)  NEW_AGENT=$2; shift 2 ;;
    --dir)          DIR=$2; shift 2 ;;
    --compose-file) COMPOSE_FILE=$2; shift 2 ;;
    --env-file)     ENV_FILE=$2; shift 2 ;;
    --backup-dir)   BACKUP_DIR=$2; shift 2 ;;
    --health-url)   HEALTH_URL=$2; shift 2 ;;
    --timeout)      TIMEOUT=$2; shift 2 ;;
    --no-pull)      PULL=0; shift ;;
    --agent-only)   AGENT_ONLY=1; shift ;;
    -h|--help)      sed -n '2,33p' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done
COMPOSE_FILE=${COMPOSE_FILE:-$DIR/compose.yaml}
ENV_FILE=${ENV_FILE:-$DIR/.env}
[ -f "$COMPOSE_FILE" ] || die "no compose file at $COMPOSE_FILE"
[ -f "$ENV_FILE" ] || die "no env file at $ENV_FILE"
if [ -n "$VERSION" ]; then
  NEW_SERVER=${NEW_SERVER:-$REGISTRY-server:$VERSION}
  NEW_AGENT=${NEW_AGENT:-$REGISTRY-agent:$VERSION}
fi
[ -n "$NEW_AGENT" ] || die "pass --version or --agent-image"
[ "$AGENT_ONLY" -eq 1 ] || [ -n "$NEW_SERVER" ] || die "pass --version or --server-image"

compose() { docker compose --project-directory "$DIR" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"; }
# up runs `compose up -d` quietly and shows compose's output only when it fails.
up() {
  local out
  if ! out=$(compose up -d "$@" 2>&1); then
    printf '%s\n' "$out" >&2
    return 1
  fi
}
env_get() { sed -n "s/^$1=//p" "$ENV_FILE" | tail -1; }
env_set() { # key value
  if grep -q "^$1=" "$ENV_FILE"; then
    local tmp
    tmp=$(mktemp "$ENV_FILE.XXXX")
    awk -v k="$1" -v v="$2" 'BEGIN{FS=OFS="="} $1==k {print k"="v; next} {print}' "$ENV_FILE" >"$tmp"
    chmod --reference="$ENV_FILE" "$tmp" 2>/dev/null || chmod 600 "$tmp"
    mv "$tmp" "$ENV_FILE"
  else
    echo "$1=$2" >>"$ENV_FILE"
  fi
}
image_version() { docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$1" 2>/dev/null || true; }

OLD_SERVER=$(env_get SERVERA_SERVER_IMAGE)
OLD_AGENT=$(env_get SERVERA_AGENT_IMAGE)

# ---- 1. images ---------------------------------------------------------------------------------

for img in $NEW_SERVER $NEW_AGENT; do
  if [ "$PULL" -eq 1 ]; then
    log "Pulling $img"
    docker pull -q "$img" >/dev/null || die "cannot pull $img (for a private registry: docker login ghcr.io)"
  else
    docker image inspect "$img" >/dev/null 2>&1 || die "image $img is not present"
  fi
done

agent_connected_since() { # RFC 3339 time
  docker logs --since "$1" servera-agent 2>&1 | grep -c '"connected to control plane"' >/dev/null
}
wait_healthy() { # expected-version-or-empty since
  local deadline=$((SECONDS + TIMEOUT)) body
  while [ $SECONDS -lt $deadline ]; do
    if [ "$AGENT_ONLY" -eq 0 ]; then
      body=$(curl -fsS "$HEALTH_URL" 2>/dev/null || true)
      # Compare versions without a leading "v" (v1.2.3 and 1.2.3 are the same release).
      if [ -n "$body" ] && { [ -z "$1" ] || grep -qE "\"version\":\"v?$(sed 's/[.]/\\./g' <<<"${1#v}")\"" <<<"$body"; } && agent_connected_since "$2"; then
        return 0
      fi
    elif agent_connected_since "$2"; then
      return 0
    fi
    sleep 3
  done
  return 1
}

# Nothing to do when the running containers already use exactly these images (for example the
# installer run again with the same version): restarting nothing means no agent reconnect to
# wait for, and rolling back would only restore a needless backup.
running_image() { docker inspect -f '{{.Image}}' "$1" 2>/dev/null || true; }
image_id() { docker image inspect -f '{{.Id}}' "$1" 2>/dev/null || echo "none:$1"; }
if [ "$(running_image servera-agent)" = "$(image_id "$NEW_AGENT")" ] &&
  { [ "$AGENT_ONLY" -eq 1 ] || [ "$(running_image servera-server)" = "$(image_id "$NEW_SERVER")" ]; }; then
  [ "$AGENT_ONLY" -eq 1 ] || env_set SERVERA_SERVER_IMAGE "$NEW_SERVER"
  env_set SERVERA_AGENT_IMAGE "$NEW_AGENT"
  up --remove-orphans
  log "Already running these images; nothing to upgrade"
  exit 0
fi

# ---- agent-only (worker nodes) ------------------------------------------------------------------

if [ "$AGENT_ONLY" -eq 1 ]; then
  since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  env_set SERVERA_AGENT_IMAGE "$NEW_AGENT"
  up servera-agent
  if wait_healthy "" "$since"; then
    log "Agent upgraded to $NEW_AGENT"
    exit 0
  fi
  warn "the agent did not reconnect; rolling back to $OLD_AGENT"
  env_set SERVERA_AGENT_IMAGE "$OLD_AGENT"
  up servera-agent
  die "upgrade failed and was rolled back"
fi

# ---- 2. backup -----------------------------------------------------------------------------------

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"
STAMP=$(date -u +%Y%m%dT%H%M%SZ)
DUMP="$BACKUP_DIR/$STAMP-before-upgrade.dump"
log "Backing up the control-plane database to $DUMP"
docker exec servera-db pg_dump -U servera -d servera -Fc >"$DUMP.partial" || die "database backup failed; nothing was changed"
[ -s "$DUMP.partial" ] || die "database backup is empty; nothing was changed"
docker exec -i servera-db pg_restore --list >/dev/null <"$DUMP.partial" || die "database backup is not readable; nothing was changed"
mv "$DUMP.partial" "$DUMP"
printf 'server=%s\nagent=%s\ndump=%s\n' "$OLD_SERVER" "$OLD_AGENT" "$DUMP" >"$BACKUP_DIR/$STAMP-state"
# keep the last 10 pre-upgrade backups
ls -1t "$BACKUP_DIR"/*-before-upgrade.dump 2>/dev/null | tail -n +11 | while read -r f; do rm -f "$f" "${f%-before-upgrade.dump}-state"; done

# ---- 3. switch -----------------------------------------------------------------------------------

EXPECTED=$(image_version "$NEW_SERVER")
since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
log "Switching to $NEW_SERVER${EXPECTED:+ ($EXPECTED)}"
env_set SERVERA_SERVER_IMAGE "$NEW_SERVER"
env_set SERVERA_AGENT_IMAGE "$NEW_AGENT"
up --remove-orphans

# ---- 4. verify ------------------------------------------------------------------------------------

if wait_healthy "$EXPECTED" "$since"; then
  log "Servera is healthy on ${EXPECTED:-$NEW_SERVER}; the pre-upgrade backup is $DUMP"
  exit 0
fi

# ---- 5. roll back ----------------------------------------------------------------------------------

warn "the new version did not become healthy within ${TIMEOUT}s; rolling back"
docker logs --tail 30 servera-server >&2 2>&1 || true
compose stop servera-server >/dev/null 2>&1 || true
log "Restoring the control-plane database from $DUMP"
docker exec servera-db psql -U servera -d postgres -qc "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='servera' AND pid <> pg_backend_pid()" >/dev/null
docker exec servera-db dropdb -U servera servera
docker exec servera-db createdb -U servera servera
docker exec -i servera-db pg_restore -U servera -d servera --no-owner --exit-on-error <"$DUMP" || die "restoring $DUMP failed: restore it by hand before starting Servera again"
env_set SERVERA_SERVER_IMAGE "$OLD_SERVER"
env_set SERVERA_AGENT_IMAGE "$OLD_AGENT"
since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
up --remove-orphans
if wait_healthy "" "$since"; then
  die "upgrade to $NEW_SERVER failed and was rolled back to $OLD_SERVER; the database is as it was before the upgrade"
fi
die "rollback did not become healthy either; see docker logs servera-server. The pre-upgrade backup is $DUMP"
