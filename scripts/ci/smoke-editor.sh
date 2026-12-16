#!/usr/bin/env bash
set -euo pipefail

world=$(mktemp -d)
cp -r worlds/hotel/. "$world"
chmod -R a+rwX "$world"
WORLD_DIR="$world" docker compose run -d --rm --service-ports --name editor editor
for _ in {1..30}; do
  if state=$(curl -fsS http://localhost:4000/api/state); then
    echo "$state" | python3 -c 'import json,sys; s=json.load(sys.stdin); assert s["problem"] == "", s["problem"]; print(len(s["entities"]), "entities")'
    curl -fsS http://localhost:4000/ | grep '<div id="root">' >/dev/null
    docker stop editor
    exit 0
  fi
  sleep 1
done
docker logs editor
exit 1
