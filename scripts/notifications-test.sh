#!/usr/bin/env bash
# End-to-end test of installation-wide notifications against the local dev stack:
#   1. restarts servera-server with test thresholds (disk alert at 99% so it fires now, offline
#      alerts after 20 s) and a fake Telegram API
#   2. starts receivers on the system network: mailpit (SMTP + API), a fake Telegram API and a
#      webhook receiver
#   3. configures SMTP and one channel of each kind, sends test notifications
#   4. waits for the disk alert on every channel
#   5. stops node 2 and waits for node.offline, starts it and waits for node.online
#   6. restores the server's normal settings and removes the receivers
#
# Needs the simulated node 2 (scripts/dev-node.sh up). Usage: scripts/notifications-test.sh
set -euo pipefail

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
COMPOSE=(docker compose -f "$ROOT/deploy/dev/compose.yaml" --env-file "$ROOT/deploy/dev/.env")
JAR=$(mktemp)

step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*"; exit 1; }
api() { # method path [json]
  curl -sS --fail-with-body -b "$JAR" -c "$JAR" -X "$1" "$URL/api/v1$2" -H "Content-Type: application/json" -H "Origin: $URL" ${3:+-d "$3"}
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
wait_for() { # description seconds command...
  local desc=$1 secs=$2
  shift 2
  for _ in $(seq 1 $((secs / 3))); do
    if "$@" >/dev/null 2>&1; then ok "$desc"; return; fi
    sleep 3
  done
  fail "$desc (after ${secs}s)"
}
wait_server() {
  for _ in $(seq 1 60); do curl -sf "$URL/healthz" >/dev/null && return; sleep 2; done
  fail "server did not come back"
}

cleanup() {
  docker rm -f servera-test-mailpit servera-test-telegram servera-test-hook >/dev/null 2>&1 || true
  docker start servera-node2 >/dev/null 2>&1 || true
  "${COMPOSE[@]}" up -d servera-server >/dev/null 2>&1 || true # back to normal thresholds
  rm -f "$JAR"
}
trap cleanup EXIT

[ -n "$(docker ps -q -f name='^servera-node2$')" ] || fail "start node 2 first: scripts/dev-node.sh up"

step "Restart the server with test thresholds"
SERVERA_ALERT_DISK_PERCENT=99 SERVERA_ALERT_OFFLINE_SECONDS=20 SERVERA_TELEGRAM_API=http://servera-test-telegram:8080 \
  "${COMPOSE[@]}" up -d servera-server >/dev/null
wait_server
api POST /auth/login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
ok "server restarted"

step "Receivers"
RECEIVER='
import http.server, json, sys
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        print(json.dumps({"path": self.path, "headers": dict(self.headers), "body": body}), flush=True)
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers()
        self.wfile.write(b"{\"ok\":true}")
    def log_message(self, *a): pass
http.server.HTTPServer(("", 8080), H).serve_forever()'
docker rm -f servera-test-mailpit servera-test-telegram servera-test-hook >/dev/null 2>&1 || true
docker run -d --name servera-test-mailpit --network servera-system -p 127.0.0.1:18025:8025 axllent/mailpit >/dev/null
docker run -d --name servera-test-telegram --network servera-system python:3.13-alpine python -u -c "$RECEIVER" >/dev/null
docker run -d --name servera-test-hook --network servera-system python:3.13-alpine python -u -c "$RECEIVER" >/dev/null
wait_for "mailpit is up" 60 curl -sf http://127.0.0.1:18025/api/v1/messages

step "Channels"
api PUT /settings/smtp '{"host":"servera-test-mailpit","port":1025,"from":"servera@example.com","tls":"none"}' >/dev/null
ok "SMTP saved"
ids=()
for body in \
  '{"kind":"email","name":"ops mail","email":"ops@example.com"}' \
  '{"kind":"telegram","name":"ops telegram","botToken":"123456:TESTTOKEN","chatId":"-1001"}' \
  '{"kind":"slack","name":"ops slack","url":"http://servera-test-hook:8080/slack"}' \
  '{"kind":"webhook","name":"ops webhook","url":"http://servera-test-hook:8080/hook"}'; do
  ids+=("$(api POST /settings/notifications "$body" | json 'd["channel"]["id"]')")
done
ok "4 channels created"
for id in "${ids[@]}"; do
  sent() { [ -z "$(api POST "/settings/notifications/$1/test" | json 'd["error"]')" ]; }
  wait_for "test notification via $id" 30 sent "$id"
done
mails() { curl -sf http://127.0.0.1:18025/api/v1/messages | json 'd["total"]'; }
[ "$(mails)" -ge 1 ] && ok "test email received" || fail "no test email"
docker logs servera-test-telegram 2>/dev/null | grep -c '/botTESTTOKEN\|/bot123456:TESTTOKEN/sendMessage' >/dev/null && ok "telegram API called with the bot token" || fail "telegram not called"
docker logs servera-test-hook 2>/dev/null | grep -c '"path": "/slack"' >/dev/null && ok "slack message received" || fail "no slack message"
docker logs servera-test-hook 2>/dev/null | grep -c 'X-Servera-Signature' >/dev/null && ok "webhook is signed" || fail "webhook not signed"

step "Disk alert (threshold 99%)"
disk_alert_everywhere() {
  curl -sf "http://127.0.0.1:18025/api/v1/search?query=disk" | json 'd["messages_count"]' | grep -cv '^0$' >/dev/null &&
    docker logs servera-test-telegram 2>/dev/null | grep -c 'running out of disk' >/dev/null &&
    docker logs servera-test-hook 2>/dev/null | grep -c 'node.disk_low' >/dev/null
}
wait_for "node.disk_low reached email, telegram and webhooks" 180 disk_alert_everywhere
expect_alert() { api GET /settings/notifications | json 'len([a for a in d["activeAlerts"] if "'"$1"'" in a["key"]])' | grep -cv '^0$' >/dev/null; }
wait_for "disk alert listed as active" 30 expect_alert ":disk"

step "Node offline and back"
docker stop servera-node2 >/dev/null
wait_for "node.offline delivered" 240 sh -c 'docker logs servera-test-hook 2>/dev/null | grep -q "node.offline"'
wait_for "offline alert listed as active" 30 expect_alert ":offline"
docker start servera-node2 >/dev/null
wait_for "node.online delivered" 240 sh -c 'docker logs servera-test-hook 2>/dev/null | grep -q "node.online"'

step "Clean up"
for id in "${ids[@]}"; do api DELETE "/settings/notifications/$id" >/dev/null; done
ok "channels deleted"
printf '\n\033[1;32mNotifications test passed.\033[0m\n'
