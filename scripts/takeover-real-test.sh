#!/usr/bin/env bash
# Automatic takeover (ADR 0033) on real servers, over the internet: hard reboots and network cuts
# instead of the dev stack's frozen containers. Three servers: the control plane's (which also runs
# the standby), the database's, and a witness. The servers' addresses and the dashboard's come from
# the environment, never from this file.
#
#   PANEL=https://servera.example.com OWNER_EMAIL=... OWNER_PASSWORD_FILE=... \
#   HOSTS="cp-node=203.0.113.1 db-node=203.0.113.2 witness=203.0.113.3" \
#   PRIMARY=db-node STANDBY=cp-node WITNESS=witness scripts/takeover-real-test.sh
#
# Node names are the dashboard's; every host is reached as root over SSH.
#
#   1. on: the register reaches "sync"; the commit latency over the WAN is measured
#   2. the witness reboots: nothing happens
#   3. the standby's server is cut off (it runs the control plane too): the database commits alone,
#      the register answers without the control plane, back in sync once healed
#   4. the database's server is hard-rebooted (no sync, like a power cut): the standby takes over,
#      every acknowledged commit is there, the old server does not start its database again
#   5. a second database on the same server, its standby on the control plane's: the database's
#      server is cut off but keeps running: it stops its database, the standby takes over
#   6. the agent of a primary restarts: no takeover
set -euo pipefail

: "${PANEL:?}" "${OWNER_EMAIL:?}" "${OWNER_PASSWORD_FILE:?}" "${HOSTS:?}" "${PRIMARY:?}" "${STANDBY:?}" "${WITNESS:?}"
cd "$(dirname "$0")/.."
WORK=$(mktemp -d)
JAR=$WORK/jar
CREATED=() # "id|name"
CUT=()     # hosts with a cut to heal
cleanup() {
  local h
  for h in "${CUT[@]:-}"; do [ -n "$h" ] && heal "$h" || true; done
  # The setup keeps the standby's server from taking a database for a moment: give it back.
  [ -n "${NS:-}" ] && api PATCH "/nodes/$NS" '{"schedulable":true}' >/dev/null 2>&1 || true
  if [ "${SERVERA_KEEP_TEST_PROJECTS:-0}" != 1 ]; then
    local p
    for p in "${CREATED[@]:-}"; do
      [ -n "$p" ] || continue
      curl -sS -o /dev/null -b "$JAR" -X DELETE "$PANEL/api/v1/projects/${p%%|*}" -H "Content-Type: application/json" \
        -H "Origin: $PANEL" -d "{\"confirmName\":\"${p#*|}\",\"skipFinalBackup\":true}" || true
    done
  fi
  [ -f "$WORK/acked.txt" ] && cp "$WORK/acked.txt" "${TMPDIR:-/tmp}/takeover-real-acked-$$.txt"
  rm -rf "$WORK"
}
trap cleanup EXIT
trap 'printf "\033[31m✖ stopped at line %s: %s\033[0m\n" "$LINENO" "$BASH_COMMAND" >&2' ERR

