#!/usr/bin/env bash
# Upgrade (or downgrade) a Servera installation, safely (ADR 0015, ADR 0021):
#
#   1. resolves the version (the newest release unless one is given) and checks its images exist,
#      pulling them if needed
#   2. takes the new version's stack definition and upgrade script from its agent image; when that
#      script differs from this one, hands over to it, so each release upgrades itself
#   3. backs up the control-plane database (pg_dump, verified), the current images and stack files
#   4. installs the new stack files, switches the images in .env and restarts the stack. Running apps
#      keep serving; when the edge's own definition changes it restarts too, which is said first
#   5. waits until the control plane is healthy and reports the expected version, and the agent
#      has reconnected
#   6. if that does not happen in time, rolls back: restores the database from the backup (the new
#      version may have written data the old one does not expect), the previous stack files and
#      images, and waits until they are healthy again
#
# Installed as /opt/servera/upgrade.sh; the installer calls it for upgrades.
#
#   sudo /opt/servera/upgrade.sh                    # to the newest release
#   sudo /opt/servera/upgrade.sh --check            # only show installed and newest version
#   sudo /opt/servera/upgrade.sh --version v0.4.0
#   sudo /opt/servera/upgrade.sh --agent-only       # worker nodes, after the control plane
#
# Flags:
#   --version V          use <registry>-{server,agent}:V (default: the newest release)
#   --check              print the installed and the newest version, change nothing
#   --registry PREFIX    image prefix (default ghcr.io/tayfunerbilen/servera)
#   --server-image IMG   control-plane image (overrides --version)
#   --agent-image IMG    agent image (overrides --version)
#   --dir DIR            installation directory (default /opt/servera)
#   --compose-file F     compose file (default DIR/compose.yaml)
#   --env-file F         env file holding SERVERA_*_IMAGE (default DIR/.env)
#   --backup-dir DIR     where pre-upgrade backups go (default /var/lib/servera/upgrade-backups)
#   --health-url URL     control-plane health URL (default http://127.0.0.1:8080/healthz)
#   --timeout SECONDS    how long to wait for health (default 180)
#   --no-pull            the images are already present locally
#   --agent-only         nodes without a control plane: switch the agent image only
#   --keep-stack         keep the current stack files (development and tests)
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
CHECK=0
KEEP_STACK=0
PASS=() # options handed to the new version's script unchanged

log()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --version)      VERSION=$2; shift 2 ;;
    --check)        CHECK=1; shift ;;
    --registry)     REGISTRY=$2; PASS+=("$1" "$2"); shift 2 ;;
    --server-image) NEW_SERVER=$2; shift 2 ;;
    --agent-image)  NEW_AGENT=$2; shift 2 ;;
    --dir)          DIR=$2; PASS+=("$1" "$2"); shift 2 ;;
    --compose-file) COMPOSE_FILE=$2; PASS+=("$1" "$2"); shift 2 ;;
    --env-file)     ENV_FILE=$2; PASS+=("$1" "$2"); shift 2 ;;
    --backup-dir)   BACKUP_DIR=$2; PASS+=("$1" "$2"); shift 2 ;;
    --health-url)   HEALTH_URL=$2; PASS+=("$1" "$2"); shift 2 ;;
    --timeout)      TIMEOUT=$2; PASS+=("$1" "$2"); shift 2 ;;
    --no-pull)      PULL=0; shift ;;
    --agent-only)   AGENT_ONLY=1; PASS+=("$1"); shift ;;
    --keep-stack)   KEEP_STACK=1; PASS+=("$1"); shift ;;
    -h|--help)      awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done
