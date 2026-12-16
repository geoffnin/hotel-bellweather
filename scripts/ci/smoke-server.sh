#!/usr/bin/env bash
set -euo pipefail

docker compose up -d --wait server
for _ in {1..30}; do
  if curl -fsS http://127.0.0.1:3000/health; then
    docker compose down --volumes
    exit 0
  fi
  sleep 1
done
docker compose logs server
exit 1
