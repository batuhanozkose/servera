#!/usr/bin/env bash
# Servera installer for a single Ubuntu server (24.04 LTS or 26.04 LTS).
#
#   curl -fsSL <url>/install.sh | sudo bash -s -- \
#     --panel-domain servera.example.com --apps-domain apps.example.com --email ops@example.com
#
# What it does (idempotent: running it again upgrades in place and keeps your data):
#   1. checks the OS, architecture, memory, disk and that ports 80/443 are free
#   2. installs Docker Engine from Docker's official apt repository and configures it
#      (log rotation, live-restore so containers survive Docker restarts, address pools)
#   3. hardens the host: firewall (SSH, 80, 443), unattended security upgrades
#   4. creates /opt/servera with generated secrets (/opt/servera/.env, mode 600)
#   5. builds the Servera images from source (until release images are published)
#   6. starts the stack and waits until the control plane is healthy
#
# Flags:
#   --panel-domain HOST   dashboard hostname (DNS A/AAAA record must point to this server)
#   --apps-domain DOMAIN  base domain for generated service domains (wildcard DNS *.DOMAIN)
#   --email EMAIL         contact for Let's Encrypt
#   --ref REF             git branch/tag to build (default: main)
#   --repo URL            git repository (default: https://github.com/tayfunerbilen/servera.git)
#   --no-firewall         do not touch the firewall
#   --yes                 do not ask for confirmation
set -euo pipefail

SERVERA_DIR=/opt/servera
DATA_DIR=/var/lib/servera
REPO=https://github.com/tayfunerbilen/servera.git
REF=main
PANEL_DOMAIN=""
APPS_DOMAIN=""
EMAIL=""
FIREWALL=1
ASSUME_YES=0

log()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --panel-domain) PANEL_DOMAIN=$2; shift 2 ;;
    --apps-domain)  APPS_DOMAIN=$2; shift 2 ;;
    --email)        EMAIL=$2; shift 2 ;;
    --ref)          REF=$2; shift 2 ;;
    --repo)         REPO=$2; shift 2 ;;
    --no-firewall)  FIREWALL=0; shift ;;
    --yes|-y)       ASSUME_YES=1; shift ;;
    -h|--help)      sed -n '2,25p' "$0"; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

# ---- 1. preflight -----------------------------------------------------------------------

[ "$(id -u)" -eq 0 ] || die "run as root (sudo)"
. /etc/os-release
[ "${ID:-}" = "ubuntu" ] || die "Servera supports Ubuntu 24.04 and 26.04 (found ${PRETTY_NAME:-unknown})"
case ${VERSION_ID:-} in
  24.04|26.04) ;;
  *) die "Servera supports Ubuntu 24.04 and 26.04 LTS (found $VERSION_ID)" ;;
esac
ARCH=$(dpkg --print-architecture)
case $ARCH in amd64|arm64) ;; *) die "unsupported architecture $ARCH" ;; esac

MEM_MB=$(awk '/MemTotal/ {print int($2/1024)}' /proc/meminfo)
[ "$MEM_MB" -ge 1800 ] || die "at least 2 GB of RAM is required (found ${MEM_MB} MB)"
DISK_GB=$(df -BG --output=avail / | tail -1 | tr -dc '0-9')
[ "$DISK_GB" -ge 20 ] || die "at least 20 GB of free disk space is required (found ${DISK_GB} GB)"

# Existing install: keep its settings unless overridden.
if [ -f "$SERVERA_DIR/.env" ]; then
  # shellcheck disable=SC1091
  . "$SERVERA_DIR/.env"
  PANEL_DOMAIN=${PANEL_DOMAIN:-${SERVERA_PANEL_DOMAIN:-}}
  APPS_DOMAIN=${APPS_DOMAIN:-${SERVERA_BASE_DOMAIN:-}}
  EMAIL=${EMAIL:-${SERVERA_ACME_EMAIL:-}}
  UPGRADE=1
else
  UPGRADE=0
fi