host() { # node name -> address, from HOSTS (no associative arrays: macOS ships bash 3)
  local kv
  for kv in $HOSTS; do [ "${kv%%=*}" = "$1" ] && { echo "${kv#*=}"; return; }; done
  fail "no host for node $1"
}
on() { local n=$1; shift; ssh -o BatchMode=yes -o ConnectTimeout=10 "root@$(host "$n")" "$@"; }
api() {
  local method=$1 path=$2 body=${3:-}
  local out
  if ! out=$(curl -sS --fail-with-body -m 120 -b "$JAR" -c "$JAR" -X "$method" "$PANEL/api/v1$path" \
    -H "Content-Type: application/json" -H "Origin: $PANEL" ${body:+-d "$body"} 2>&1); then
    printf '\033[31m✖ %s %s: %s\033[0m\n' "$method" "$path" "$out" >&2
    return 1
  fi
  printf '%s' "$out"
}
json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
step() { printf '\n\033[1;36m▸ %s\033[0m\n' "$*"; }
ok() { printf '\033[32m✔ %s\033[0m\n' "$*"; }
fail() { printf '\033[31m✖ %s\033[0m\n' "$*" >&2; exit 1; }
login() {
  python3 -c "import json,sys; print(json.dumps({'email':sys.argv[1],'password':open(sys.argv[2]).read()}))" "$OWNER_EMAIL" "$OWNER_PASSWORD_FILE" |
    curl -sS --fail-with-body -o /dev/null -c "$JAR" -X POST "$PANEL/api/v1/auth/login" -H "Content-Type: application/json" -H "Origin: $PANEL" --data @-
}
# cut NODE: the server keeps running, but reaches none of the others and none reach it (SSH from
# this machine stays open, to heal it).
cut() {
  local n=$1 others="" o
  for o in $HOSTS; do [ "${o%%=*}" != "$n" ] && others="$others ${o#*=}"; done
  CUT+=("$n") # first: a cut that fails halfway is healed too
  on "$n" "iptables -N SERVERA-TEST-CUT 2>/dev/null || iptables -F SERVERA-TEST-CUT
    for ip in $others; do iptables -A SERVERA-TEST-CUT -s \$ip -j DROP; iptables -A SERVERA-TEST-CUT -d \$ip -j DROP; done
    iptables -A SERVERA-TEST-CUT -d 10.127.0.0/16 -j DROP; iptables -A SERVERA-TEST-CUT -s 10.127.0.0/16 -j DROP
    iptables -C INPUT -j SERVERA-TEST-CUT 2>/dev/null || iptables -I INPUT 1 -j SERVERA-TEST-CUT
    iptables -C OUTPUT -j SERVERA-TEST-CUT 2>/dev/null || iptables -I OUTPUT 1 -j SERVERA-TEST-CUT
    iptables -C FORWARD -j SERVERA-TEST-CUT 2>/dev/null || iptables -I FORWARD 1 -j SERVERA-TEST-CUT
    conntrack -F >/dev/null 2>&1 || true"
}
heal() {
  on "$1" 'for c in INPUT OUTPUT FORWARD; do iptables -D $c -j SERVERA-TEST-CUT 2>/dev/null || true; done; iptables -F SERVERA-TEST-CUT 2>/dev/null; iptables -X SERVERA-TEST-CUT 2>/dev/null; true'
}
# reboot NODE: at once, without syncing or unmounting: as close to pulling the power as a VM allows.
hard_reboot() { on "$1" 'echo 1 > /proc/sys/kernel/sysrq; (sleep 1; echo b > /proc/sysrq-trigger) >/dev/null 2>&1 &' || true; }
# power_cut NODE SECONDS: a hard reboot, after which the server stays out of reach of the others for
# SECONDS, as after a power cut that lasts. A cloud VM is back in about 20 s, sooner than a takeover
# is decided: a plain reboot tests a blip, not a lost server. scripts/lib/power-cut.sh holds the cut,
# run once at boot, before Docker.
power_cut() {
  local n=$1 secs=$2 others="" o
  for o in $HOSTS; do [ "${o%%=*}" != "$n" ] && others="$others ${o#*=}"; done
  scp -q -o BatchMode=yes scripts/lib/power-cut.sh "root@$(host "$n"):/usr/local/sbin/servera-test-down"
  on "$n" "chmod 755 /usr/local/sbin/servera-test-down && printf '%s\n' '[Unit]' 'Description=Servera test: out of reach after boot' \
    'DefaultDependencies=no' 'After=local-fs.target' 'Before=network-pre.target docker.service' 'Wants=network-pre.target' \
    '[Service]' 'Type=simple' 'ExecStart=/usr/local/sbin/servera-test-down $secs$others' '[Install]' 'WantedBy=sysinit.target' \
    > /etc/systemd/system/servera-test-down.service && systemctl daemon-reload && systemctl enable servera-test-down.service >/dev/null 2>&1 &&
    sync /usr/local/sbin/servera-test-down /etc/systemd/system/servera-test-down.service \
      /etc/systemd/system/sysinit.target.wants /etc/systemd/system/sysinit.target.wants/servera-test-down.service"
  hard_reboot "$n"
}
wait_ssh() { for _ in $(seq 1 120); do on "$1" true 2>/dev/null && return 0; sleep 5; done; fail "$1 did not come back"; }
nodes() { api GET /nodes; }
node_id() { nodes | json "[n['id'] for n in d if n['name']=='$1'][0]"; }
online() { nodes | json "[n['online'] for n in d if n['name']=='$1'][0]"; }
latest() { api GET "/services/$1/deployments?environment=$ENV&limit=1"; }
node_of() { latest "$1" | json 'd[0]["nodeId"]'; }
wait_active() { # service [not-this-deployment]
  local status="" id=""
  for _ in $(seq 1 300); do
    id=$(latest "$1" | json 'd[0]["id"] if d else ""' 2>/dev/null || true)
    status=$(latest "$1" | json 'd[0]["status"] if d else "none"' 2>/dev/null || true)
    if [ -n "$id" ] && [ "$id" != "${2:-}" ]; then
      case $status in
        active) echo "$id"; return 0 ;;
        failed|crashed|cancelled) fail "deployment $status: $(latest "$1" | json 'd[0]["statusDetail"]')" ;;
      esac
    fi
    sleep 2
  done
  fail "deployment did not become active ($status)"
}
standby() { api GET "/services/$1/standby?environment=$ENV"; }
tk() { standby "$1" | json "d['takeover']$2"; }
wait_mode() { # service mode [seconds]: the register, as read after this call, is in mode
  # The dashboard shows the register as the control plane last read it. Cut off, it reads nothing,
  # and the last reading stays: "sync" from before a cut while the database went alone during it.
  local m="" since
  since=$(date -u +%s)
  for _ in $(seq 1 $(( ${3:-120} / 3 ))); do
    m=$(standby "$1" | python3 -c "
import sys, json, datetime, re
t = json.load(sys.stdin)['takeover']
raw = re.sub(r'\\.[0-9]+', '', t.get('readAt') or '1970-01-01T00:00:00Z').replace('Z', '+00:00')
at = datetime.datetime.fromisoformat(raw).timestamp()
print(t.get('mode', '') if at >= $since else 'stale')" 2>/dev/null || true)
    [ "$m" = "$2" ] && return 0
    sleep 3
  done
  fail "the register of $1 is ${m:-unknown}, want $2"
}
q() { api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1]}))' "$2")" |
  json 'list(d["rows"][0].values())[0] if isinstance(d["rows"][0], dict) else d["rows"][0][0]'; }
