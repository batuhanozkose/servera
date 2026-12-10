#!/usr/bin/env bash
# Two-step sign-in, passwords and sessions (ADR 0034) end to end against the local dev stack:
#   setup refused without a code and turned on with one; sign-in asks for a code, refuses a wrong
#   one and a replayed one, takes a current one and a recovery code (once); other sessions signed
#   out when it is turned on; an API token is not asked for a code and cannot change sign-in;
#   new recovery codes; a password change signs out other sessions; the server's recovery commands
#   (reset-two-step, reset-password) open the account again.
#
# The dev stack has one account, so the test leaves it as it found it: two-step sign-in off and the
# same password.
#
# Usage: scripts/two-step-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
SERVER=${SERVERA_SERVER_CONTAINER:-servera-server}
WORK=$(mktemp -d)
A=$WORK/a # the browser that sets two-step sign-in up
B=$WORK/b # another browser, signed in before
TOKEN=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
# req <jar> <method> <path> [body]: prints the status; the body is in $WORK/body.
# Sign-ins are limited to 10 a minute per address: on 429 it waits the minute out and asks again.
req() {
  local code
  code=$(curl -s -o "$WORK/body" -w '%{http_code}' -b "$1" -c "$1" -X "$2" "$URL/api/v1$3" -H "Content-Type: application/json" -H "Origin: $URL" ${4:+-d "$4"})
  if [ "$code" = 429 ] && grep -q "try again in a minute" "$WORK/body"; then
    sleep 61
    code=$(curl -s -o "$WORK/body" -w '%{http_code}' -b "$1" -c "$1" -X "$2" "$URL/api/v1$3" -H "Content-Type: application/json" -H "Origin: $URL" ${4:+-d "$4"})
  fi
  echo "$code"
}
body() { python3 -c "import sys,json; d=json.load(open('$WORK/body')); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3' ($(head -c 300 "$WORK/body" 2>/dev/null))"; }
js() { python3 -c "import json,sys; print(json.dumps(dict(zip(sys.argv[1::2], sys.argv[2::2]))))" "$@"; }
# totp <base32 secret> [offset in steps]: the current code, as an authenticator app shows it.
totp() {
  python3 - "$1" "${2:-0}" <<'PY'
import base64, hmac, hashlib, struct, sys, time
key = base64.b32decode(sys.argv[1] + "=" * (-len(sys.argv[1]) % 8))
step = int(time.time()) // 30 + int(sys.argv[2])
h = hmac.new(key, struct.pack(">Q", step), hashlib.sha1).digest()
o = h[-1] & 15
print("%06d" % ((struct.unpack(">I", h[o:o + 4])[0] & 0x7fffffff) % 1000000))
PY
}
# wait_next_step: a code works once, so the next one needs the next 30-second step.
wait_next_step() { sleep $((31 - $(date +%s) % 30)); }

cleanup() {
  docker exec "$SERVER" servera-server account reset-two-step "$EMAIL" >/dev/null 2>&1 || true
  if [ -n "${NEWPW:-}" ]; then
    curl -s -o /dev/null -c "$WORK/c" -b "$WORK/c" -X POST "$URL/api/v1/auth/login" -H "Content-Type: application/json" -H "Origin: $URL" -d "$(js email "$EMAIL" password "$NEWPW")" || true
    curl -s -o /dev/null -b "$WORK/c" -X POST "$URL/api/v1/me/password" -H "Content-Type: application/json" -H "Origin: $URL" -d "$(js current "$NEWPW" new "$PASSWORD")" || true
  fi
  [ -n "$TOKEN" ] && curl -s -o /dev/null -b "$A" -X DELETE "$URL/api/v1/tokens/$TOKEN" -H "Origin: $URL" || true
  rm -rf "$WORK"
}
trap cleanup EXIT

