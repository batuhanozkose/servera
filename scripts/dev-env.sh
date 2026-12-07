#!/usr/bin/env bash
# Prints a deploy/dev/.env with freshly generated secrets for the local stack.
set -euo pipefail
echo "SERVERA_DB_PASSWORD=$(openssl rand -hex 24)"
echo "SERVERA_SECRET_KEY=$(openssl rand -base64 32)"
echo "SERVERA_NODE_TOKEN=$(openssl rand -hex 32)"
echo "SERVERA_SETUP_TOKEN=$(openssl rand -hex 16)"
echo "SERVERA_STORAGE_RPC_SECRET=$(openssl rand -hex 32)"
echo "SERVERA_STORAGE_ADMIN_TOKEN=$(openssl rand -hex 32)"
echo "SERVERA_GITHUB_TOKEN="
