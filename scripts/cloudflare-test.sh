#!/usr/bin/env bash
# Setting custom domains up through Cloudflare's API (ADR 0023) end to end against the local dev
# stack and a fake Cloudflare (scripts/testdata/fake-cloudflare.py):
#   1. a wrong token is refused with Cloudflare's message; a good one lists its zones
#   2. a custom domain in a zone shows that it can be set up
#   3. the plan shows the change; a stale plan is refused; applying replaces the CNAME to Railway
#      with a DNS-only record here and leaves the TXT record alone
#   4. the proxy cannot be turned on before the domain is Live
#   5. where the proxy was on before, it goes back on by itself once the domain is served here
#   6. Move Back restores the proxied CNAME exactly
#   7. Move Back refuses when the records were edited in Cloudflare since
#   8. an apex domain keeps its MX record
#   9. from the CLI and MCP, a new name is set up at once and a name in use waits for --replace
#  10. disconnecting forgets the token
#
# Usage: scripts/cloudflare-test.sh
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
WORK=$(mktemp -d)
JAR=$WORK/cookies
COMPOSE=(docker compose -f "$ROOT/deploy/dev/compose.yaml" --env-file "$ROOT/deploy/dev/.env")
P=""

ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
api() { curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
status() { curl -s -o "$WORK/body" -w '%{http_code}' -b "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}; }
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
expect() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
cf() { docker exec servera-test-cloudflare wget -qO- "$@"; }
records() { # NAME → "TYPE content proxied" lines, sorted
  cf http://127.0.0.1:8080/_state | python3 -c "import sys,json; print('\n'.join(sorted('%s %s %s' % (r['type'], r['content'], 'proxied' if r['proxied'] else 'dns-only') for r in json.load(sys.stdin)['result'] if r['name']=='$1')))"
}
wait_server() {
  for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && return; sleep 2; done
  fail "server did not come back"
}

cleanup() {
  if [ -n "$P" ]; then
    api DELETE "/projects/$P" '{"confirmName":"cloudflare-test"}' >/dev/null 2>&1 || true
  fi
  api DELETE /settings/cloudflare >/dev/null 2>&1 || true
  docker rm -f servera-test-cloudflare >/dev/null 2>&1 || true
  "${COMPOSE[@]}" up -d servera-server >/dev/null 2>&1 || true # back to the real Cloudflare API
  rm -rf "$WORK"
}
trap cleanup EXIT

step "Fake Cloudflare and a server pointed at it"
docker rm -f servera-test-cloudflare >/dev/null 2>&1 || true
docker run -d --name servera-test-cloudflare --network servera-system -v "$ROOT/scripts/testdata:/t:ro" \
  python:3.13-alpine python -u /t/fake-cloudflare.py 8080 >/dev/null
SERVERA_CLOUDFLARE_API=http://servera-test-cloudflare:8080 SERVERA_PUBLIC_IPS=203.0.113.10 "${COMPOSE[@]}" up -d servera-server >/dev/null
wait_server
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
ok "ready"

step "Token"
expect "a wrong token is refused" "$(status PUT /settings/cloudflare '{"token":"wrong"}')" "400"
grep -q "Invalid access token" "$WORK/body" && ok "with Cloudflare's own message" || fail "message: $(cat "$WORK/body")"
expect "a good token lists its zones" "$(api PUT /settings/cloudflare '{"token":"good-token"}' | json '",".join(d["zones"])')" "example.com,shop.example.net"
expect "the token is never returned" "$(api GET /settings/cloudflare | json '"token" in json.dumps(d)')" "False"

step "A custom domain in a Cloudflare zone"
P=$(api POST /projects '{"name":"cloudflare-test"}' | json 'd["project"]["id"]')
ENV=$(api GET "/projects/$P" | json 'd["environments"][0]["id"]')
SVC=$(api POST "/projects/$P/services" '{"name":"web","source":{"type":"image","image":"traefik/whoami:v1.10"}}' | json 'd["id"]')
api POST "/services/$SVC/domains?environment=$ENV" '{}' >/dev/null
DOM=$(api POST "/services/$SVC/domains?environment=$ENV" '{"hostname":"api.example.com"}' | json 'd["id"]')
expect "the domain names its zone" "$(api GET "/services/$SVC/domains?environment=$ENV" | json '[x.get("cloudflareZone","") for x in d if x["hostname"]=="api.example.com"][0]')" "example.com"

step "Plan and apply"
PLAN=$(api GET "/domains/$DOM/cloudflare")
expect "the change, record by record" "$(echo "$PLAN" | json '",".join(c["action"]+":"+(c.get("after") or c.get("before"))["type"] for c in d["changes"])')" "delete:CNAME,create:A"
HASH=$(echo "$PLAN" | json 'd["hash"]')
expect "a stale plan is refused" "$(status POST "/domains/$DOM/cloudflare" '{"hash":"stale"}')" "409"
expect "nothing changed by the refused plan" "$(records api.example.com | tr '\n' '|')" "CNAME abc123.up.railway.app proxied|TXT railway-verify=abc123 dns-only|"
api POST "/domains/$DOM/cloudflare" "{\"hash\":\"$HASH\"}" >"$WORK/applied"
expect "DNS only, pointing here; the TXT record kept" "$(records api.example.com | tr '\n' '|')" "A 203.0.113.10 dns-only|TXT railway-verify=abc123 dns-only|"
expect "the replaced record is kept for Move Back" "$(json 'len(d["cloudflare"]["previous"])' <"$WORK/applied")" "1"
expect "applying again changes nothing" "$(api GET "/domains/$DOM/cloudflare" | json 'd["done"]')" "True"

step "Proxy"
expect "not before the domain is Live" "$(status POST "/domains/$DOM/cloudflare/proxy" '{"proxied":true}')" "409"

# staging.example.com is behind Cloudflare's proxy. The server is made to find it here, as public DNS would.
step "The proxy goes back on by itself"
STG=$(api POST "/services/$SVC/domains?environment=$ENV" '{"hostname":"staging.example.com"}' | json 'd["id"]')
PLAN=$(api GET "/domains/$STG/cloudflare")
expect "the plan says that it was on" "$(echo "$PLAN" | json 'd["proxy"]')" "True"
api POST "/domains/$STG/cloudflare" "{\"hash\":\"$(echo "$PLAN" | json 'd["hash"]')\"}" >"$WORK/applied"
expect "DNS only until the domain is live" "$(records staging.example.com)" "A 203.0.113.10 dns-only"
expect "and it is to come back" "$(json 'd["cloudflare"]["proxy"]' <"$WORK/applied")" "True"
docker exec -u 0 servera-server sh -c 'echo "203.0.113.10 staging.example.com" >> /etc/hosts'
for _ in $(seq 10); do # the server reads its hosts file every few seconds
  api POST "/domains/$STG/check" >"$WORK/checked"
  [ "$(records staging.example.com)" = "A 203.0.113.10 dns-only" ] || break
  sleep 1
done
expect "on again with the check that finds it live" "$(records staging.example.com)" "A 203.0.113.10 proxied"
api POST "/domains/$STG/cloudflare/revert" >/dev/null
expect "Move Back still works" "$(records staging.example.com)" "CNAME def456.up.railway.app proxied"

step "Move Back"
api POST "/domains/$DOM/cloudflare/revert" >/dev/null
expect "the proxied CNAME to Railway is back" "$(records api.example.com | tr '\n' '|')" "CNAME abc123.up.railway.app proxied|TXT railway-verify=abc123 dns-only|"
expect "the setup is forgotten" "$(api GET "/services/$SVC/domains?environment=$ENV" | json '[x.get("cloudflare") for x in d if x["hostname"]=="api.example.com"][0]')" "None"

step "Move Back after a hand edit"
HASH=$(api GET "/domains/$DOM/cloudflare" | json 'd["hash"]')
api POST "/domains/$DOM/cloudflare" "{\"hash\":\"$HASH\"}" >"$WORK/applied"
RID=$(json 'd["cloudflare"]["created"][0]["id"]' <"$WORK/applied")
docker exec servera-test-cloudflare python3 -c "
import json, urllib.request
req = urllib.request.Request('http://127.0.0.1:8080/zones/zone-example/dns_records/$RID', method='PUT',
  data=json.dumps({'type':'A','name':'api.example.com','content':'198.51.100.99','proxied':False,'ttl':1}).encode(),
  headers={'Authorization':'Bearer good-token','Content-Type':'application/json'})
urllib.request.urlopen(req).read()"
expect "refused" "$(status POST "/domains/$DOM/cloudflare/revert")" "409"
grep -q "198.51.100.99" "$WORK/body" && ok "and says what changed" || fail "message: $(cat "$WORK/body")"
expect "the hand edit is untouched" "$(records api.example.com | head -1)" "A 198.51.100.99 dns-only"

step "Apex domain"
cf --post-data= http://127.0.0.1:8080/_reset >/dev/null
APEX=$(api POST "/services/$SVC/domains?environment=$ENV" '{"hostname":"example.com"}' | json 'd["id"]')
HASH=$(api GET "/domains/$APEX/cloudflare" | json 'd["hash"]')
api POST "/domains/$APEX/cloudflare" "{\"hash\":\"$HASH\"}" >/dev/null
expect "an A record here, the MX record kept" "$(records example.com | tr '\n' '|')" "A 203.0.113.10 dns-only|MX mail.example.com dns-only|"

step "From the CLI and an AI agent (MCP)"
cf --post-data= http://127.0.0.1:8080/_reset >/dev/null
(cd "$ROOT" && go build -o "$WORK/servera" ./cmd/servera)
TOKEN=$(api POST /tokens '{"name":"cloudflare-test","role":"","projects":null,"expiresInDays":1}' | json 'd["token"]')
cli() { SERVERA_URL=$URL SERVERA_TOKEN=$TOKEN "$WORK/servera" "$@"; }
OUT=$(cli domain new.example.com --project cloudflare-test --service web --json)
expect "a new name is set up at once" "$(echo "$OUT" | json 'd["dns"]["status"]')" "set-up"
expect "its record is in Cloudflare" "$(records new.example.com)" "A 203.0.113.10 dns-only"
# A name in use (www.example.com has an A record in the seed): an agent adds it, and the records
# wait for the person.
MCP=$(printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"generate-domain","arguments":{"project":"cloudflare-test","service":"web","domain":"www.example.com"}}}' |
  { cat; sleep 5; } | cli mcp | python3 -c "
import sys, json
for line in sys.stdin:
    m = json.loads(line)
    if m.get('id') == 2:
        print(json.loads(m['result']['content'][0]['text'])['dns']['status'])")
expect "through MCP, a name in use waits for the person" "$MCP" "needs-confirmation"
expect "and its record is untouched" "$(records www.example.com)" "A 66.33.22.11 dns-only"
cli domain dns www.example.com --project cloudflare-test --service web --replace >/dev/null
expect "with --replace it points here" "$(records www.example.com)" "A 203.0.113.10 dns-only"

step "Disconnect"
api DELETE /settings/cloudflare >/dev/null
expect "the token is forgotten" "$(api GET /settings/cloudflare | json 'd["connected"]')" "False"
expect "no zone without a token" "$(api GET "/services/$SVC/domains?environment=$ENV" | json '[x.get("cloudflareZone","") for x in d if x["hostname"]=="example.com"][0]')" ""

printf '\n\033[1;32mCloudflare test passed.\033[0m\n'
