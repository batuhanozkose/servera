#!/usr/bin/env bash
# The upgrader (ADR 0022): runs upgrade.sh for an upgrade started from the dashboard, and keeps
# its progress where the dashboard reads it after Servera restarts.
#
# The agent starts it as a container of its own, from the new release's agent image, with the
# Docker socket, the installation directory and /var/lib/servera mounted at their host paths and
# the host's network, so it keeps running while the control plane and the agent restart:
#
#   upgrader.sh --dir /opt/servera --version v0.3.0 --server-image IMG@sha256:… --agent-image IMG@sha256:…
#   upgrader.sh --dir /opt/servera --version v0.3.0 --agent-image IMG@sha256:… --agent-only
#
# It writes /var/lib/servera/upgrade/status.json:
#   {"state":"running|succeeded|rolled-back|failed","step":"…","detail":"…","version":"v0.3.0",
#    "from":"v0.2.1","startedAt":"…","updatedAt":"…"}
# and the whole output to upgrade.log next to it. One upgrade at a time (a lock in that directory).
set -uo pipefail

STATE_DIR=/var/lib/servera/upgrade
DIR=/opt/servera
VERSION=""
ARGS=()
while [ $# -gt 0 ]; do
  case $1 in
    --dir) DIR=$2; shift 2 ;;
    --version) VERSION=$2; shift 2 ;;
    --server-image | --agent-image) ARGS+=("$1" "$2"); shift 2 ;;
    --agent-only) ARGS+=("$1"); shift ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
[ -n "$VERSION" ] || { echo "--version is required" >&2; exit 2; }

mkdir -p "$STATE_DIR"
chmod 700 "$STATE_DIR"
exec 9>"$STATE_DIR/lock"
if ! flock -n 9; then
  echo "another upgrade is running" >&2
  exit 1
fi

STATUS="$STATE_DIR/status.json"
LOG="$STATE_DIR/upgrade.log"
STARTED=$(date -u +%Y-%m-%dT%H:%M:%SZ)
FROM=$(sed -n 's/^SERVERA_AGENT_IMAGE=//p' "$DIR/.env" 2>/dev/null | tail -1)
FROM=$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$FROM" 2>/dev/null || true)

esc() { printf '%s' "$1" | sed -e 's/\x1b\[[0-9;]*m//g' -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr -d '\000-\037'; }
status() { # state step detail
  printf '{"state":"%s","step":"%s","detail":"%s","version":"%s","from":"%s","startedAt":"%s","updatedAt":"%s"}\n' \
    "$1" "$(esc "$2")" "$(esc "$3")" "$(esc "$VERSION")" "$(esc "$FROM")" "$STARTED" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$STATUS.tmp"
  mv "$STATUS.tmp" "$STATUS"
}

: >"$LOG"
status running "Starting" ""
step="Starting"
last_error=""
# The new release's own upgrade.sh (this image is that release's agent image), as `upgrade.sh
# --version` on the command line would hand over to. It says each step on a line starting with
# "==>" and a failure with "error:".
while IFS= read -r line; do
  printf '%s\n' "$line" >>"$LOG"
  plain=$(printf '%s' "$line" | sed 's/\x1b\[[0-9;]*m//g')
  case $plain in
    "==> "*) step=${plain#==> }; status running "$step" "" ;;
    "error: "*) last_error=${plain#error: } ;;
    "warning: "*) status running "$step" "${plain#warning: }" ;;
  esac
done < <(bash /usr/local/share/servera/upgrade.sh --dir "$DIR" --version "$VERSION" "${ARGS[@]}" 2>&1; echo "__exit $?")
code=$(tail -1 "$LOG" | sed -n 's/^__exit //p')
sed -i '$ d' "$LOG" # the exit marker is not part of the log

if [ "${code:-1}" = 0 ]; then
  status succeeded "Now on $VERSION" ""
elif printf '%s' "$last_error" | grep -q "rolled back"; then
  status rolled-back "Went back to ${FROM:-the previous version}" "$last_error"
else
  status failed "The upgrade did not finish" "${last_error:-upgrade.sh exited with $code; see the log}"
fi