qw() { api POST "/services/$1/database/query?environment=$ENV" "$(python3 -c 'import json,sys; print(json.dumps({"query": sys.argv[1], "write": True}))' "$2")" >/dev/null; }
# The writer: a service with a replica on each of two servers, writing a row every 100 ms through the
# database's private name and printing every commit it was told succeeded.
writer_logs() { # every replica's output, from every server that has one
  local n
  for n in "$PRIMARY" "$STANDBY"; do
    on "$n" "for c in \$(docker ps -aq --filter label=dev.servera.service=$WRITER); do docker logs \$c 2>&1; done" 2>/dev/null || true
  done
}
acked() { writer_logs | sed -n 's/^ok //p' | sort -u; }
check_acked() { # service: every acknowledged commit is there
  local ids n have list
  # One reading of the writers' logs: they keep writing, and a second reading counts commits the
  # first one never asked about.
  list=$(acked)
  ids=$(echo "$list" | sed "s/.*/'&'/" | paste -sd, -)
  n=$(echo "$list" | grep -c .)
  for _ in $(seq 1 60); do q "$1" "select 1" >/dev/null 2>&1 && break; sleep 2; done
  have=$(q "$1" "select count(*) from acks where id in ($ids)")
  if [ "$have" != "$n" ]; then
    echo "$list" > "$WORK/acked.txt"
    fail "$((n - have)) of $n acknowledged commits are missing (ids kept in ${TMPDIR:-/tmp}/takeover-real-acked-$$.txt)"
  fi
  echo "$n"
}
writes_again() { # within $1 seconds
  local before
  before=$(acked | grep -c .)
  for _ in $(seq 1 $(( $1 / 3 ))); do [ "$(acked | grep -c .)" -gt "$before" ] && return 0; sleep 3; done
  fail "the writer did not write again within $1 s"
}

login
for n in "$PRIMARY" "$STANDBY" "$WITNESS"; do [ "$(online "$n")" = True ] || fail "$n is not online"; done
NP=$(node_id "$PRIMARY"); NS=$(node_id "$STANDBY"); NW=$(node_id "$WITNESS")
[ "$(nodes | json "[n['schedulable'] for n in d if n['id']=='$NW'][0]")" = False ] || fail "the witness takes work"