COMPOSE_FILE=${COMPOSE_FILE:-$DIR/compose.yaml}
ENV_FILE=${ENV_FILE:-$DIR/.env}
[ -f "$COMPOSE_FILE" ] || die "no compose file at $COMPOSE_FILE"
[ -f "$ENV_FILE" ] || die "no env file at $ENV_FILE"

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
    tmp=$(mktemp "$ENV_FILE.XXXXXX") # six X: busybox's mktemp (the upgrader's) wants them
    awk -v k="$1" -v v="$2" 'BEGIN{FS=OFS="="} $1==k {print k"="v; next} {print}' "$ENV_FILE" >"$tmp"
    chmod --reference="$ENV_FILE" "$tmp" 2>/dev/null || chmod 600 "$tmp"
    mv "$tmp" "$ENV_FILE"
  else
    echo "$1=$2" >>"$ENV_FILE"
  fi
}
image_version() { docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$1" 2>/dev/null || true; }

# on_exit runs however the script ends. Once the switch has begun (SWITCHING=1), an unexpected
# failure (a command that fails under set -e) must not leave the stack half switched: the previous
# stack files, images and database come back, as when the new version does not become healthy.
CLEANUP_STACK=0
SWITCHING=0
on_exit() {
  local rc=$?
  trap - EXIT
  if [ "$rc" -ne 0 ] && [ "$SWITCHING" = 1 ]; then
    SWITCHING=0
    warn "the upgrade stopped half way (exit $rc); going back to the previous version"
    if roll_back; then
      printf '\033[1;31merror:\033[0m %s\n' "the upgrade stopped half way and was rolled back to ${OLD_SERVER:-$OLD_AGENT}" >&2
    else
      printf '\033[1;31merror:\033[0m %s\n' "the upgrade stopped half way and going back did not become healthy; see docker logs servera-server" >&2
    fi
  fi
  [ "$CLEANUP_STACK" = 0 ] || rm -rf "$STACK_NEW"
  exit "$rc"
}
trap on_exit EXIT

OLD_SERVER=$(env_get SERVERA_SERVER_IMAGE)
OLD_AGENT=$(env_get SERVERA_AGENT_IMAGE)

# ---- 1. version and images ---------------------------------------------------------------------

# The newest final release is the version label of the registry's `latest` image (pre-releases
# never move `latest`). The exact version is what gets pinned in .env.
if [ -z "$VERSION" ] && [ -z "$NEW_SERVER$NEW_AGENT" ]; then
  if [ "$PULL" -eq 1 ]; then
    docker pull -q "$REGISTRY-agent:latest" >/dev/null ||
      die "cannot look up the newest release: pulling $REGISTRY-agent:latest failed (for a private registry: docker login ghcr.io)"
  fi
  VERSION=$(image_version "$REGISTRY-agent:latest")
  [ -n "$VERSION" ] || die "$REGISTRY-agent:latest carries no version; pass --version"
fi
if [ "$CHECK" -eq 1 ]; then
  installed=$(image_version "$OLD_AGENT")
  printf 'Installed: %s\nNewest:    %s\n' "${installed:-${OLD_AGENT:-unknown}}" "${VERSION:-$NEW_AGENT}"
  if [ -n "$VERSION" ] && [ "${installed#v}" = "${VERSION#v}" ]; then
    echo "Servera is up to date."
  else
    echo "Upgrade with: sudo $DIR/upgrade.sh${VERSION:+ --version $VERSION}"
  fi
  exit 0
fi
if [ -n "$VERSION" ]; then
  NEW_SERVER=${NEW_SERVER:-$REGISTRY-server:$VERSION}
  NEW_AGENT=${NEW_AGENT:-$REGISTRY-agent:$VERSION}
fi
[ -n "$NEW_AGENT" ] || die "pass --version or --agent-image"
[ "$AGENT_ONLY" -eq 1 ] || [ -n "$NEW_SERVER" ] || die "pass --version or --server-image"
[ "$AGENT_ONLY" -eq 0 ] || NEW_SERVER=""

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

# ---- 2. the new version's stack and upgrade script -----------------------------------------------

STACK_NEW=""
if [ "$KEEP_STACK" -eq 0 ]; then
  if [ -n "${SERVERA_UPGRADE_STACK:-}" ]; then
    STACK_NEW=$SERVERA_UPGRADE_STACK # handed over: the caller already took it from the image
    [ -z "${SERVERA_UPGRADE_STACK_TEMP:-}" ] || CLEANUP_STACK=1
  else
    STACK_NEW=$(mktemp -d)
    CLEANUP_STACK=1
    cid=$(docker create "$NEW_AGENT")
    docker cp -q "$cid:/usr/local/share/servera/." "$STACK_NEW/" || { docker rm -f "$cid" >/dev/null; die "cannot read the stack definition from $NEW_AGENT"; }
    docker rm -f "$cid" >/dev/null
  fi
  [ -f "$STACK_NEW/compose.yaml" ] && [ -f "$STACK_NEW/upgrade.sh" ] || die "$NEW_AGENT carries no stack definition"
  if [ -z "${SERVERA_UPGRADE_HANDOFF:-}" ] && ! cmp -s "$STACK_NEW/upgrade.sh" "$0"; then
    log "Handing over to the upgrade script of ${VERSION:-$NEW_AGENT}"
    images=(--agent-image "$NEW_AGENT")
    [ -z "$NEW_SERVER" ] || images+=(--server-image "$NEW_SERVER")
    SERVERA_UPGRADE_HANDOFF=1 SERVERA_UPGRADE_STACK="$STACK_NEW" SERVERA_UPGRADE_STACK_TEMP=1 exec bash "$STACK_NEW/upgrade.sh" "${PASS[@]}" "${images[@]}" --no-pull
  fi
fi

STAMP=$(date -u +%Y%m%dT%H%M%SZ)
STACK_OLD="$BACKUP_DIR/$STAMP-stack"
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

# install_stack keeps the current stack files in STACK_OLD and installs the new version's.
install_stack() {
  [ -n "$STACK_NEW" ] || return 0
  mkdir -p "$STACK_OLD"
  cp -p "$COMPOSE_FILE" "$STACK_OLD/compose.yaml"
  [ ! -f "$DIR/upgrade.sh" ] || cp -p "$DIR/upgrade.sh" "$STACK_OLD/upgrade.sh"
  [ ! -f "$DIR/garage.toml" ] || cp -p "$DIR/garage.toml" "$STACK_OLD/garage.toml"
  if [ "$AGENT_ONLY" -eq 1 ]; then
    install -m 0644 "$STACK_NEW/node-compose.yaml" "$COMPOSE_FILE"
  else
    install -m 0644 "$STACK_NEW/compose.yaml" "$COMPOSE_FILE"
    [ ! -f "$STACK_NEW/garage.toml" ] || install -m 0644 "$STACK_NEW/garage.toml" "$DIR/garage.toml"
  fi
  [ -f "$DIR/caddy.json" ] || [ ! -f "$STACK_NEW/caddy.json" ] || install -m 0644 "$STACK_NEW/caddy.json" "$DIR/caddy.json"
  cmp -s "$STACK_NEW/upgrade.sh" "$DIR/upgrade.sh" 2>/dev/null || install -m 0755 "$STACK_NEW/upgrade.sh" "$DIR/upgrade.sh"
}
restore_stack() {
  [ -n "$STACK_NEW" ] && [ -d "$STACK_OLD" ] || return 0
  install -m 0644 "$STACK_OLD/compose.yaml" "$COMPOSE_FILE"
  [ ! -f "$STACK_OLD/garage.toml" ] || install -m 0644 "$STACK_OLD/garage.toml" "$DIR/garage.toml"
  [ ! -f "$STACK_OLD/upgrade.sh" ] || install -m 0755 "$STACK_OLD/upgrade.sh" "$DIR/upgrade.sh"
}
# edge_restarts tells whether the edge's definition differs from the running edge: then compose
# recreates it, and public requests are refused while it restarts.
edge_restarts() {
  local now new
  now=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.config-hash"}}' servera-edge 2>/dev/null) || return 1
  new=$(compose config --hash servera-edge 2>/dev/null | awk '{print $2}')
  [ -n "$new" ] && [ "$now" != "$new" ]
}
announce_edge() {
  if edge_restarts; then
    warn "this version changes the edge (Caddy): it restarts, and public requests are refused for about a second"
  fi
}

# ---- agent-only (worker nodes) ------------------------------------------------------------------

STARTED=0 # the new control plane ran, so it may have written to the database
# roll_back puts the previous stack files, images and (when the new control plane ran) database
# back, and waits for them; it fails when they do not become healthy.
roll_back() {
  set +e
  if [ "$AGENT_ONLY" -eq 1 ]; then
    restore_stack
    env_set SERVERA_AGENT_IMAGE "$OLD_AGENT"
    up --remove-orphans
    return
  fi
  if [ "$STARTED" = 1 ]; then
    docker logs --tail 30 servera-server >&2 2>&1
    compose stop servera-server >/dev/null 2>&1
    log "Restoring the control-plane database from $DUMP"
    docker exec servera-db psql -U servera -d postgres -qc "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='servera' AND pid <> pg_backend_pid()" >/dev/null
    docker exec servera-db dropdb -U servera servera
    docker exec servera-db createdb -U servera servera
    if ! docker exec -i servera-db pg_restore -U servera -d servera --no-owner --exit-on-error <"$DUMP"; then
      warn "restoring $DUMP failed: restore it by hand before starting Servera again"
      return 1
    fi
  fi
  restore_stack
  env_set SERVERA_SERVER_IMAGE "$OLD_SERVER"
  env_set SERVERA_AGENT_IMAGE "$OLD_AGENT"
  local at
  at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  up --remove-orphans
  wait_healthy "" "$at"
}

if [ "$AGENT_ONLY" -eq 1 ]; then
  since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  SWITCHING=1
  install_stack
  announce_edge
  env_set SERVERA_AGENT_IMAGE "$NEW_AGENT"
  up --remove-orphans
  if wait_healthy "" "$since"; then
    SWITCHING=0
    log "Agent upgraded to $NEW_AGENT"
    exit 0
  fi
  SWITCHING=0
  warn "the agent did not reconnect; rolling back to $OLD_AGENT"
  roll_back
  die "upgrade failed and was rolled back"
fi

# ---- 3. backup -----------------------------------------------------------------------------------

DUMP="$BACKUP_DIR/$STAMP-before-upgrade.dump"
log "Backing up the control-plane database to $DUMP"
docker exec servera-db pg_dump -U servera -d servera -Fc >"$DUMP.partial" || die "database backup failed; nothing was changed"
[ -s "$DUMP.partial" ] || die "database backup is empty; nothing was changed"
docker exec -i servera-db pg_restore --list >/dev/null <"$DUMP.partial" || die "database backup is not readable; nothing was changed"
mv "$DUMP.partial" "$DUMP"
printf 'server=%s\nagent=%s\ndump=%s\n' "$OLD_SERVER" "$OLD_AGENT" "$DUMP" >"$BACKUP_DIR/$STAMP-state"
# keep the last 10 pre-upgrade backups
ls -1t "$BACKUP_DIR"/*-before-upgrade.dump 2>/dev/null | tail -n +11 | while read -r f; do
  rm -rf "$f" "${f%-before-upgrade.dump}-state" "${f%-before-upgrade.dump}-stack"
done

# ---- 4. switch -----------------------------------------------------------------------------------

EXPECTED=$(image_version "$NEW_SERVER")
since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
log "Switching to $NEW_SERVER${EXPECTED:+ ($EXPECTED)}"
SWITCHING=1
install_stack
announce_edge
env_set SERVERA_SERVER_IMAGE "$NEW_SERVER"
env_set SERVERA_AGENT_IMAGE "$NEW_AGENT"
STARTED=1
up --remove-orphans

# ---- 5. verify ------------------------------------------------------------------------------------

if wait_healthy "$EXPECTED" "$since"; then
  SWITCHING=0
  log "Servera is healthy on ${EXPECTED:-$NEW_SERVER}; the pre-upgrade backup is $DUMP"
  exit 0
fi
SWITCHING=0

# ---- 6. roll back ----------------------------------------------------------------------------------

warn "the new version did not become healthy within ${TIMEOUT}s; rolling back"
if roll_back; then
  die "upgrade to $NEW_SERVER failed and was rolled back to $OLD_SERVER; the database is as it was before the upgrade"
fi
die "rollback did not become healthy either; see docker logs servera-server. The pre-upgrade backup is $DUMP"
