#!/usr/bin/env bash
# Builds and runs every app in examples/ against a running Servera (default: the local dev
# stack), the way a user would: `servera up` from the app's directory, no configuration. Each
# app must answer "Hello from ..." on a generated domain. Prints how long each build took.
#
# Usage: make build-cli && scripts/languages-test.sh [example ...]
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CLI=${SERVERA_CLI:-$ROOT/bin/servera}
WORK=$(mktemp -d)
JAR=$WORK/cookies
PROJECT=languages-$RANDOM
export SERVERA_CONFIG=$WORK/config.json NO_COLOR=1

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }

cleanup() {
  [ -n "${TOKEN_ID:-}" ] && api DELETE "/tokens/$TOKEN_ID" >/dev/null 2>&1
  if [ -n "${PID:-}" ] && [ -z "${KEEP:-}" ]; then api DELETE "/projects/$PID" "{\"confirmName\":\"$PROJECT\"}" >/dev/null 2>&1 || true; fi
  rm -rf "$WORK"
}
trap cleanup EXIT

[ -x "$CLI" ] || fail "build the CLI first: make build-cli"
EXAMPLES=("$@")
[ ${#EXAMPLES[@]} -gt 0 ] || EXAMPLES=(node python go php ruby java rust static dockerfile)

api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null || fail "login"
T=$(api POST /tokens '{"name":"languages-test","expiresInDays":1}')
TOKEN_ID=$(echo "$T" | json 'd["id"]')
export SERVERA_URL=$URL SERVERA_TOKEN
SERVERA_TOKEN=$(echo "$T" | json 'd["token"]')
P=$(api POST /projects "{\"name\":\"$PROJECT\"}")
PID=$(echo "$P" | json 'd["project"]["id"]')
ENV=$(echo "$P" | json 'd["environment"]["id"]')

SUMMARY=()
for ex in "${EXAMPLES[@]}"; do
  step "$ex"
  [ -d "$ROOT/examples/$ex" ] || fail "no example named $ex"
  SVC=$(api POST "/projects/$PID/services" "{\"name\":\"$ex\"}" | json 'd["id"]')
  cp -R "$ROOT/examples/$ex" "$WORK/$ex"
  START=$(date +%s)
  if ! (cd "$WORK/$ex" && "$CLI" up --project "$PROJECT" --environment production --service "$ex" --ci >"$WORK/$ex.log" 2>&1); then
    grep -v '^\s*$' "$WORK/$ex.log" | tail -25
    fail "$ex did not build or start"
  fi
  SECS=$(($(date +%s) - START))
  DETECTED=$(sed -n 's/^Detected: //p' "$WORK/$ex.log" | head -1)
  HOST=$(api POST "/services/$SVC/domains?environment=$ENV" '{}' | json 'd["hostname"]')
  BODY=""
  for _ in $(seq 1 30); do
    BODY=$(curl -fsS --max-time 5 "http://$HOST/" 2>/dev/null || true)
    case "$BODY" in *"Hello from"*) break ;; esac
    sleep 2
  done
  case "$BODY" in
    *"Hello from"*) ok "$(echo "$BODY" | grep -o 'Hello from[^<]*' | head -1) (built in ${SECS}s${DETECTED:+, detected $DETECTED})" ;;
    *) fail "$ex answered: $(echo "$BODY" | head -c 300)" ;;
  esac
  SUMMARY+=("$ex ${SECS}s")
done

printf '\n\033[1;32mAll %d examples build and run without configuration:\033[0m %s\n' "${#SUMMARY[@]}" "${SUMMARY[*]}"