step "Signed in twice, two-step sign-in off"
expect "browser A signs in with the password" "$(req "$A" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")")" "200"
expect "and the account has two-step sign-in off" "$(body 'd["twoStep"]')" "False"
expect "browser B signs in" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")")" "200"
expect "an API token for later" "$(req "$A" POST /tokens '{"name":"two-step-test"}')" "201"
TOKEN=$(body 'd["id"]')
SECRET_TOKEN=$(body 'd["token"]')

step "Turning it on"
expect "setup gives a secret and its QR code" "$(req "$A" POST /me/two-step/setup)" "200"
expect "the QR code is an SVG drawn here" "$(body 'd["qr"].startswith("<svg") and d["uri"].startswith("otpauth://totp/")')" "True"
SECRET=$(body 'd["secret"]')
expect "a wrong code does not turn it on" "$(req "$A" POST /me/two-step/enable '{"code":"000000"}')" "422"
expect "the app's code turns it on" "$(req "$A" POST /me/two-step/enable "$(js code "$(totp "$SECRET")")")" "200"
expect "with ten recovery codes" "$(body 'len(d["recoveryCodes"])')" "10"
RECOVERY=$(body 'd["recoveryCodes"][0]')
RECOVERY2=$(body 'd["recoveryCodes"][1]')
expect "browser B was signed out" "$(req "$B" GET /me)" "401"
expect "browser A stays signed in" "$(req "$A" GET /me)" "200"
expect "and sees it on" "$(req "$A" GET /me/security >/dev/null; body '(d["twoStep"], d["recoveryCodesLeft"])')" "(True, 10)"

step "Signing in"
expect "the right password gives a challenge, not a session" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")")" "200"
expect "it asks for the second step" "$(body 'd["twoStep"]')" "True"
CH=$(body 'd["challenge"]')
expect "the challenge is not a session" "$(req "$B" GET /me)" "401"
expect "a wrong code is refused" "$(req "$B" POST /auth/login/two-step "$(js challenge "$CH" code 000000)")" "401"
wait_next_step
CODE=$(totp "$SECRET")
expect "the current code signs in" "$(req "$B" POST /auth/login/two-step "$(js challenge "$CH" code "$CODE")")" "200"
expect "browser B is signed in" "$(req "$B" GET /me)" "200"
req "$WORK/c" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")" >/dev/null
CH=$(body 'd["challenge"]')
expect "the same code does not work twice" "$(req "$WORK/c" POST /auth/login/two-step "$(js challenge "$CH" code "$CODE")")" "401"
expect "a recovery code signs in" "$(req "$WORK/c" POST /auth/login/two-step "$(js challenge "$CH" code "$(echo "$RECOVERY" | tr a-z A-Z | tr -d -)")")" "200"
req "$WORK/d" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")" >/dev/null
CH=$(body 'd["challenge"]')
expect "a recovery code works once" "$(req "$WORK/d" POST /auth/login/two-step "$(js challenge "$CH" code "$RECOVERY")")" "401"
expect "nine are left" "$(req "$A" GET /me/security >/dev/null; body 'd["recoveryCodesLeft"]')" "9"
expect "another recovery code signs in on the same challenge" "$(req "$WORK/d" POST /auth/login/two-step "$(js challenge "$CH" code "$RECOVERY2")")" "200"
expect "and the challenge is gone once it signed in" "$(req "$WORK/e" POST /auth/login/two-step "$(js challenge "$CH" code "$(totp "$SECRET")")")" "401"

step "API tokens"
TOK=(-H "Authorization: Bearer $SECRET_TOKEN")
expect "a token is not asked for a code" "$(curl -s -o /dev/null -w '%{http_code}' "${TOK[@]}" "$URL/api/v1/projects")" "200"
expect "but cannot change how the account signs in" "$(curl -s -o "$WORK/body" -w '%{http_code}' "${TOK[@]}" -X POST "$URL/api/v1/me/two-step/disable" -H "Content-Type: application/json" -d "$(js password "$PASSWORD" code 000000)")" "403"

