#!/usr/bin/env bash
set -euo pipefail

docker compose run --rm -T dev sh -c 'buf lint && buf generate'
# Porcelain status also catches newly generated, untracked files.
stale=$(git status --porcelain --untracked-files=all -- internal/world/worldpb internal/world/worldpbv2 internal/telemetry/telemetrypb)
if [ -n "$stale" ]; then
  echo "Generated code is out of date; run make proto and commit:"
  echo "$stale"
  exit 1
fi