step "Setup: Postgres on $PRIMARY, its standby on $STANDBY, a writer on both"
api PATCH "/nodes/$NS" '{"schedulable":false}' >/dev/null
NAME="real takeover $(date +%H%M%S)"
P=$(api POST /projects "{\"name\":\"$NAME\"}")
PID=$(echo "$P" | json 'd["project"]["id"]'); ENV=$(echo "$P" | json 'd["environment"]["id"]')
CREATED+=("$PID|$NAME")
PG=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"postgres","deploy":true}' | json 'd["id"]')
D1=$(wait_active "$PG")
api PATCH "/nodes/$NS" '{"schedulable":true}' >/dev/null
[ "$(node_of "$PG")" = "$NP" ] || fail "Postgres is not on $PRIMARY"
for _ in $(seq 1 30); do q "$PG" "select 1" >/dev/null 2>&1 && break; sleep 2; done
qw "$PG" "create table acks (id text primary key, at timestamptz default now())"
SB=$(api POST "/services/$PG/standby?environment=$ENV" "{\"nodeId\":\"$NS\"}" | json 'd["standby"]["id"]')
wait_active "$SB" >/dev/null
# (The config is edited by a file: bash 3 cannot parse a here-document inside a command substitution.)
cat > "$WORK/writer.py" <<'PY'
import json, sys
cfg = json.load(sys.stdin)
cfg["deploy"]["startCommand"] = (
    'i=0; while :; do i=$((i+1)); id="$(hostname)-$i"; '
    'if psql "$DATABASE_URL?connect_timeout=3&keepalives_idle=5&keepalives_interval=2&keepalives_count=3" -qAtc "insert into acks (id) values (\'$id\')" >/dev/null 2>&1; '
    'then echo "ok $id"; else echo "fail $id"; fi; sleep 0.1; done')
cfg["deploy"]["replicas"] = 2
print(json.dumps(cfg))
PY
WRITER=$(api POST "/projects/$PID/services" '{"name":"writer","source":{"type":"image","image":"postgres:18-alpine","autoDeploy":false},"variables":{"DATABASE_URL":"${{postgres.DATABASE_URL}}"}}' | json 'd["id"]')
api GET "/services/$WRITER/config?environment=$ENV" | python3 "$WORK/writer.py" > "$WORK/writer.json"
api PUT "/services/$WRITER/config?environment=$ENV" "$(cat "$WORK/writer.json")" >/dev/null
api POST "/services/$WRITER/deployments?environment=$ENV" >/dev/null
wait_active "$WRITER" >/dev/null
for _ in $(seq 1 30); do [ "$(acked | grep -c .)" -ge 20 ] && break; sleep 2; done
[ "$(acked | grep -c .)" -ge 20 ] || fail "the writer does not write: $(writer_logs | tail -3)"
ok "database on $PRIMARY, standby on $STANDBY, the writer writing"

step "1. On: \"sync\", and what a commit costs over the WAN"
api POST "/services/$PG/standby/takeover?environment=$ENV" '{"automatic":true}' >/dev/null
wait_mode "$PG" sync 180
LAT=$(on "$PRIMARY" "c=\$(docker ps -q --filter label=dev.servera.service=$PG | head -1); docker exec \$c sh -c 'psql -U postgres -d app -qAt -c \"\\\\timing on\" -c \"insert into acks (id) values (gen_random_uuid()::text)\" 2>&1 | sed -n \"s/^Time: \\([0-9.]*\\) ms.*/\\1/p\"'")
ok "in sync at epoch $(tk "$PG" '["epoch"]'); a commit took ${LAT} ms (it waits for the standby across the WAN)"

step "2. The witness reboots: nothing happens"
hard_reboot "$WITNESS"
sleep 40
[ "$(tk "$PG" '["epoch"]')" = 1 ] || fail "a takeover when the witness rebooted"
wait_ssh "$WITNESS"
for _ in $(seq 1 60); do [ "$(online "$WITNESS")" = True ] && break; sleep 3; done
wait_mode "$PG" sync 120
writes_again 30
ok "no takeover; the witness is back"

step "3. The standby's server (and the control plane's) is cut off: the database commits alone"
cut "$STANDBY"
T0=$(date +%s)
# The control plane is cut off too: the writer on the database's server tells.
for _ in $(seq 1 30); do
  n=$(on "$PRIMARY" "for c in \$(docker ps -q --filter label=dev.servera.service=$WRITER); do docker logs --since 5s \$c 2>&1; done | grep -c '^ok' || true")
  [ "${n:-0}" -gt 0 ] && [ $(( $(date +%s) - T0 )) -ge 15 ] && break
  sleep 3