ask() { # var prompt
  local v
  if [ -z "${!1}" ]; then
    [ -t 0 ] || die "--${1,,} is required when not running interactively"
    read -r -p "$2: " v
    printf -v "$1" '%s' "$v"
  fi
}
ask PANEL_DOMAIN "Dashboard hostname (e.g. servera.example.com)"
ask APPS_DOMAIN "Base domain for apps (e.g. apps.example.com, needs wildcard DNS)"
ask EMAIL "Email for Let's Encrypt"
for d in "$PANEL_DOMAIN" "$APPS_DOMAIN"; do
  [[ $d =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "invalid domain: $d"
done
[[ $EMAIL =~ ^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$ ]] || die "invalid email: $EMAIL"

if [ "$UPGRADE" -eq 0 ]; then
  for port in 80 443; do
    if [ -n "$(ss -ltnH "sport = :$port")" ]; then
      die "port $port is already in use; Servera's edge proxy needs ports 80 and 443"
    fi
  done
fi

PUBLIC_IP=$(curl -fsS4 --max-time 5 https://api.ipify.org 2>/dev/null || true)
check_dns() {
  local host=$1 resolved
  resolved=$(getent ahostsv4 "$host" | awk '{print $1; exit}' || true)
  if [ -z "$resolved" ]; then
    warn "$host does not resolve yet; certificates are issued once DNS points to ${PUBLIC_IP:-this server}"
  elif [ -n "$PUBLIC_IP" ] && [ "$resolved" != "$PUBLIC_IP" ]; then
    warn "$host resolves to $resolved, but this server's public IP is $PUBLIC_IP"
  fi
}
check_dns "$PANEL_DOMAIN"
check_dns "servera-dns-check.$APPS_DOMAIN"

cat <<EOF

  Servera $( [ "$UPGRADE" -eq 1 ] && echo upgrade || echo installation )
    dashboard     https://$PANEL_DOMAIN
    app domains   https://<service>-<project>.$APPS_DOMAIN
    ACME email    $EMAIL
    source        $REPO @ $REF
    directory     $SERVERA_DIR (config), $DATA_DIR (backups, builds)

EOF
if [ "$ASSUME_YES" -eq 0 ] && [ -t 0 ]; then
  read -r -p "Continue? [y/N] " a
  [[ $a =~ ^[Yy]$ ]] || exit 1
fi

export DEBIAN_FRONTEND=noninteractive

# ---- 2. Docker ---------------------------------------------------------------------------

if ! command -v docker >/dev/null 2>&1; then
  log "Installing Docker Engine from Docker's apt repository"
  apt-get update -qq
  apt-get install -y -qq ca-certificates curl gnupg >/dev/null
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$ARCH signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $VERSION_CODENAME stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -qq
  apt-get install -y -qq docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin >/dev/null
fi

log "Configuring Docker"
mkdir -p /etc/docker
DAEMON_JSON=/etc/docker/daemon.json
WANT_DAEMON='{
  "live-restore": true,
  "log-driver": "json-file",
  "log-opts": { "max-size": "20m", "max-file": "5" },
  "default-address-pools": [ { "base": "10.200.0.0/16", "size": 24 } ]
}'
if [ ! -f "$DAEMON_JSON" ]; then
  echo "$WANT_DAEMON" > "$DAEMON_JSON"
  systemctl restart docker
elif ! grep -q '"live-restore": true' "$DAEMON_JSON"; then
  warn "$DAEMON_JSON exists and was not changed; recommended settings:"
  echo "$WANT_DAEMON" >&2
fi
systemctl enable --now docker >/dev/null 2>&1

# ---- 3. host hardening -------------------------------------------------------------------

log "Enabling unattended security upgrades"
apt-get install -y -qq unattended-upgrades >/dev/null
echo 'APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";' > /etc/apt/apt.conf.d/20auto-upgrades

if [ "$FIREWALL" -eq 1 ]; then
  log "Configuring the firewall (SSH, HTTP, HTTPS)"
  apt-get install -y -qq ufw >/dev/null
  SSH_PORT=$(ss -ltnpH 2>/dev/null | awk '/sshd/ {split($4,a,":"); print a[length(a)]; exit}')
  ufw allow "${SSH_PORT:-22}/tcp" >/dev/null
  ufw allow 80/tcp >/dev/null
  ufw allow 443/tcp >/dev/null
  ufw allow 443/udp >/dev/null
  ufw --force enable >/dev/null
fi

# ---- 4. configuration --------------------------------------------------------------------

log "Preparing $SERVERA_DIR"
install -d -m 0750 "$SERVERA_DIR"
install -d -m 0700 "$DATA_DIR" "$DATA_DIR/backups" "$DATA_DIR/builds"
rand_hex() { openssl rand -hex "$1"; }
if [ "$UPGRADE" -eq 0 ]; then
  umask 077
  cat > "$SERVERA_DIR/.env" <<EOF
# Servera configuration. Keep a copy of SERVERA_SECRET_KEY outside this server:
# without it, encrypted variables and the backup recovery key cannot be decrypted.
SERVERA_DB_PASSWORD=$(rand_hex 24)
SERVERA_SECRET_KEY=$(openssl rand -base64 32)
SERVERA_NODE_TOKEN=$(rand_hex 32)
SERVERA_NODE_NAME=$(hostname -s)
SERVERA_PANEL_DOMAIN=$PANEL_DOMAIN
SERVERA_BASE_DOMAIN=$APPS_DOMAIN
SERVERA_ACME_EMAIL=$EMAIL
SERVERA_GITHUB_TOKEN=
SERVERA_SERVER_IMAGE=servera/server:local
SERVERA_AGENT_IMAGE=servera/agent:local
EOF
  umask 022
else
  sed -i "s|^SERVERA_PANEL_DOMAIN=.*|SERVERA_PANEL_DOMAIN=$PANEL_DOMAIN|; s|^SERVERA_BASE_DOMAIN=.*|SERVERA_BASE_DOMAIN=$APPS_DOMAIN|; s|^SERVERA_ACME_EMAIL=.*|SERVERA_ACME_EMAIL=$EMAIL|" "$SERVERA_DIR/.env"
fi
chmod 600 "$SERVERA_DIR/.env"

# ---- 5. images ---------------------------------------------------------------------------

log "Building Servera from $REPO ($REF)"
command -v git >/dev/null 2>&1 || apt-get install -y -qq git >/dev/null
SRC="$SERVERA_DIR/src"
if [ -d "$SRC/.git" ]; then
  git -C "$SRC" fetch -q --depth 1 origin "$REF"
  git -C "$SRC" checkout -q --force FETCH_HEAD
else
  git clone -q --depth 1 --branch "$REF" "$REPO" "$SRC"
fi
VERSION=$(git -C "$SRC" rev-parse --short HEAD)
docker build -q -f "$SRC/deploy/docker/Dockerfile" --target server --build-arg VERSION="$VERSION" -t servera/server:local "$SRC" >/dev/null
docker build -q -f "$SRC/deploy/docker/Dockerfile" --target agent --build-arg VERSION="$VERSION" -t servera/agent:local "$SRC" >/dev/null
install -m 0644 "$SRC/deploy/production/compose.yaml" "$SERVERA_DIR/compose.yaml"
[ -f "$SERVERA_DIR/caddy.json" ] || install -m 0644 "$SRC/deploy/production/caddy.json" "$SERVERA_DIR/caddy.json"

# ---- 6. start ----------------------------------------------------------------------------

log "Starting Servera"
docker compose --project-directory "$SERVERA_DIR" -f "$SERVERA_DIR/compose.yaml" --env-file "$SERVERA_DIR/.env" up -d --remove-orphans >/dev/null
for _ in $(seq 1 90); do
  curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1 && break
  sleep 2
done
curl -fsS http://127.0.0.1:8080/healthz >/dev/null || die "the control plane did not become healthy; see: docker logs servera-server"

cat <<EOF

  Servera $VERSION is running.

  1. Open https://$PANEL_DOMAIN and create the owner account (first visitor becomes owner:
     do this now).
  2. Settings → Backups: configure off-site storage and save the recovery key somewhere safe.
  3. Back up $SERVERA_DIR/.env (it contains SERVERA_SECRET_KEY) outside this server.

  Logs:     docker compose -f $SERVERA_DIR/compose.yaml logs -f
  Upgrade:  run this installer again

EOF
