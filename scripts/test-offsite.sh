#!/usr/bin/env bash
# Runs the off-site storage integration tests against a throwaway SFTP server and a
# throwaway S3-compatible server (rclone serve s3) in Docker, then removes them.
set -euo pipefail

cleanup() { docker rm -f servera-test-sftp servera-test-s3 >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

# An SSH server built for every architecture (one run emulated fails its own sandbox); the
# tests write under upload/ in the user's home.
docker run -d --name servera-test-sftp -p 127.0.0.1:2222:2222 -e PUID=1000 -e PGID=1000 -e PASSWORD_ACCESS=true \
  -e USER_NAME=servera -e USER_PASSWORD=servera lscr.io/linuxserver/openssh-server:latest >/dev/null
docker run -d --name servera-test-s3 -p 127.0.0.1:9900:8080 --entrypoint sh rclone/rclone:latest \
  -c 'mkdir -p /data/servera && exec rclone serve s3 --addr :8080 --auth-key servera,servera-secret /data' >/dev/null

for _ in $(seq 1 30); do
  nc -z 127.0.0.1 2222 2>/dev/null && nc -z 127.0.0.1 9900 2>/dev/null && break
  sleep 1
done
sleep 10 # sshd starts after the port is published

OFFSITE_SFTP=127.0.0.1:2222 OFFSITE_S3=127.0.0.1:9900 go test -count=1 -v ./internal/offsite/ "$@"