done
[ "${n:-0}" -gt 0 ] || fail "the database did not commit alone with its standby and the control plane cut off"
TA=$(( $(date +%s) - T0 ))
heal "$STANDBY"; CUT=()
for _ in $(seq 1 60); do [ "$(online "$PRIMARY")" = True ] && [ "$(online "$WITNESS")" = True ] && break; sleep 3; done
[ "$(tk "$PG" '["epoch"]')" = 1 ] || fail "a takeover while the standby's server was cut off"
wait_mode "$PG" sync 180
ok "committing alone ${TA}s after the cut, without the control plane; back in sync once healed"

step "4. Power cut on the database's server, out for 90 s: the standby takes over"
power_cut "$PRIMARY" 90
T0=$(date +%s)
for _ in $(seq 1 60); do [ "$(tk "$PG" '["epoch"]' 2>/dev/null || true)" = 2 ] && break; sleep 3; done
[ "$(tk "$PG" '["epoch"]')" = 2 ] || fail "no takeover: $(standby "$PG" | json 'd["takeover"]')"
wait_active "$PG" "$D1" >/dev/null
TT=$(( $(date +%s) - T0 ))
[ "$(node_of "$PG")" = "$NS" ] || fail "the database does not run on $STANDBY"
writes_again 120
TW=$(( $(date +%s) - T0 ))
wait_ssh "$PRIMARY"
for _ in $(seq 1 60); do [ "$(online "$PRIMARY")" = True ] && break; sleep 3; done
sleep 20
[ -z "$(on "$PRIMARY" "docker ps -q --filter label=dev.servera.service=$PG")" ] || fail "$PRIMARY started its old database"
N=$(check_acked "$PG")
ok "taken over ${TT}s after the power cut, writing again after ${TW}s; $PRIMARY kept its old database stopped; all $N acknowledged commits there"

step "5. A second database on $PRIMARY; its server is cut off but keeps running"
api PATCH "/nodes/$NS" '{"schedulable":false}' >/dev/null
PG2=$(api POST "/projects/$PID/services" '{"template":"postgres","name":"orders","deploy":true}' | json 'd["id"]')
D2=$(wait_active "$PG2")
api PATCH "/nodes/$NS" '{"schedulable":true}' >/dev/null
[ "$(node_of "$PG2")" = "$NP" ] || fail "orders is not on $PRIMARY"
for _ in $(seq 1 30); do q "$PG2" "select 1" >/dev/null 2>&1 && break; sleep 2; done
qw "$PG2" "create table t (id int primary key)"
SB2=$(api POST "/services/$PG2/standby?environment=$ENV" "{\"nodeId\":\"$NS\"}" | json 'd["standby"]["id"]')
wait_active "$SB2" >/dev/null
api POST "/services/$PG2/standby/takeover?environment=$ENV" '{"automatic":true}' >/dev/null
wait_mode "$PG2" sync 180
for i in $(seq 1 50); do qw "$PG2" "insert into t values ($i)"; done
cut "$PRIMARY"
T0=$(date +%s)
for _ in $(seq 1 40); do
  [ -z "$(on "$PRIMARY" "docker ps -q --filter label=dev.servera.service=$PG2")" ] && break
  sleep 2
done
[ -z "$(on "$PRIMARY" "docker ps -q --filter label=dev.servera.service=$PG2")" ] || fail "cut off, $PRIMARY kept orders running"
TF=$(( $(date +%s) - T0 ))
for _ in $(seq 1 60); do [ "$(tk "$PG2" '["epoch"]' 2>/dev/null || true)" = 2 ] && break; sleep 3; done
[ "$(tk "$PG2" '["epoch"]')" = 2 ] || fail "no takeover of orders"
wait_active "$PG2" "$D2" >/dev/null
[ "$(q "$PG2" "select count(*) from t")" = 50 ] || fail "orders lost rows"
heal "$PRIMARY"; CUT=()
sleep 30
[ -z "$(on "$PRIMARY" "docker ps -q --filter label=dev.servera.service=$PG2")" ] || fail "$PRIMARY started orders again"
ok "$PRIMARY stopped orders ${TF}s after it was cut off; taken over, all 50 rows there; it stays stopped once healed"

step "6. The agent of a primary restarts: no takeover"
on "$STANDBY" "docker restart servera-agent" >/dev/null
sleep 40
login
[ "$(tk "$PG" '["epoch"]')" = 2 ] || fail "a takeover after an agent restart"
writes_again 30
ok "no takeover"

printf '\n\033[1;32mAutomatic takeover works on real servers.\033[0m\n'
