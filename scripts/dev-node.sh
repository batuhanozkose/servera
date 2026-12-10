#!/usr/bin/env bash
# Simulates a second Servera node next to the local dev stack.
#
# The node is a Docker-in-Docker container ("servera-node2") with its own Docker engine,
# running the agent, edge proxy and BuildKit like a real server. It joins the control
# plane with a node token and builds a real WireGuard mesh with node 1.
#
#   scripts/dev-node.sh up      create (or recreate) node 2
#   scripts/dev-node.sh down    remove node 2 and its data
#
# NODE_NAME=node3 makes a third one (automatic takeover needs three voters, ADR 0033).
set -euo pipefail
cd "$(dirname "$0")/.."

URL=${SERVERA_URL:-http://servera.localhost}
EMAIL=${SERVERA_EMAIL:-admin@example.com}
PASSWORD=${SERVERA_PASSWORD:-correct-horse-battery}
NODE_NAME=${NODE_NAME:-node2}
NODE=servera-$NODE_NAME
ENV_FILE=deploy/dev/.env

json() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)"; }
inner() { docker exec "$NODE" docker "$@"; }

down() {
  docker rm -f "$NODE" >/dev/null 2>&1 || true
  docker volume rm "servera-$NODE_NAME-docker" >/dev/null 2>&1 || true
}

up() {
  # Node 1's mesh endpoint: the gateway of servera-system is the Docker host's address on it.
  GW=$(docker network inspect servera-system -f '{{(index .IPAM.Config 0).Gateway}}')
  if ! grep -q "^SERVERA_MESH_ENDPOINT=$GW:51820$" "$ENV_FILE"; then
    sed -i.bak '/^SERVERA_MESH_ENDPOINT=/d' "$ENV_FILE" && rm -f "$ENV_FILE.bak"
    echo "SERVERA_MESH_ENDPOINT=$GW:51820" >> "$ENV_FILE"
    docker compose -f deploy/dev/compose.yaml --env-file "$ENV_FILE" up -d servera-agent >/dev/null
  fi

  JAR=$(mktemp)
  trap 'rm -f "$JAR"' RETURN
  curl -sS --fail-with-body -c "$JAR" -H "Content-Type: application/json" -H "Origin: $URL" \
    -X POST "$URL/api/v1/auth/login" -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" >/dev/null
  # Reuse the node's record (its services stay assigned to it) with a fresh token.
  OLD=$(curl -sS -b "$JAR" "$URL/api/v1/nodes" | python3 -c "import sys,json; d=json.load(sys.stdin); print(([n['id'] for n in d if n['name']=='$NODE_NAME'] or [''])[0])")
  if [ -n "$OLD" ]; then
    TOKEN=$(curl -sS --fail-with-body -b "$JAR" -H "Origin: $URL" -X POST "$URL/api/v1/nodes/$OLD/token" | json 'd["token"]')
  else
    TOKEN=$(curl -sS --fail-with-body -b "$JAR" -H "Content-Type: application/json" -H "Origin: $URL" \
      -X POST "$URL/api/v1/nodes" -d "{\"name\":\"$NODE_NAME\"}" | json 'd["token"]')
  fi

  # Recreate the node container; its Docker data (volumes, images) persists in a volume.
  docker rm -f "$NODE" >/dev/null 2>&1 || true
  docker run -d --name "$NODE" --hostname "$NODE_NAME" --privileged --network servera-system \
    -v "servera-$NODE_NAME-docker:/var/lib/docker" docker:29-dind >/dev/null
  for _ in $(seq 1 60); do inner info >/dev/null 2>&1 && break; sleep 1; done

  echo "Loading images into $NODE_NAME"
  for img in servera/agent:dev caddy:2.11-alpine moby/buildkit:v0.35.1; do
    docker save "$img" | docker exec -i "$NODE" docker load -q >/dev/null
  done
  # Servera's PostgreSQL images (make pg-images): a database may be placed on node 2. Only the ones
  # node 2 does not have yet travel.
  for m in 16 17 18; do
    img=servera/postgres:$m-dev
    docker image inspect "$img" >/dev/null 2>&1 || continue
    [ "$(inner image inspect -f '{{.Id}}' "$img" 2>/dev/null)" = "$(docker image inspect -f '{{.Id}}' "$img")" ] && continue
    docker save "$img" | docker exec -i "$NODE" docker load -q >/dev/null
  done

  SERVER_IP=$(docker inspect servera-server -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}')
  NODE_IP=$(docker inspect "$NODE" -f '{{(index .NetworkSettings.Networks "servera-system").IPAddress}}')
  # Containers from a previous run restart with the node; replace them.
  for c in servera-agent servera-edge servera-buildkit; do inner rm -f "$c" >/dev/null 2>&1 || true; done
  docker exec -i "$NODE" sh -c 'rm -rf /etc/servera-caddy.json && cat > /etc/servera-caddy.json' < deploy/dev/caddy.json

  inner network create servera-system >/dev/null 2>&1 || true
  inner network create servera-build >/dev/null 2>&1 || true
  inner volume create servera-edge-admin >/dev/null 2>&1 || true
  inner volume create servera-buildkit-run >/dev/null 2>&1 || true
  inner volume create servera-agent-data >/dev/null 2>&1 || true
  inner run -d --name servera-buildkit --network servera-build --restart unless-stopped --privileged \
    -v servera-buildkit-run:/run/buildkit \
    moby/buildkit:v0.35.1 --addr unix:///run/buildkit/buildkitd.sock >/dev/null
  inner run -d --name servera-edge --network servera-system --restart unless-stopped -p 80:80 \
    -v /etc/servera-caddy.json:/etc/servera/caddy.json:ro -v servera-edge-admin:/run/servera-edge \
    caddy:2.11-alpine caddy run --config /etc/servera/caddy.json --resume >/dev/null
  inner run -d --name servera-agent --network servera-system --restart unless-stopped \
    -e SERVERA_SERVER_URL="ws://$SERVER_IP:8080/api/agent/connect" \
    -e SERVERA_NODE_TOKEN="$TOKEN" \
    -e SERVERA_BUILDKIT_ADDR=unix:///run/buildkit/buildkitd.sock \
    -e SERVERA_EDGE_ADMIN=unix:///run/servera-edge/admin.sock \
    -e SERVERA_ASK_URL=http://servera-agent:9090/ask \
    -e SERVERA_AGENT_IMAGE=servera/agent:dev \
    -e SERVERA_MESH_ENDPOINT="$NODE_IP:51820" \
    -v /var/run/docker.sock:/var/run/docker.sock \
    -v servera-edge-admin:/run/servera-edge \
    -v servera-buildkit-run:/run/buildkit \
    -v servera-agent-data:/var/lib/servera \
    servera/agent:dev >/dev/null
  echo "$NODE_NAME is up (mesh endpoint $NODE_IP:51820). Node 1 mesh endpoint $GW:51820."
}

case ${1:-up} in
  up) up ;;
  down) down ;;
  *) echo "usage: $0 up|down" >&2; exit 2 ;;
esac
