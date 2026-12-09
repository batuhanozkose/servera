# shellcheck shell=bash
# Sourced by the end-to-end tests: the local dev stack runs services on this Docker and on its
# other nodes (Docker in Docker containers named servera-node2…), wherever the scheduler puts them.

# dkr runs docker where a service's container is: dkr SERVICE_ID ps -q …
dkr() {
  local id=$1
  shift
  if [ -n "$(docker ps -q --filter "label=dev.servera.service=$id")" ]; then
    docker "$@"
    return
  fi
  local c
  for c in $(docker ps --format '{{.Names}}' | grep -E '^servera-node[0-9]+$' || true); do
    if [ -n "$(docker exec "$c" docker ps -q --filter "label=dev.servera.service=$id")" ]; then
      docker exec -i "$c" docker "$@"
      return
    fi
  done
  echo "no node runs a container of service $id" >&2
  return 1
}

# container_of prints a service's (first) container id, on whichever node runs it.
container_of() { dkr "$1" ps -q --filter "label=dev.servera.service=$1" | head -n 1; }

# env_addr prints a service's container address on its environment network.
env_addr() {
  dkr "$1" inspect "$(container_of "$1")" |
    python3 -c "import sys,json; print(''.join(v['IPAddress'] for k, v in json.load(sys.stdin)[0]['NetworkSettings']['Networks'].items() if k.startswith('servera-env-')))"
}