step "Recovery codes and turning it off"
expect "new codes need the password" "$(req "$A" POST /me/two-step/recovery-codes "$(js password wrong-password code "$(totp "$SECRET")")")" "422"
wait_next_step
expect "and a code" "$(req "$A" POST /me/two-step/recovery-codes "$(js password "$PASSWORD" code "$(totp "$SECRET")")")" "200"
expect "ten new ones, the old ones gone" "$(req "$A" GET /me/security >/dev/null; body 'd["recoveryCodesLeft"]')" "10"
wait_next_step
expect "turning it off needs a code too" "$(req "$A" POST /me/two-step/disable "$(js password "$PASSWORD" code 000000)")" "422"
expect "and turns it off with one" "$(req "$A" POST /me/two-step/disable "$(js password "$PASSWORD" code "$(totp "$SECRET")")")" "204"
expect "a password alone signs in again" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")" >/dev/null; body '"twoStep" not in d or d["twoStep"] is False')" "True"

step "Sessions and the password"
req "$WORK/f" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")" >/dev/null
expect "sessions are listed, this one marked" "$(req "$A" GET /me/security >/dev/null; body '(len(d["sessions"]) >= 2, sum(1 for s in d["sessions"] if s["current"]))')" "(True, 1)"
OTHER=$(req "$A" GET /me/security >/dev/null; body '[s["id"] for s in d["sessions"] if not s["current"]][0]')
expect "one session is signed out" "$(req "$A" DELETE "/me/sessions/$OTHER")" "204"
expect "a short password is refused" "$(req "$A" POST /me/password "$(js current "$PASSWORD" new short)")" "422"
expect "a wrong current password is refused" "$(req "$A" POST /me/password "$(js current wrong-password new "another-long-password")")" "422"
NEWPW="two-step-test-$(date +%s)"
expect "the password changes" "$(req "$A" POST /me/password "$(js current "$PASSWORD" new "$NEWPW")")" "204"
expect "every other session was signed out" "$(req "$WORK/f" GET /me)" "401"
expect "the old password no longer signs in" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")")" "401"
expect "and it changes back" "$(req "$A" POST /me/password "$(js current "$NEWPW" new "$PASSWORD")")" "204"
NEWPW=""

step "Recovery on the server"
req "$A" POST /me/two-step/setup >/dev/null
SECRET=$(body 'd["secret"]')
req "$A" POST /me/two-step/enable "$(js code "$(totp "$SECRET")")" >/dev/null
expect "two-step sign-in is on again" "$(req "$A" GET /me/security >/dev/null; body 'd["twoStep"]')" "True"
docker exec "$SERVER" servera-server account reset-two-step "$EMAIL" >/dev/null
expect "reset-two-step turns it off and signs out everywhere" "$(req "$A" GET /me)" "401"
expect "a password alone signs in after it" "$(req "$A" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")" >/dev/null; body '"twoStep" not in d or d["twoStep"] is False')" "True"
NEWPW=$(docker exec "$SERVER" servera-server account reset-password "$EMAIL" | sed -n 's/.*: \([A-Za-z0-9_-]\{20\}\)$/\1/p')
[ -n "$NEWPW" ] && ok "reset-password prints a new password" || fail "reset-password printed no password"
expect "the old one stops working" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$PASSWORD")")" "401"
expect "the printed one signs in" "$(req "$B" POST /auth/login "$(js email "$EMAIL" password "$NEWPW")")" "200"
expect "and the password is put back" "$(req "$B" POST /me/password "$(js current "$NEWPW" new "$PASSWORD")")" "204"
NEWPW=""
expect "an unknown account is an error" "$(docker exec "$SERVER" servera-server account reset-password nobody@example.com >/dev/null 2>&1 && echo 0 || echo 1)" "1"

printf '\n\033[1;32mTwo-step sign-in test passed.\033[0m\n'
